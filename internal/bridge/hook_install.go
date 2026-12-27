// Caston · 安装与移除当前用户的 Codex 钩子，保留其他配置。

package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func hookCommand(bin, platform string) string {
	// Caston：Windows 上 Codex 用 PowerShell 执行钩子，路径字符串须由 & 调用。
	if platform == "windows" {
		return "& '" + strings.ReplaceAll(bin, "'", "''") + "' hook"
	}
	return "'" + strings.ReplaceAll(bin, "'", "'\\''") + "' hook"
}

func installHooks(add bool) error {
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	command := hookCommand(bin, runtime.GOOS)
	p := filepath.Join(codexCLI.Home, "hooks.json")
	doc := object{}
	data, err := os.ReadFile(p)
	if err == nil {
		if err = json.Unmarshal(data, &doc); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if doc == nil {
		return errors.New("hooks.json 格式无效")
	}
	if doc["hooks"] == nil {
		doc["hooks"] = object{}
	}
	hooks, ok := doc["hooks"].(object)
	if !ok {
		return errors.New("hooks 格式无效")
	}
	const mark = "Codex Feishu Bridge"
	for _, event := range []string{"UserPromptSubmit", "Stop", "PreCompact", "SessionEnd", "PermissionRequest"} {
		groups, ok := hooks[event].([]any)
		if !ok && hooks[event] != nil {
			return fmt.Errorf("%s 格式无效", event)
		}
		var keep []any
		for _, raw := range groups {
			group, _ := raw.(object)
			cmds, _ := group["hooks"].([]any)
			if len(cmds) == 1 {
				cmd, _ := cmds[0].(object)
				if cmd["statusMessage"] == mark {
					continue
				}
				if text, _ := cmd["command"].(string); add && strings.Contains(text, "AGENT_RULE/") && strings.Contains(text, ".py") {
					return errors.New("检测到旧 Python 飞书钩子，请先迁移，避免重复审批")
				}
			}
			keep = append(keep, raw)
		}
		if add {
			timeout := 15
			if event == "PermissionRequest" {
				timeout = 120
			}
			keep = append(keep, object{"hooks": []object{{"type": "command", "command": command, "timeout": timeout, "statusMessage": mark}}})
		}
		if len(keep) > 0 {
			hooks[event] = keep
		} else {
			delete(hooks, event)
		}
	}
	if err := os.MkdirAll(codexCLI.Home, 0700); err != nil {
		return err
	}
	if data != nil {
		if err := os.WriteFile(p+".bak-"+id()[:10], data, 0600); err != nil {
			return err
		}
	}
	return saveJSON(p, doc)
}
