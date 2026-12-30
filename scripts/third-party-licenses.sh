#!/bin/sh
# Prints the licenses of everything that is compiled into the released files.
set -eu

print_licenses() {
	found=
	for file in "$2"/LICENSE* "$2"/LICENCE* "$2"/COPYING* "$2"/NOTICE*; do
		[ -f "$file" ] || continue
		found=1
		printf '\n%s\n%s\n\n' "$1" "$(printf '%s' "$1" | sed 's/./-/g')"
		tr -d '\r' <"$file"
	done
	if [ -z "$found" ]; then
		echo "no license file: $1" >&2
		exit 1
	fi
}

echo "HyperVHound contains the following software. The source code of every module"
echo "is available at its path, in the version given here."
print_licenses "Go standard library" "$(go env GOROOT)"
modules=$(for os in windows linux; do
	CGO_ENABLED=0 GOOS=$os go list -deps \
		-f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/hypervhound
done | sort -u)
echo "$modules" | while IFS='|' read -r name dir; do
	print_licenses "$name" "$dir"
done
