// Caston · 从写锁和 JSONL 记录还原在线会话状态。

package codex

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

type Session struct {
	ID, Cwd, Name, File, Provider, User, Account string
	Turn, Progress, Result, ResultTurn           string
	Started, Updated                             int64
}

// Caston：只在新写锁出现时查找记录，轮询期间复用已定位的路径。
type Index struct {
	Home  string
	files map[string]Session
	names namesIndex
}

func (idx *Index) Discover() (map[string]Session, error) {
	live := map[string]Session{}
	locked := map[string]bool{}
	missing := map[string]bool{}
	locks, err := filepath.Glob(filepath.Join(idx.Home, "thread-writer-locks", "????????-????-????-????-????????????.lock"))
	if err != nil {
		return nil, err
	}

	// Caston：历史线程也有锁文件，只有写锁正在被持有时才列入手机菜单。
	for _, p := range locks {
		l := flock.New(p, flock.SetFlag(os.O_RDONLY))
		free, e := l.TryRLock()
		l.Close()
		if e == nil && !free {
			tid := strings.TrimSuffix(filepath.Base(p), ".lock")
			locked[tid] = true
			if _, ok := idx.files[tid]; !ok {
				missing[tid] = true
			}
		}
	}
	if len(missing) > 0 {
		files, err := rollouts(idx.Home, missing)
		if err != nil {
			return nil, err
		}
		if idx.files == nil {
			idx.files = map[string]Session{}
		}
		for _, s := range files {
			if _, ok := idx.files[s.ID]; !ok {
				idx.files[s.ID] = s
			}
		}
	}
	idx.names.refresh(idx.Home)
	for tid, s := range idx.files {
		if !locked[tid] {
			delete(idx.files, tid)
			continue
		}
		info, e := os.Lstat(s.File)
		if e != nil || !info.Mode().IsRegular() {
			delete(idx.files, tid)
			continue
		}
		if s.Cwd == "" && !s.ReadHeader() {
			continue
		}
		idx.files[tid] = s
		s.Updated = info.ModTime().Unix()
		s.Name = idx.names.names[tid]
		live[tid] = s
	}
	return live, nil
}

type Record struct {
	Timestamp time.Time
	Payload   struct {
		Type, Role, Name, Phase string
		Arguments               json.RawMessage
		Turn                    string `json:"turn_id"`
		Started                 int64  `json:"started_at"`
		Last                    string `json:"last_agent_message"`
		Content                 []struct{ Text string }
		Meta                    json.RawMessage `json:"internal_chat_message_metadata_passthrough"`
		Settings                struct {
			Provider string `json:"model_provider_id"`
		} `json:"thread_settings"`
	}
}

type Reader struct {
	Session
	offset        int64
	ReopenedAfter time.Time
}

func (r *Reader) Read(since time.Time, mobilePrefix string) ([]Record, error) {
	f, err := os.Open(r.File)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, e := f.Stat(); e == nil && st.Size() < r.offset {
		r.offset = 0
	}
	if _, err = f.Seek(r.offset, 0); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(f)
	var events []Record
	for {
		line, e := reader.ReadBytes('\n')
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		r.offset += int64(len(line))
		var rec Record
		if json.Unmarshal(line, &rec) != nil {
			continue
		}
		p := rec.Payload
		switch p.Type {
		case "task_started":
			// Caston：异常退出可能缺失结束记录，恢复后不能向旧轮次追加消息。
			if !rec.Timestamp.After(r.ReopenedAfter) {
				continue
			}
			r.Turn = p.Turn
			r.Started = p.Started
			r.Progress = ""
		case "task_complete":
			r.Turn = ""
			r.Result = p.Last
			r.ResultTurn = p.Turn
		case "turn_aborted":
			r.Turn = ""
			r.Result = "本轮已中断"
		case "thread_settings_applied":
			if p.Settings.Provider != "" {
				r.Provider = p.Settings.Provider
			}
			continue
		case "message":
			if len(p.Content) == 0 {
				continue
			}
			if p.Role == "assistant" && p.Phase == "commentary" {
				r.Progress = p.Content[len(p.Content)-1].Text
			}
			if p.Role != "user" || len(p.Meta) == 0 && !strings.HasPrefix(p.Content[len(p.Content)-1].Text, mobilePrefix) {
				continue
			}
		case "function_call":
			if !strings.HasSuffix(p.Name, "request_user_input_async") && !strings.HasSuffix(p.Name, "request_user_input") && !strings.HasSuffix(p.Name, "send_message_to_user_async") {
				continue
			}
		default:
			continue
		}
		if rec.Timestamp.After(since) {
			events = append(events, rec)
		}
	}
	return events, nil
}
