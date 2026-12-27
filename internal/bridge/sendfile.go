// Caston · 核对项目文件与临时二维码，按当前绑定发送原件。

package bridge

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxUploadImage = 10 << 20

type uploadJob struct {
	thread, cwd, name string
	epoch             int64
	original          os.FileInfo
	tempImage         bool
}

var localLink = regexp.MustCompile(`(!?)\[([^\]\r\n]*)\]\((<[^>\r\n]+>|[^)\r\n]+)\)`)
var resultAsset = regexp.MustCompile(`(?i)\.(png|jpe?g|webp|gif|bmp|pdf|docx?|xlsx?|pptx?|csv|zip|mp4|webm|svg|html|txt|md)$`)
var privateFile = regexp.MustCompile(`(?i)^(?:id_(?:rsa|dsa|ecdsa|ed25519).*|credentials?(?:\..*)?|auth\.json|.*\.(?:key|pem|pfx|p12|kdbx)|appdata)$`)
var notShared = errors.New("仅支持当前项目内的普通文件，不支持隐藏文件、凭据或链接")

func projectFile(cwd, name string) (string, os.FileInfo, error) {
	if runtime.GOOS == "windows" {
		cwd = strings.TrimPrefix(filepath.FromSlash(cwd), `\\?\`)
		name = strings.TrimPrefix(filepath.FromSlash(name), `\\?\`)
	}
	if !filepath.IsAbs(cwd) || strings.ContainsAny(name, "\x00\r\n") {
		return "", nil, notShared
	}
	if filepath.IsAbs(name) {
		rel, err := filepath.Rel(cwd, name)
		if err != nil {
			return "", nil, notShared
		}
		name = rel
	}
	if !filepath.IsLocal(name) {
		return "", nil, notShared
	}
	for _, reserved := range []string{root, codexCLI.Home} {
		if reserved == "" {
			continue
		}
		rel, err := filepath.Rel(reserved, filepath.Join(cwd, name))
		if err == nil && filepath.IsLocal(rel) {
			return "", nil, notShared
		}
	}
	file := filepath.Clean(cwd)
	var info os.FileInfo
	for _, part := range strings.Split(filepath.Clean(name), string(filepath.Separator)) {
		if strings.HasPrefix(part, ".") || strings.Contains(part, ":") || privateFile.MatchString(part) || sensitive.MatchString(part) {
			return "", nil, notShared
		}
		file = filepath.Join(file, part)
		st, err := os.Lstat(file)
		if err != nil {
			return "", nil, errors.New("找不到文件或没有读取权限")
		}
		if st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", nil, notShared
		}
		info = st
	}
	if !info.Mode().IsRegular() {
		return "", nil, notShared
	}
	if info.Size() == 0 || info.Size() > maxFileSize {
		return "", nil, errors.New("文件为空或超过 30 MiB")
	}
	return file, info, nil
}

// Caston：显式交付可包含已有文件。普通链接仅在指向本轮生成的常用成品时自动发送。
func (a *action) addFiles(s session, answer string) ([]uploadJob, int) {
	var jobs []uploadJob
	var skipped int
	seen := make(map[string]bool)
	var total int64
	fenced := false
	for _, raw := range strings.Split(answer, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced || strings.HasPrefix(raw, "    ") || strings.HasPrefix(raw, "\t") || strings.HasPrefix(line, ">") || strings.Contains(line, "`") {
			continue
		}
		line = strings.TrimPrefix(line, "- ")
		for _, m := range localLink.FindAllStringSubmatch(line, 20) {
			explicit := line == m[0] && (m[2] == "附件" || strings.HasPrefix(m[2], "附件：") || strings.EqualFold(m[2], "attachment"))
			name, err := url.PathUnescape(strings.Trim(m[3], "<> "))
			if err != nil || strings.Contains(name, "://") {
				if explicit {
					skipped++
				}
				continue
			}
			file, info, err := projectFile(s.Cwd, name)
			// Caston：登录工具常把二维码写入系统临时目录。仅交付本轮新建、在回答中明确展示的图片。
			tempImage := false
			if err != nil && (explicit || m[1] == "!") && filepath.IsAbs(name) && s.Started > 0 {
				tmp, st, e := projectFile(os.TempDir(), name)
				if e == nil && st.ModTime().Unix() >= s.Started && st.Size() <= maxUploadImage {
					file, info, err, tempImage = tmp, st, nil, true
				}
			}
			if err != nil {
				if explicit {
					skipped++
				}
				continue
			}
			if seen[file] {
				continue
			}
			recent := s.Started > 0 && info.ModTime().Unix() >= s.Started && resultAsset.MatchString(file)
			if explicit || recent || tempImage {
				seen[file] = true
				if len(jobs) >= maxBatch || total+info.Size() > maxFileSize {
					skipped++
					continue
				}
				total += info.Size()
				jobs = append(jobs, uploadJob{thread: s.ID, cwd: s.Cwd, name: file, original: info, tempImage: tempImage})
				continue
			}
			if len(a.files) == 4 {
				continue
			}
			duplicate := false
			for _, prev := range a.files {
				if prev == file {
					duplicate = true
					break
				}
			}
			if duplicate {
				continue
			}
			if a.files == nil {
				a.files = make(map[int]string)
			}
			a.files[len(a.buttons)] = file
			a.buttons = append(a.buttons, button{"取回 " + filepath.Base(file), "sendfile"})
		}
	}
	return jobs, skipped
}

func (b *bridge) sendFile(s session, arg string) {
	name := strings.Trim(arg, " \"")
	if name == "" {
		b.say("用法 /sendfile 项目内文件路径")
		return
	}
	select {
	case b.uploads <- uploadJob{thread: s.ID, cwd: s.Cwd, name: name, epoch: b.state.Changed}:
	default:
		b.say("文件发送队列已满，请稍后再试。")
	}
}

func (b *bridge) uploadFile(ctx context.Context, job uploadJob) (string, object, error) {
	base := job.cwd
	if job.tempImage {
		if job.original == nil {
			return "", nil, notShared
		}
		base = os.TempDir()
	}
	file, expected, err := projectFile(base, job.name)
	if err != nil {
		return "", nil, err
	}
	if old := job.original; old != nil && (!os.SameFile(old, expected) || old.Size() != expected.Size() || !old.ModTime().Equal(expected.ModTime())) {
		return "", nil, errors.New("结果文件已变化，未发送")
	}
	f, err := os.Open(file)
	if err != nil {
		return "", nil, errors.New("文件不可读")
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(expected, actual) {
		return "", nil, notShared
	}
	head, err := io.ReadAll(io.LimitReader(f, 512))
	if err != nil {
		return "", nil, errors.New("读取文件失败")
	}
	if job.tempImage && (imageSuffix(head) == "" || actual.Size() > maxUploadImage) {
		return "", nil, notShared
	}
	kind := "file"
	name := filepath.Base(file)
	var data bytes.Buffer
	w := multipart.NewWriter(&data)
	if imageSuffix(head) != "" && actual.Size() <= maxUploadImage {
		kind = "image"
		err = w.WriteField("image_type", "message")
	} else {
		err = w.WriteField("file_type", "stream")
		if err == nil {
			err = w.WriteField("file_name", name)
		}
	}
	if err != nil {
		return "", nil, err
	}
	part, err := w.CreateFormFile(kind, name)
	if err != nil {
		return "", nil, err
	}
	size, err := io.Copy(part, io.MultiReader(bytes.NewReader(head), io.LimitReader(f, maxFileSize-int64(len(head))+1)))
	if err != nil || size != actual.Size() || size > maxFileSize {
		return "", nil, errors.New("读取失败或文件正在变化")
	}
	if after, e := f.Stat(); e != nil || !after.ModTime().Equal(expected.ModTime()) || after.Size() != expected.Size() {
		return "", nil, errors.New("文件正在变化，未发送")
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return b.api.Upload(ctx, kind, w.FormDataContentType(), &data)
}

func (b *bridge) transferFiles(ctx context.Context) {
	cleanAttachments(time.Now())
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			cleanAttachments(now)
		case job := <-b.uploads:
			b.mu.Lock()
			// Caston：结果入队后终端可能立即退出，仍须向原绑定交付已核对的文件。
			active, online := b.live[job.thread]
			if !b.state.On || b.state.Thread != job.thread || b.state.Changed != job.epoch || (!online && job.original == nil) || (online && active.Cwd != job.cwd) {
				b.mu.Unlock()
				continue
			}
			task, cancel := context.WithTimeout(ctx, 90*time.Second)
			b.cancelUpload = cancel
			b.mu.Unlock()
			kind, data, err := b.uploadFile(task, job)
			cancel()
			b.mu.Lock()
			b.cancelUpload = nil
			if b.state.On && b.state.Thread == job.thread && b.state.Changed == job.epoch {
				if err != nil {
					log.Print(err)
					b.say(err.Error())
				} else {
					b.push(kind, data)
				}
			}
			b.mu.Unlock()
		}
	}
}
