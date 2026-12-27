#!/bin/sh
# Caston · 将两个已编译的 x64 主程序和配套安装逻辑封装为桌面安装包。
set -eu
umask 022
cd "$(dirname "$0")/.."
name=codex-feishu-bridge
stage=$(mktemp -d)
trap 'rm -r "$stage"' EXIT
base="$stage/usr/lib/$name"
mkdir -p dist/release "$stage/usr/bin" "$stage/DEBIAN" "$base/dist/linux-amd64"
install -m 644 packaging/ubuntu/control "$stage/DEBIAN/"
install -m 755 packaging/ubuntu/postinst packaging/ubuntu/prerm "$stage/DEBIAN/"
install -m 755 packaging/ubuntu/configure scripts/install.sh scripts/uninstall.sh "$base/"
install -m 755 "dist/linux-amd64/$name" "$base/dist/linux-amd64/"
ln -s "../lib/$name/dist/linux-amd64/$name" "$stage/usr/bin/$name"
install -Dm 644 packaging/ubuntu/desktop "$stage/usr/share/applications/$name.desktop"
install -Dm 644 assets/icon.svg "$stage/usr/share/icons/hicolor/scalable/apps/$name.svg"
chmod 755 "$stage"
dpkg-deb --root-owner-group -Zxz --build "$stage" "dist/release/$name-ubuntu-x64.deb"
python3 -c 'from PIL import Image; Image.open("assets/icon.png").save("dist/bridge.ico", sizes=[(x,x) for x in (16,24,32,48,64,128,256)])'
makensis -NOCD -V2 -INPUTCHARSET UTF8 packaging/windows/installer.nsi
