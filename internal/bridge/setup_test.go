// Caston · 使用临时目录和模拟扫码结果验证配对流程。

package bridge

import (
	"bytes"
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"

	"codex-feishu-bridge/internal/feishu"
	"github.com/gofrs/flock"
)

func TestSetup(t *testing.T) {
	saved := root
	t.Cleanup(func() { root = saved })
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := config{AppID: "cli_old_application", Secret: "private-key", Owner: "ou_old_owner", Chat: "oc_old_chat", Codex: bin}
	for _, tc := range []struct {
		name, input string
		pair, fail  bool
	}{
		{"default", "\n", false, false}, {"keep", "1\n", false, false}, {"EOF", "", false, false},
		{"invalid", "yes\n1\n", false, false}, {"replace", "x\n2\n", true, false},
		{"expired", "2\n", true, true}, {"missingOwner", "2\n", true, true},
		{"changed", "2\n", true, true}, {"broken", "1\n", false, false},
		{"first", "", true, false}, {"repair", "2\n", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root = t.TempDir()
			file := path("config.json")
			if tc.name == "first" || tc.name == "repair" {
				t.Setenv("PATH", root)
				name := "codex"
				if runtime.GOOS == "windows" {
					name += ".exe"
				}
				if err := os.WriteFile(path(name), []byte("fake"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "broken" || tc.name == "repair" {
				if err := os.WriteFile(file, []byte("{private-key"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if tc.name != "first" {
				if err := saveJSON(file, old); err != nil {
					t.Fatal(err)
				}
			}
			before, err := os.ReadFile(file)
			if err != nil && tc.name != "first" {
				t.Fatal(err)
			}
			var out bytes.Buffer
			called := false
			err = setup(strings.NewReader(tc.input), &out, func() (feishu.Registration, error) {
				called = true
				r := feishu.Registration{App: "new-app", Secret: "new-secret"}
				r.User.ID = "new-owner"
				switch tc.name {
				case "expired":
					return feishu.Registration{}, errors.New("expired")
				case "missingOwner":
					r.User.ID = ""
				case "changed":
					before = []byte("external update")
					if err := os.WriteFile(file, before, 0600); err != nil {
						t.Fatal(err)
					}
				}
				return r, nil
			})
			if called != tc.pair || (err != nil) != tc.fail {
				t.Fatalf("pair=%v err=%v", called, err)
			}
			for _, s := range []string{old.AppID, old.Owner, old.Chat, old.Secret, "new-secret"} {
				if strings.Contains(out.String(), s) {
					t.Fatal("unmasked credential")
				}
			}
			if tc.name == "default" && !strings.Contains(out.String(), "cli_…tion") {
				t.Fatal("missing preview")
			}
			if !called || tc.fail {
				after, err := os.ReadFile(file)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("unexpected config change")
				}
				return
			}
			var got config
			if err := readJSON(file, &got); err != nil {
				t.Fatal(err)
			}
			if got.AppID != "new-app" || got.Secret != "new-secret" || got.Owner != "new-owner" || got.Chat != "" || (tc.name == "replace" && got.Codex != bin) {
				t.Fatal("wrong replacement")
			}
		})
	}
}

func TestSetupGuards(t *testing.T) {
	saved := root
	t.Cleanup(func() { root = saved })
	root = t.TempDir()
	if err := runSetup([]string{"--unknown"}); err == nil || !strings.Contains(err.Error(), "用法") {
		t.Fatal(err)
	}
	lock := flock.New(path("setup.lock"))
	if err := lock.Lock(); err != nil {
		t.Fatal(err)
	}
	defer lock.Unlock()
	for _, args := range [][]string{nil, {"--terminal"}} {
		if err := runSetup(args); err == nil || !strings.Contains(err.Error(), "已有配对") {
			t.Fatal(err)
		}
	}
}

func TestPairTerminalRedirect(t *testing.T) {
	original := os.Stdout
	f, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	os.Stdout = f
	defer func() { os.Stdout = original }()
	t.Setenv("DISPLAY", ":1")
	t.Setenv("SSH_CONNECTION", "")
	for _, explicit := range []bool{true, false} {
		if !explicit {
			t.Setenv("SSH_CONNECTION", "ssh")
		}
		if _, err := pairFeishu(explicit); err == nil || !strings.Contains(err.Error(), "交互终端") {
			t.Fatal(err)
		}
	}
	if n, err := f.Seek(0, 1); err != nil || n != 0 {
		t.Fatal("pairing info written to redirected output")
	}
}
