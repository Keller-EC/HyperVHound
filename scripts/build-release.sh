#!/bin/sh
# Builds the files of a release into dist/. Usage: scripts/build-release.sh v0.1.0
set -eu
version=${1:?version is missing}
cd "$(dirname "$0")/.."

rm -rf dist
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
sh scripts/third-party-licenses.sh >"$work/THIRD_PARTY_LICENSES.txt"

for target in windows/amd64 windows/arm64 linux/amd64 linux/arm64; do
	os=${target%/*}
	arch=${target#*/}
	name=hypervhound_${version}_${os}_${arch}
	exe=
	[ "$os" = windows ] && exe=.exe
	mkdir "$work/$name"
	CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath \
		-ldflags "-s -w -X main.version=$version" -o "$work/$name/hypervhound$exe" ./cmd/hypervhound
	cp -r README.md CHANGELOG.md LICENSE reference examples "$work/THIRD_PARTY_LICENSES.txt" "$work/$name"
	if [ "$os" = windows ]; then
		(cd "$work" && zip -qr - "$name") >"dist/$name.zip"
	else
		tar -C "$work" --owner=0 --group=0 -czf "dist/$name.tar.gz" "$name"
	fi
done

# The extension is the same for every system, so it is also a file of its own.
go run ./cmd/hypervhound schema -o dist
(cd dist && sha256sum -- * >"$work/checksums.txt")
mv "$work/checksums.txt" dist/
