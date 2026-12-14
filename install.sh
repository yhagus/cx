#!/bin/sh
set -eu
: "${CX_URL:?Set CX_URL to the release binary URL}"
: "${CX_SHA256:?Set CX_SHA256 to the trusted release digest}"
[ "$(uname -sm)" = "Darwin arm64" ] || { echo "Requires Apple Silicon macOS" >&2; exit 1; }
dest=${CX_BIN_DIR:-"$HOME/.local/bin"}
mkdir -p "$dest"
tmp=$(mktemp "$dest/.cx.XXXXXX")
trap 'rm -f "$tmp"' EXIT
curl --proto '=https,file' --proto-redir '=https' -fsSL -o "$tmp" "$CX_URL"
actual=$(shasum -a 256 "$tmp" | cut -d ' ' -f1)
[ "$actual" = "$CX_SHA256" ] || { echo "Checksum mismatch" >&2; exit 1; }
chmod 755 "$tmp"
mv -f "$tmp" "$dest/cx"
echo "Installed $dest/cx"
