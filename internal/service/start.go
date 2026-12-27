// Caston · 首次扫码后复用安装包的用户服务配置。
package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func Activate() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		const base = "/usr/lib/codex-feishu-bridge"
		// Caston · 源码安装由 install.sh 在配对后继续配置服务。
		if exe == base+"/dist/linux-amd64/codex-feishu-bridge" {
			cmd = exec.Command(base+"/configure", "activate")
		}
	case "windows":
		base := filepath.Join(os.Getenv("LOCALAPPDATA"), "CodexFeishuBridge")
		if strings.EqualFold(exe, filepath.Join(base, "codex-feishu-bridge.exe")) {
			cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "RemoteSigned", "-File", filepath.Join(base, "install.ps1"), "-Activate")
		}
	}
	if cmd == nil {
		return nil
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("配对已保存，启动服务失败，请重新运行安装向导以完成服务配置：%w", err)
	}
	fmt.Println("已启动后台服务。请在 Codex /hooks 核对并信任 Bridge 钩子。")
	return nil
}
