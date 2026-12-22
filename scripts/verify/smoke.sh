#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
node scripts/verify/verify.cjs
node packaging/npm/cx.cjs --licenses | cmp - THIRD_PARTY_LICENSE

pkg="$PWD/dist/cx-codex.tgz"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export BUN_INSTALL_CACHE_DIR="$work/bun-cache"
export npm_config_cache="$work/cache"

check_package_manager() (
  export HOME="$work/$1"
  mkdir "$HOME"
  cd "$HOME"
  echo '{"private":true,"name":"cx-test","version":"0.1.0"}' > package.json
  case "$1" in
    npm) npm install --offline --no-audit --no-fund "$pkg" ;;
    yarn) yarn add --offline --ignore-scripts "file:$pkg" ;;
    pnpm) pnpm add --offline "$pkg" ;;
    bun) bun add "$pkg" ;;
  esac
  node_modules/.bin/cx --help > help.txt
  head -1 help.txt
  node_modules/.bin/cx status
)

for tool in npm yarn pnpm bun; do
  check_package_manager "$tool"
done
