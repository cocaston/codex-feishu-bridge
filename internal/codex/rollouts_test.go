// Caston · 验证主会话隔离、名称更新及不完整的 JSONL 记录。

package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gofrs/flock"
)

const originalID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

func writeRollout(t *testing.T, home, tid, source, origin string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "01", "01")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "rollout-2026-01-01T00-00-00-"+tid+".jsonl")
	raw, err := json.Marshal(object{"type": "session_meta", "payload": object{"id": tid, "cwd": home, "source": source, "originator": origin, "model_provider": "openai", "creator_user_id": "user", "creator_account_id": "account"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(file, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestRolloutSelection(t *testing.T) {
	cli := Client{Home: t.TempDir()}
	file := writeRollout(t, cli.Home, originalID, "cli", "codex-tui")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	idx := filepath.Join(cli.Home, "session_index.jsonl")
	names := fmt.Sprintf("{\"id\":%q,\"thread_name\":\"first\"}\ninvalid\n{\"id\":%q,\"thread_name\":\"last\"}\n", originalID, originalID)
	if err = os.WriteFile(idx, []byte(names), 0600); err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	str := string(raw)
	for _, bad := range []string{
		strings.TrimSpace(str), strings.Replace(str, originalID, "aaaaaaaa-bbbb-cccc-dddd-000000000002", 1),
		strings.Replace(str, `"cli"`, `{"subagent":"review"}`, 1),
		strings.Replace(str, `"cli"`, `"cli","thread_source":"tui_side_chat"`, 1),
		strings.Replace(str, `"cli"`, `"cli","attached_thread_parent_id":"other"`, 1),
		strings.Replace(str, `"cli"`, `"cli","agent_path":"/root/a"`, 1),
	} {
		write(bad)
		if _, err := cli.LookupSession(originalID); !os.IsNotExist(err) {
			t.Fatal("unexpected thread", err)
		}
	}
	write(strings.Replace(str, `"cli"`, `"cli","instructions":"`+strings.Repeat("a", 128<<10)+`"`, 1))
	s, err := cli.LookupSession(originalID)
	if err != nil || s.Name != "last" || s.User != "user" || s.Account != "account" || s.Provider != "openai" {
		t.Fatal("metadata", err)
	}
}

func TestLiveIndex(t *testing.T) {
	cli := Client{Home: t.TempDir()}
	file := writeRollout(t, cli.Home, originalID, "cli", "codex-tui")
	locks := filepath.Join(cli.Home, "thread-writer-locks")
	if err := os.Mkdir(locks, 0700); err != nil {
		t.Fatal(err)
	}
	lock := flock.New(filepath.Join(locks, originalID+".lock"))
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	idx := Index{Home: cli.Home}
	check := func(want int) {
		t.Helper()
		got, err := idx.Discover()
		if err != nil || len(got) != want || want == 1 && got[originalID].File != file {
			t.Fatal("live index", len(got), err)
		}
	}
	check(1)
	check(1)
	if err := os.Rename(file, filepath.Join(cli.Home, filepath.Base(file))); err != nil {
		t.Fatal(err)
	}
	check(0)
	writeRollout(t, cli.Home, originalID, "cli", "codex-tui")
	check(1)
	if err := lock.Unlock(); err != nil {
		t.Fatal(err)
	}
	check(0)
}

func TestEditorTerminal(t *testing.T) {
	cli := Client{Home: t.TempDir()}
	writeRollout(t, cli.Home, originalID, "vscode", "codex-tui")
	writeRollout(t, cli.Home, "aaaaaaaa-bbbb-cccc-dddd-000000000001", "vscode", "Codex Desktop")
	rows, err := cli.LookupSession(originalID)
	if err != nil || rows.ID != originalID {
		t.Fatal("editor terminal discovery", err)
	}
	if _, err := cli.LookupSession("aaaaaaaa-bbbb-cccc-dddd-000000000001"); !os.IsNotExist(err) {
		t.Fatal("desktop session included")
	}
}
