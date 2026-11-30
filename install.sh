#!/bin/sh
# Installs the latest `wiim` release for macOS or Linux.
#   curl -fsSL https://raw.githubusercontent.com/skrulling/wiim-tui-controller/main/install.sh | sh
# Set WIIM_INSTALL_DIR to choose where it goes.
set -eu

REPO="skrulling/wiim-tui-controller"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
  darwin|linux) ;;
  *) echo "Unsupported system: $os. Download a release from https://github.com/$REPO/releases" >&2; exit 1 ;;
esac

arch=$(uname -m)
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "Unsupported CPU: $arch" >&2; exit 1 ;;
esac

if [ -n "${WIIM_INSTALL_DIR:-}" ]; then
  dir="$WIIM_INSTALL_DIR"
elif [ -w /usr/local/bin ]; then
  dir=/usr/local/bin
else
  dir="$HOME/.local/bin"
fi
mkdir -p "$dir"

url="https://github.com/$REPO/releases/latest/download/wiim_${os}_${arch}.tar.gz"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $url"
curl -fsSL "$url" -o "$tmp/wiim.tar.gz"
tar -xzf "$tmp/wiim.tar.gz" -C "$tmp" wiim
install -m 0755 "$tmp/wiim" "$dir/wiim"

echo "Installed $("$dir/wiim" --version) to $dir/wiim"
case ":$PATH:" in
  *":$dir:"*) echo "Run: wiim" ;;
  *) echo "Add $dir to your PATH, then run: wiim" ;;
esac
