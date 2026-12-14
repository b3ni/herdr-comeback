#!/bin/sh
# What .github/workflows/release.yml runs for a vX.Y.Z tag: it leaves in OUT the archives scripts/install.sh downloads,
# comeback-<os>-<arch>.tar.gz with comeback inside (built without cgo), their checksums.txt (SHA-256) and notes.md, the
# "## X.Y.Z" section of CHANGELOG.md. It fails, before building anything, if CHANGELOG.md has no such section.
#
# Usage: sh scripts/release.sh X.Y.Z OUT
set -eu

if [ $# -ne 2 ]; then
	echo "usage: scripts/release.sh X.Y.Z OUT" >&2
	exit 2
fi
version=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
cd "$(dirname "$0")/.."

if ! awk -v h="## $version" '
	$0 == h { found = 1; on = 1; next }
	on && /^## / { on = 0 }
	on { print }
	END { exit !found }
' CHANGELOG.md >"$out/notes.md"; then
	echo "release.sh: CHANGELOG.md has no ## $version section" >&2
	exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	CGO_ENABLED=0 GOOS=${platform%-*} GOARCH=${platform#*-} go build -trimpath -ldflags "-s -w" -o "$work/comeback" .
	tar -czf "$out/comeback-$platform.tar.gz" -C "$work" comeback
done
cd "$out"
sha256sum comeback-*.tar.gz >checksums.txt
