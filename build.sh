#!/bin/sh
set -eu
export CGO_ENABLED=0 GOOS=darwin GOARCH=arm64
go build -trimpath -ldflags="-s -w" -o bin/cx .
mkdir -p dist
cp bin/cx dist/cx-darwin-arm64
version=$(node -p "require('./package.json').version")
digest=$(shasum -a 256 bin/cx | cut -d ' ' -f1)
{
    echo '#!/bin/sh'
    echo "CX_URL=https://github.com/yhagus/cx/releases/download/v$version/cx-darwin-arm64"
    echo "CX_SHA256=$digest"
    tail -n +2 install.sh
} > dist/install.sh
archive=$(npm pack --pack-destination dist)
mv "dist/$archive" dist/cx-codex-macos.tgz
cd dist
shasum -a 256 cx-darwin-arm64 cx-codex-macos.tgz install.sh > SHA256SUMS
