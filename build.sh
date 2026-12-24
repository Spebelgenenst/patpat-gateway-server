#!/bin/sh
# Builds the gateway for all usual systems, the results are in dist/
set -eu
cd "$(dirname "$0")"
for target in linux/amd64 linux/arm64 linux/arm windows/amd64 darwin/arm64 darwin/amd64; do
	os=${target%/*}
	arch=${target#*/}
	directory=dist/patpat-gateway-server-$os-$arch
	extension=
	if [ "$os" = windows ]; then extension=.exe; fi
	echo "$directory"
	mkdir -p "$directory"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOARM=6 go build -trimpath -ldflags="-s -w" -o "$directory/patpat-gateway-server$extension" .
	cp LICENSE COPYING.LESSER THIRD_PARTY_LICENSES README.md "$directory"
done
