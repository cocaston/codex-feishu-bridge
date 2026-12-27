// Caston · 验证重启补偿、收件人隔离及发送确认。

package bridge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func indexedBridge(t *testing.T) (*bridge, string) {
	t.Helper()
	b := recoveryBridge(t)
	old := codexCLI.Home
	codexCLI.Home = t.TempDir()
	t.Cleanup(func() { codexCLI.Home = old })
	b.cfg = config{AppID: "app", Secret: "secret", Owner: "owner", Codex: "codex"}
	if err := saveJSON(path("config.json"), b.cfg); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(codexCLI.Home, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "rollout-"+originalID+".jsonl")
	header := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"source":"cli","originator":"codex-tui","model_provider":"openai","creator_user_id":"user","creator_account_id":"account"}}`, originalID, codexCLI.Home)
	if err := os.WriteFile(file, []byte(header+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	b.change(originalID, true, time.Now().Add(-time.Minute).UnixMilli())
	return b, file
}

func TestReportRestart(t *testing.T) {
	b, _ := indexedBridge(t)
	s := session{ID: originalID}
	b.result(s, "turn", "任务完成\n密钥 private-value")
	b.result(s, "turn", "重复记录")
	if len(b.out) != 1 || len(b.state.Pending) != 1 {
		t.Fatal("duplicate report")
	}
	first := <-b.out
	raw, err := os.ReadFile(path("state.json"))
	if err != nil || strings.Contains(string(raw), "private-value") {
		t.Fatal("full answer stored")
	}
	b, err = newBridge()
	if err != nil {
		t.Fatal(err)
	}
	b.retryReports(time.Now())
	if len(b.out) != 1 {
		t.Fatal("missing replay")
	}
	m := <-b.out
	if m.key != first.key || !strings.Contains(m.content, "任务完成") {
		t.Fatal("changed UUID or body")
	}
	b.sent(m, false)
	b.retryReports(time.Now().Add(2 * time.Minute))
	if len(b.out) != 1 {
		t.Fatal("no retry")
	}
	b.sent(<-b.out, true)
	b, err = newBridge()
	if err != nil {
		t.Fatal(err)
	}
	b.result(s, "turn", "duplicate")
	if len(b.state.Pending) != 0 || len(b.out) != 0 {
		t.Fatal("repeated acknowledged result")
	}
	b.sessionEnded(s)
	if len(b.state.Pending) != 1 || !b.state.Pending[0].Ended {
		t.Fatal("end missing")
	}
	b.route("/stop")
	if len(b.state.Pending) != 0 {
		t.Fatal("stale pending after stop")
	}
}

func TestCatchUp(t *testing.T) {
	b, file := indexedBridge(t)
	raw := fmt.Sprintf(`{"timestamp":"%s","payload":{"type":"task_complete","turn_id":"late","last_agent_message":"late result"}}
`, time.Now().UTC().Format(time.RFC3339Nano))
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(raw); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	b.catchUp()
	b.catchUp()
	if len(b.out) != 1 || !strings.Contains((<-b.out).content, "late result") {
		t.Fatal("missed or duplicate result")
	}
	b.cfg.Owner = "other"
	if err := saveJSON(path("config.json"), b.cfg); err != nil {
		t.Fatal(err)
	}
	next, err := newBridge()
	if err != nil {
		t.Fatal(err)
	}
	next.catchUp()
	next.retryReports(time.Now())
	if next.state.On || len(next.state.Pending) > 0 || len(next.out) > 0 {
		t.Fatal("different owner")
	}
}

func TestCatchUpDesktop(t *testing.T) {
	b, file := indexedBridge(t)
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	raw := fmt.Sprintf(`{"timestamp":"%s","payload":{"type":"message","role":"user","content":[{"text":"desktop"}],"internal_chat_message_metadata_passthrough":{}}}
{"timestamp":"%s","payload":{"type":"task_complete","turn_id":"late","last_agent_message":"private"}}
`, stamp, stamp)
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(raw); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	b.catchUp()
	if b.state.On || len(b.state.Pending) != 0 {
		t.Fatal("desktop pause missed")
	}
}
