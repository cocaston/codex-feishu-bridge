// Caston · 从 Codex 的 JSONL 记录发现主会话，只用名称索引补充显示标题。

package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var threadID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidThreadID(id string) bool { return threadID.MatchString(id) }

// Caston：仅定位在线写锁或补发摘要指定的会话，归档目录不参与发现。
func rollouts(home string, wanted map[string]bool) ([]Session, error) {
	var files []Session
	root := filepath.Join(home, "sessions")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		name, ok := strings.CutSuffix(d.Name(), ".jsonl")
		if !ok || !strings.HasPrefix(name, "rollout-") || len(name) < len("rollout-")+36 {
			return nil
		}
		tid := name[len(name)-36:]
		if !wanted[tid] || !threadID.MatchString(tid) {
			return nil
		}
		info, e := d.Info()
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil {
			return e
		}
		if info.Mode().IsRegular() {
			files = append(files, Session{ID: tid, File: path, Updated: info.ModTime().Unix()})
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool {
		if files[i].Updated == files[j].Updated {
			return files[i].ID < files[j].ID
		}
		return files[i].Updated > files[j].Updated
	})
	return files, err
}

func (s *Session) ReadHeader() bool {
	f, err := os.Open(s.File)
	if err != nil {
		return false
	}
	defer f.Close()
	line, err := bufio.NewReader(io.LimitReader(f, 8<<20)).ReadBytes('\n')
	if err != nil {
		return false
	}
	var header struct {
		Type    string
		Payload struct {
			ID, Cwd, Originator, Source string
			ThreadSource                string  `json:"thread_source"`
			AgentPath                   *string `json:"agent_path"`
			Parent                      *string `json:"attached_thread_parent_id"`
			Provider                    string  `json:"model_provider"`
			User                        string  `json:"creator_user_id"`
			Account                     string  `json:"creator_account_id"`
		}
	}
	if json.Unmarshal(line, &header) != nil || header.Type != "session_meta" {
		return false
	}
	p := header.Payload
	// Caston：允许编辑器里的 TUI，排除桌面客户端、子代理及侧边对话。
	if p.ID != s.ID || p.Originator != "codex-tui" || (p.Source != "cli" && p.Source != "vscode") ||
		(p.ThreadSource != "" && p.ThreadSource != "user") || p.AgentPath != nil || p.Parent != nil ||
		!filepath.IsAbs(p.Cwd) || strings.ContainsAny(p.Cwd, "\r\n") {
		return false
	}
	s.Cwd, s.Provider, s.User, s.Account = p.Cwd, p.Provider, p.User, p.Account
	return true
}

type namesIndex struct {
	modified time.Time
	names    map[string]string
}

func (idx *namesIndex) refresh(home string) {
	file := filepath.Join(home, "session_index.jsonl")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		*idx = namesIndex{}
		return
	}
	if info.ModTime().Equal(idx.modified) {
		return
	}
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	names := map[string]string{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var item struct {
			ID   string
			Name string `json:"thread_name"`
		}
		if json.Unmarshal(scanner.Bytes(), &item) == nil {
			names[item.ID] = item.Name
		}
	}
	if scanner.Err() == nil {
		idx.modified, idx.names = info.ModTime(), names
	}
}

func (c Client) LookupSession(tid string) (Session, error) {
	files, err := rollouts(c.Home, map[string]bool{tid: true})
	if err != nil {
		return Session{}, err
	}
	for _, s := range files {
		if s.ReadHeader() {
			var idx namesIndex
			idx.refresh(c.Home)
			s.Name = idx.names[tid]
			return s, nil
		}
	}
	return Session{}, os.ErrNotExist
}
