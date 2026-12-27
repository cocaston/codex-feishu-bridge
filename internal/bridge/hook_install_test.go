// Caston · 验证各平台钩子命令和重复安装，不触发实际钩子。

package bridge

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestHookCommand(t *testing.T) {
	for _, tc := range []struct{ platform, path, want string }{
		{"windows", `C:\Users\test\bridge.exe`, `& 'C:\Users\test\bridge.exe' hook`},
		{"windows", `C:\A B\O'Neil\$test.exe`, `& 'C:\A B\O''Neil\$test.exe' hook`},
		{"linux", "/opt/A B/bridge", "'/opt/A B/bridge' hook"},
		{"darwin", "/opt/O'Neil/bridge", `'/opt/O'\''Neil/bridge' hook`},
	} {
		if got := hookCommand(tc.path, tc.platform); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.platform, got, tc.want)
		}
	}
}

func TestHookInstallUpgrade(t *testing.T) {
	old := codexCLI.Home
	codexCLI.Home = t.TempDir()
	t.Cleanup(func() { codexCLI.Home = old })
	file := filepath.Join(codexCLI.Home, "hooks.json")
	seed := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"keep"}]},{"hooks":[{"type":"command","command":"old","statusMessage":"Codex Feishu Bridge"}]}]}}`
	if err := os.WriteFile(file, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installHooks(true); err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Hooks map[string][]struct {
				Hooks []struct{ Command, StatusMessage string }
			}
		}
		if err := readJSON(file, &cfg); err != nil {
			t.Fatal(err)
		}
		for _, event := range []string{"UserPromptSubmit", "PermissionRequest", "SessionEnd", "Stop", "PreCompact"} {
			groups := cfg.Hooks[event]
			if event == "Stop" {
				if len(groups) != 2 || groups[0].Hooks[0].Command != "keep" {
					t.Fatal("other hook changed")
				}
				groups = groups[1:]
			}
			if len(groups) != 1 || len(groups[0].Hooks) != 1 || groups[0].Hooks[0].Command != hookCommand(bin, runtime.GOOS) {
				t.Fatal("incorrect hook", event)
			}
		}
	}
}
