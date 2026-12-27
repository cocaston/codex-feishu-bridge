// Caston · 验证辅助命令从启动起就没有控制台，且保留退出状态。

package service

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowlessCommand(t *testing.T) {
	if os.Getenv("BRIDGE_WINDOW_TEST_CHILD") == "1" {
		hwnd, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		if hwnd != 0 {
			os.Exit(1)
		}
		os.Exit(42)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := Command(ctx, os.Args[0], "-test.run=^TestWindowlessCommand$")
	cmd.Env = append(os.Environ(), "BRIDGE_WINDOW_TEST_CHILD=1")
	if err, ok := cmd.Run().(*exec.ExitError); !ok || err.ExitCode() != 42 {
		t.Fatalf("expected a console-free process returning 42, got %v", err)
	}
}

func TestLauncherDisconnect(t *testing.T) {
	input, parent, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	defer parent.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go WaitForLauncher(input, cancel)
	select {
	case <-ctx.Done():
		t.Fatal("quit before launcher exited")
	case <-time.After(50 * time.Millisecond):
	}
	if err = parent.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("receiver remained after launcher exit")
	}
}
