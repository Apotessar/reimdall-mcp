#!/bin/sh
# Writes THIRD_PARTY_LICENSES: Go, every module linked into the binary (Linux and Windows) and REI3.
# usage: ci/licenses.sh /path/r3-v3.13.5 > THIRD_PARTY_LICENSES
set -eu
rei3=$1
cd "$(dirname "$0")/.."
head_() { printf '\n%s\n%s\n%s\n\n' "$line" "$1" "$line"; }
line=================================================================================
echo "REImdall is licensed under MIT (see LICENSE). It contains or is linked with the components below."
head_ "Go standard library and runtime $(go env GOVERSION)"
cat "$(go env GOROOT)/LICENSE"
for os in linux windows; do
	GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
done | sort -u | while read -r path version dir; do
	[ -n "$path" ] || continue
	head_ "$path $version"
	cat "$dir"/LICENSE*
	for f in "$dir"/NOTICE* "$dir"/PATENTS*; do [ ! -f "$f" ] || { echo; cat "$f"; }; done
done
head_ "REI3 (https://github.com/r3-team/r3): UI texts in packages/ui"
grep -o 'Copyright (c) [0-9-]* Gabriel Victor Herbert' "$rei3/LICENSE.md" | head -n1
echo
cat "$rei3/LICENSE.MIT"
echo
