#!/bin/sh
set -eu
base=$PWD
work=$(mktemp -d)
export HOME="$work"
export BUN_INSTALL_CACHE_DIR="$work/bun-cache"
export npm_config_cache="$work/cache"
export CX_URL="file://$base/bin/cx"
export CX_SHA256=$(shasum -a 256 bin/cx | cut -d ' ' -f1)
sh install.sh
cmp bin/cx "$HOME/.local/bin/cx"
pkg="$base/dist/cx-codex-macos.tgz"
bin/cx --licenses | cmp - THIRD_PARTY_LICENSE
for tool in npm yarn pnpm bun; do
 mkdir "$work/$tool"
 cd "$work/$tool"
 echo '{"private":true,"name":"cx-test","version":"0.1.0"}' > package.json
 case "$tool" in
 npm) npm install --offline --no-audit --no-fund "$pkg";;
 yarn) yarn add --offline --ignore-scripts "file:$pkg";;
 pnpm) pnpm add --offline "$pkg";;
 bun) bun add "$pkg";;
 esac
 node_modules/.bin/cx --help | head -1
 node_modules/.bin/cx status
done
