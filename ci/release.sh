#!/bin/sh
# Builds the Linux x64 release archive and its checksum.
# usage: ci/release.sh <version without v> <target directory>
set -eu
version=$1 out=$2
cd "$(dirname "$0")/.."
go vet ./... && go test ./...
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.appVersion=$version" -o "$tmp/reimdall" .
cp -r packages config_template.json README.md CLIENTS.md COMPONENTS.md LICENSE THIRD_PARTY_LICENSES "$tmp/"
chmod -R u=rwX,go=rX "$tmp"
mkdir -p "$out"
tar czf "$out/reimdall_x64_linux.tar.gz" --owner=0 --group=0 --numeric-owner --sort=name -C "$tmp" \
	CLIENTS.md COMPONENTS.md LICENSE README.md THIRD_PARTY_LICENSES config_template.json packages reimdall
cd "$out" && sha256sum reimdall_x64_linux.tar.gz > SHA256SUMS
