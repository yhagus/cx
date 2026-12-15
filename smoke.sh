#!/bin/sh
set -eu
base=$PWD
work=$(mktemp -d)
export HOME="$work"
export BUN_INSTALL_CACHE_DIR="$work/bun-cache"
export npm_config_cache="$work/cache"
node verify.cjs
pkg="$base/dist/cx-codex.tgz"
node cx.cjs --licenses | cmp - THIRD_PARTY_LICENSE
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
 node_modules/.bin/cx --help > help.txt
 head -1 help.txt
 node_modules/.bin/cx status
done
