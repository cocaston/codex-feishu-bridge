#!/bin/sh
# Caston · 移除当前用户的程序和钩子，保留机器人配对、会话状态和授权。
set -eu
name=codex-feishu-bridge
exe="$HOME/.local/bin/$name"
case "$(uname -s)" in
 Linux)
  unit="$HOME/.config/systemd/user/$name.service"
  if [ -f "$unit" ]; then
   systemctl --user disable --now "$name.service"
   rm "$unit"
   systemctl --user daemon-reload
  fi ;;
 Darwin)
  launchctl bootout "gui/$(id -u)/local.codex-feishu-bridge" 2>/dev/null || true
  rm -f "$HOME/Library/LaunchAgents/local.codex-feishu-bridge.plist" ;;
esac
if [ -x "$exe" ]; then
 "$exe" hooks remove
 rm "$exe"
fi
echo "已卸载，配置目录仍保留在 ~/.config/codex-feishu-bridge"
