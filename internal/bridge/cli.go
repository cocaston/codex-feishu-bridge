// Caston · 解析子命令、定位配置并启动相应的操作。

package bridge

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"codex-feishu-bridge/internal/codex"
	"codex-feishu-bridge/internal/service"
)

func Run() error {
	user, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	root = os.Getenv("CODEX_FEISHU_HOME")
	if root == "" {
		root = filepath.Join(user, ".config", "codex-feishu-bridge")
	}
	codexCLI.Home = os.Getenv("CODEX_HOME")
	if codexCLI.Home == "" {
		codexCLI.Home = filepath.Join(user, ".codex")
	}
	if len(os.Args) < 2 || os.Args[1] == "--help" || os.Args[1] == "help" || os.Args[1] == "-h" {
		fmt.Println("codex-feishu-bridge setup [--terminal] | restart | doctor | version")
		fmt.Println("codex-feishu-bridge serve | hooks install/remove | hook | grants | revoke ID")
		return nil
	}
	if os.Args[1] == "restart" {
		if len(os.Args) != 2 {
			return errors.New("用法：codex-feishu-bridge restart")
		}
		return service.Restart()
	}
	if os.Args[1] == "version" || os.Args[1] == "--version" {
		fmt.Println("codex-feishu-bridge 0.1.2")
		return nil
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	switch os.Args[1] {
	case "setup":
		return runSetup(os.Args[2:])
	case "hook":
		return hookClient()
	case "hooks":
		if len(os.Args) != 3 || (os.Args[2] != "install" && os.Args[2] != "remove") {
			return errors.New("hooks install 或 hooks remove")
		}
		return installHooks(os.Args[2] == "install")
	case "doctor":
		c := config{}
		err := readJSON(path("config.json"), &c)
		fmt.Println("配置", root, "已配对", err == nil && c.Owner != "" && c.AppID != "" && c.Secret != "")
		if c.Codex == "" {
			c.Codex = "codex"
		}
		bin, e := exec.LookPath(c.Codex)
		if e != nil {
			return e
		}
		fmt.Println("Codex", bin)
		all, e := (&codex.Index{Home: codexCLI.Home}).Discover()
		if e != nil {
			return e
		}
		for _, s := range all {
			fmt.Println(sessionLabel(s))
		}
		fmt.Println("活跃主会话", len(all))
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		loaded, err := codexCLI.LoadedThreads(ctx)
		if err != nil {
			fmt.Println("共享 CLI 不可达，独立终端仅支持 /queue 投递")
		} else {
			count := 0
			for tid := range loaded {
				if s, ok := all[tid]; ok {
					fmt.Println("支持手机优先", sessionLabel(s))
					count++
				}
			}
			fmt.Println("共享 CLI 会话", count)
			if count < len(all) {
				fmt.Println("独立终端如需手机优先，请用 codex --remote unix:// 连接本机服务。")
			}
		}
		return nil
	case "grants", "revoke":
		return manageGrants()
	case "serve":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
		defer cancel()
		// Caston：Windows 计划任务无控制台，连接和启动错误写入本机日志。
		if runtime.GOOS == "windows" && len(os.Args) == 3 && os.Args[2] == "--background" {
			file, err := os.OpenFile(path("serve.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			log.SetOutput(file)
			// Caston：启动器退出会关闭管道。只取消接收服务，不影响桌面 Codex。
			go service.WaitForLauncher(os.Stdin, cancel)
		}
		return serve(ctx)
	default:
		return fmt.Errorf("未知命令 %q", strings.TrimSpace(os.Args[1]))
	}
}
