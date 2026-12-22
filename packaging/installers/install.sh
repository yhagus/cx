#!/bin/sh
set -eu
case "$(uname -s)-$(uname -m)" in
  # RELEASE_TARGETS
  *) echo "Unsupported platform or unbuilt installer. Use the installer from GitHub Releases." >&2; exit 1 ;;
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
