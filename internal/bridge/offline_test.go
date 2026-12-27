// Caston · 在隔离目录中验证离线检测、卡片和在线切换。

package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codex-feishu-bridge/internal/codex"
)

const originalID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func recoveryBridge(t *testing.T) *bridge {
	oldRoot := root
	root = t.TempDir()
	t.Cleanup(func() { root = oldRoot })
	return &bridge{state: state{Thread: originalID, On: true, Seen: map[string]int64{}}, actions: map[string]*action{}, live: map[string]session{}, out: make(chan outbound, 16), inputs: make(chan delivery, 2)}
}

func TestOfflineCard(t *testing.T) {
	for _, normal := range []bool{true, false} {
		b := recoveryBridge(t)
		s := session{ID: originalID, Result: "已完成"}
		now := time.Now()
		pending := make(chan string, 1)
		b.actions["old"] = &action{answer: pending}
		if normal {
			b.sessionEnded(s)
		}
		b.checkSession(s, now)
		if len(pending) != 1 || <-pending != "" {
			t.Fatal("approval remained active")
		}
		b.checkSession(session{}, now.Add(time.Second))
		if !normal && len(b.out) != 0 {
			t.Fatal("transient absence reported")
		}
		b.checkSession(session{}, now.Add(4*time.Second))
		b.sessionEnded(s)
		if len(b.out) != 1 {
			t.Fatal("missing or duplicate card")
		}
		card := (<-b.out).content
		for _, want := range []string{"切换会话", "暂停通知", "已完成"} {
			if !strings.Contains(card, want) {
				t.Fatal(want)
			}
		}
		b.route("追加消息")
		if len(b.inputs) != 0 || !strings.Contains((<-b.out).content, "未投递") {
			t.Fatal("offline routing")
		}
	}
}

func TestRecoveryStates(t *testing.T) {
	now := time.Now()
	b := recoveryBridge(t)
	s := session{ID: originalID}
	b.checkSession(s, now)
	b.live[s.ID] = s
	b.checkSession(session{}, now.Add(time.Second))
	if len(b.out) != 0 || !b.recovery.missing.IsZero() {
		t.Fatal("transient return")
	}
	delete(b.live, s.ID)
	b.live["other"] = session{ID: "other"}
	b.checkSession(s, now.Add(2*time.Second))
	if b.state.Thread != originalID {
		t.Fatal("automatic switch")
	}
	b.state.On = false
	b.checkSession(s, now.Add(time.Minute))
	if len(b.out) != 0 {
		t.Fatal("notification while paused")
	}
}

func TestRecoveredHistory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "history")
	raw := `{"timestamp":"2026-01-01T00:00:00Z","payload":{"type":"task_started","turn_id":"old"}}
{"timestamp":"2026-01-01T00:00:01Z","payload":{"type":"function_call","name":"request_user_input"}}
`
	if err := os.WriteFile(file, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	r := codex.Reader{Session: session{File: file}, ReopenedAfter: at}
	events, err := r.Read(at, prefix)
	if err != nil || len(events) != 0 || r.Turn != "" {
		t.Fatal("stale events on resume", err)
	}
}

func TestLiveSwitch(t *testing.T) {
	b := recoveryBridge(t)
	const second = "11111111-2222-3333-4444-555555555555"
	b.live[originalID] = session{ID: originalID, Updated: 2}
	b.live[second] = session{ID: second, Updated: 1}
	b.state.On = false
	b.route("你好")
	if !b.state.On || b.state.Thread != originalID || len(b.inputs) > 0 || !strings.Contains((<-b.out).content, "已开启") {
		t.Fatal("first input should only wake")
	}
	b.route("/list")
	<-b.out
	if len(b.state.Menu) != 2 || b.state.Menu[1] != second {
		t.Fatal("unstable list")
	}
	b.route("/stop")
	<-b.out
	b.route("/switch 2")
	if b.state.Thread != second || !b.state.On || len(b.actions) != 0 {
		t.Fatal("switch failed")
	}
	<-b.out
	b.route("test")
	if job := <-b.inputs; job.s.ID != second || job.epoch != b.state.Changed {
		t.Fatal("delivery target")
	}
	b.desktop(originalID, "desktop", b.state.Changed+10)
	if b.state.On || b.state.Thread != originalID || !strings.Contains((<-b.out).content, "已暂停") {
		t.Fatal("desktop did not take over")
	}
	b.desktop(originalID, "desktop again", b.state.Changed+10)
	if len(b.out) != 0 {
		t.Fatal("duplicate pause notice")
	}
}

func TestLiveCommands(t *testing.T) {
	b := recoveryBridge(t)
	b.live[originalID] = session{ID: originalID}
	for _, cmd := range []string{"/new", "/history", "/resume", "/恢复"} {
		b.route(cmd)
		if len(b.inputs) != 0 || len(b.actions) != 0 || !strings.Contains((<-b.out).content, "未知命令") {
			t.Fatal(cmd)
		}
	}
	b.route("/list")
	<-b.out
	delete(b.live, originalID)
	b.route("/switch 1")
	if !strings.Contains((<-b.out).content, "离线") || b.state.Thread != originalID {
		t.Fatal("stale menu")
	}
	b.route("/switch")
	if len(b.state.Menu) != 0 || !strings.Contains((<-b.out).content, "电脑") {
		t.Fatal("empty list")
	}
}
