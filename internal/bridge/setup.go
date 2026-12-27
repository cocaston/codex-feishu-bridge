// Caston · 展示现有配置，只有成功配对并复核原文件后才更新凭据。

package bridge

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"codex-feishu-bridge/internal/feishu"
	"codex-feishu-bridge/internal/service"

	"github.com/gofrs/flock"
)

func maskedID(value string) string {
	if value == "" {
		return "未设置"
	}
	if len(value) <= 8 {
		return "****"
	}
	return fmt.Sprintf("%q", value[:4]+"…"+value[len(value)-4:])
}

func setup(in io.Reader, out io.Writer, pair func() (feishu.Registration, error)) error {
	file := path("config.json")
	original, err := os.ReadFile(file)
	exists := err == nil
	if !exists && !os.IsNotExist(err) {
		return err
	}
	var old config
	fmt.Fprintln(out, "配置文件", file)
	if exists {
		if json.Unmarshal(original, &old) != nil {
			old = config{}
			fmt.Fprintln(out, "现有配置无法解析，覆盖后将丢失原内容。")
		} else {
			secret := "未设置"
			if old.Secret != "" {
				secret = "已设置"
			}
			fmt.Fprintf(out, "应用 ID %s\n用户 Open ID %s\n私聊 ID %s\n应用密钥 %s\n", maskedID(old.AppID), maskedID(old.Owner), maskedID(old.Chat), secret)
			if old.Codex != "" {
				fmt.Fprintf(out, "Codex %q\n", old.Codex)
			} else {
				fmt.Fprintln(out, "Codex 使用系统 PATH")
			}
		}
		fmt.Fprintln(out, "重新扫码成功后将替换飞书凭据并清除旧私聊 ID。")
		scanner := bufio.NewScanner(in)
		for {
			fmt.Fprint(out, "1 保持原状（默认）  2 重新扫码并覆盖  [1/2] ")
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					return err
				}
				fmt.Fprintln(out, "已保留原配置。")
				return nil
			}
			choice := strings.TrimSpace(scanner.Text())
			if choice == "2" {
				break
			}
			if choice == "" || choice == "1" {
				fmt.Fprintln(out, "已保留原配置。")
				return nil
			}
			fmt.Fprintln(out, "请输入 1 或 2。")
		}
	} else {
		fmt.Fprintln(out, "尚未配置，开始首次扫码配对。")
	}
	bin := old.Codex
	if bin == "" {
		bin = "codex"
	}
	bin, err = exec.LookPath(bin)
	if err != nil {
		return err
	}
	result, err := pair()
	if err != nil {
		return err
	}
	if result.App == "" || result.Secret == "" || result.User.ID == "" {
		return errors.New("飞书未返回完整凭据和扫码人身份，未保存配置")
	}
	// Caston：扫码可能持续数分钟，提交时只替换用户刚才看到的配置。
	current, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if exists != (err == nil) || !bytes.Equal(original, current) {
		return errors.New("扫码期间配置已变更，未写入，请重新运行 setup")
	}
	cfg := config{AppID: result.App, Secret: result.Secret, Owner: result.User.ID, Codex: bin}
	if err = saveJSON(file, cfg); err != nil {
		return err
	}
	if exists {
		fmt.Fprintln(out, "已更新配对。请运行 codex-feishu-bridge restart 使新配置生效。")
	} else {
		fmt.Fprintln(out, "已配对。")
	}
	return nil
}

// Caston · 桌面向导和 SSH 可能同时打开，同一用户只允许发起一次扫码。
func runSetup(args []string) error {
	terminal := len(args) == 1 && args[0] == "--terminal"
	if len(args) != 0 && !terminal {
		return errors.New("用法：codex-feishu-bridge setup [--terminal]")
	}
	lock := flock.New(path("setup.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已有配对正在进行，请完成或退出原来的扫码窗口")
	}
	defer lock.Unlock()
	_, err = os.Stat(path("config.json"))
	first := os.IsNotExist(err)
	err = setup(os.Stdin, os.Stdout, func() (feishu.Registration, error) {
		return pairFeishu(terminal)
	})
	if err != nil || !first {
		return err
	}
	if os.Getenv("CODEX_FEISHU_HOME") != "" || os.Getenv("CODEX_HOME") != "" {
		fmt.Println("已使用自定义目录，请手动配置 hooks install 和 serve。")
		return nil
	}
	return service.Activate()
}

func pairFeishu(terminal bool) (feishu.Registration, error) {
	headless := runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == ""
	if !terminal && !headless && os.Getenv("SSH_CONNECTION") == "" {
		return feishu.Pair(path("pair-" + id()[:8] + ".png"))
	}
	info, err := os.Stdout.Stat()
	if err != nil {
		return feishu.Registration{}, err
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		return feishu.Registration{}, errors.New("请在交互终端运行 setup --terminal，避免二维码写入日志")
	}
	return feishu.Pair("")
}
