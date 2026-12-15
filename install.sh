#!/bin/sh
set -eu
case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "Use install.ps1 on Windows" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "Requires ARM64 or x86-64" >&2; exit 1 ;;
esac
asset=cx-$os-$arch
case "$asset" in
  # RELEASE_DIGESTS
  *) echo "Use the installer from GitHub Releases" >&2; exit 1 ;;
esac
dest=${CX_BIN_DIR:-"$HOME/.local/bin"}
mkdir -p "$dest"
tmp=$(mktemp "$dest/.cx.XXXXXX")
trap 'rm -f "$tmp"' EXIT
curl --proto '=https' --proto-redir '=https' -fsSL -o "$tmp" "RELEASE_URL/$asset"
if command -v sha256sum >/dev/null; then
  actual=$(sha256sum < "$tmp")
else
  actual=$(shasum -a 256 < "$tmp")
fi
[ "${actual%% *}" = "$expected" ] || { echo "Checksum mismatch" >&2; exit 1; }
chmod 755 "$tmp"
mv -f "$tmp" "$dest/cx"
echo "Installed $dest/cx"
