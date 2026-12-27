//go:build !windows

// Caston · Unix 上的后台子进程沿用服务管理器的运行环境。

package service

import (
	"context"
	"os/exec"
)

func Command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, binary, args...)
}
