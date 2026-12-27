#!/bin/sh
# Caston · 用户级安装或升级，不改动其他项目的 Codex 配置。
set -eu
cd "$(dirname "$0")"
# Caston · 源码安装从仓库根目录构建，桌面安装包直接使用随包附带的程序。
if [ ! -d dist ] && [ -f ../go.mod ]; then cd ..; fi
name=codex-feishu-bridge
base="$HOME/.local/bin"
exe="$base/$name"
os=$(uname -s)
case "$os" in
 Linux) target=linux ;;
 Darwin) target=darwin ;;
 *) echo "请在 Windows 使用 install.ps1"; exit 1 ;;
esac
case "$(uname -m)" in
 x86_64|amd64) arch=amd64 ;;
 arm64|aarch64) arch=arm64 ;;
 *) echo "当前架构需要从源码构建";exit 1 ;;
esac
unit="$HOME/.config/systemd/user/$name.service"
plist="$HOME/Library/LaunchAgents/local.codex-feishu-bridge.plist"
domain="gui/$(id -u)"
if [ "$os" = Linux ] && systemctl --user is-active --quiet codex-feishu.service; then
 echo "原 Python 服务正在运行，请先决定是否迁移。";exit 1
fi
if [ -n "${CODEX_FEISHU_HOME:-}${CODEX_HOME:-}" ]; then
 echo "自定义配置目录请使用手动安装，为服务和钩子设置相同的环境变量。";exit 1
fi
mkdir -p "$base"
if [ "${1:-}" = --deb ]; then
 # Caston · 用户命令和服务指向同一包，避免旧副本遮挡 /usr/bin 中的更新。
 ln -sfnT "$PWD/dist/$target-$arch/$name" "$exe"
else
 tmp=$(mktemp "$base/.codex-feishu-bridge.XXXXXX")
 trap 'rm -f "$tmp"' EXIT
 if [ -f "dist/$target-$arch/$name" ]; then
  cp "dist/$target-$arch/$name" "$tmp"
 else
  CGO_ENABLED=0 go build -trimpath -tags nethttpomithttp2 -ldflags="-s -w" -o "$tmp" .
 fi
 chmod 700 "$tmp"
 mv "$tmp" "$exe"
 if [ ! -f "$HOME/.config/$name/config.json" ]; then "$exe" setup; fi
fi
"$exe" hooks install
if [ "$os" = Linux ]; then
 mkdir -p "$(dirname "$unit")"
 cat > "$unit" <<'UNIT'
[Unit]
Description=Codex Feishu Bridge
After=network-online.target
[Service]
ExecStart=%h/.local/bin/codex-feishu-bridge serve
Restart=on-failure
RestartSec=5
UMask=0077
NoNewPrivileges=true
[Install]
WantedBy=default.target
UNIT
 systemctl --user daemon-reload
 systemctl --user enable "$name.service"
 systemctl --user restart "$name.service"
else
 mkdir -p "$(dirname "$plist")"
 /usr/bin/plutil -create xml1 "$plist"
 /usr/bin/plutil -insert Label -string local.codex-feishu-bridge "$plist"
 /usr/bin/plutil -insert ProgramArguments -json '[]' "$plist"
 /usr/bin/plutil -insert ProgramArguments.0 -string "$exe" "$plist"
 /usr/bin/plutil -insert ProgramArguments.1 -string serve "$plist"
 /usr/bin/plutil -insert RunAtLoad -bool YES "$plist"
 /usr/bin/plutil -insert KeepAlive -bool YES "$plist"
 launchctl bootout "$domain/local.codex-feishu-bridge" 2>/dev/null || true
 launchctl bootstrap "$domain" "$plist"
fi
echo "请在 Codex /hooks 核对并信任新命令。"
