// Caston · 管理已注册的用户服务及启动器生命周期。

// Package service 封装后台进程的启动、退出和跨平台服务管理。
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Caston：重启交给安装时注册的用户服务管理器，避免额外启动一个飞书接收进程。
func Restart() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.CommandContext(ctx, "systemctl", "--user", "restart", "codex-feishu-bridge.service")
	case "darwin":
		cmd = exec.CommandContext(ctx, "launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/local.codex-feishu-bridge", os.Getuid()))
	case "windows":
		// Caston：计划任务先进入就绪状态，旧进程稍后才释放接收锁。等它退出再启动下一实例。
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference = 'Stop'
$task = Get-ScheduledTask -TaskPath '\' -TaskName 'Codex-Feishu-Bridge'
if ($task.State -eq 'Running') {
    Stop-ScheduledTask -InputObject $task
    while ((Get-ScheduledTask -TaskPath '\' -TaskName $task.TaskName).State -eq 'Running') {
        Start-Sleep -Milliseconds 200
    }
}
$dir = Split-Path -Parent $task.Actions[0].Execute
while (Get-CimInstance Win32_Process -Filter "Name='codex-feishu-bridge.exe' OR Name='codex-feishu-bridge-service.exe'" | Where-Object {
    $_.ExecutablePath -and (Split-Path -Parent $_.ExecutablePath) -eq $dir -and $_.CommandLine -match '\sserve(\s|$)'
}) {
    Start-Sleep -Milliseconds 200
}
Start-ScheduledTask -InputObject $task`)
	default:
		return errors.New("当前系统不支持服务重启")
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return errors.New("重启等待超时，请检查服务状态")
	}
	if err != nil {
		return fmt.Errorf("重启失败，请确认已通过安装脚本注册用户服务：%w", err)
	}
	fmt.Println("已提交服务重启请求，飞书长连接将自动重建。")
	return nil
}

func WaitForLauncher(input io.Reader, cancel context.CancelFunc) {
	defer cancel()
	_, _ = io.Copy(io.Discard, input)
}
