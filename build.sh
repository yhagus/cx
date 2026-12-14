#!/bin/sh
set -eu
export CGO_ENABLED=0 GOOS=darwin GOARCH=arm64
go build -trimpath -ldflags="-s -w" -o bin/cx .
mkdir -p dist
npm pack --pack-destination dist
shasum -a 256 bin/cx dist/*.tgz > dist/SHA256SUMS
