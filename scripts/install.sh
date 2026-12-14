#!/bin/sh
# The [[build]] of herdr-plugin.toml, which herdr runs on `herdr plugin install`: it leaves in bin/comeback the binary
# that [[startup]] and [[actions]] launch, downloaded from the GitHub release of the version in herdr-plugin.toml and
# checked against its checksums.txt (SHA-256). If that fails, it builds it with Go, if there is Go.
set -u

base=https://github.com/b3ni/herdr-comeback/releases/download

cd "$(dirname "$0")/.." || exit 1
version=$(sed -n 's/^version *= *"\([^"]*\)".*/\1/p' herdr-plugin.toml)

tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

reason=""

# platform prints the os-arch of the release archive for this machine; it fails if there is none.
platform() {
	case $(uname -s) in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) return 1 ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) return 1 ;;
	esac
	echo "$os-$arch"
}

# download URL FILE
download() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		reason="there is neither curl nor wget to download it"
		return 1
	fi
}

# from_release leaves in $tmp/comeback the binary of the release, or sets $reason and fails.
from_release() {
	if [ -z "$version" ]; then
		reason="herdr-plugin.toml has no version"
		return 1
	fi
	if ! p=$(platform); then
		reason="there is no comeback binary for $(uname -s) $(uname -m)"
		return 1
	fi
	file=comeback-$p.tar.gz
	url=$base/v$version
	if ! download "$url/$file" "$tmp/$file" || ! download "$url/checksums.txt" "$tmp/checksums.txt"; then
		[ -n "$reason" ] || reason="could not download $file and checksums.txt from $url"
		return 1
	fi
	want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
	if command -v sha256sum >/dev/null 2>&1; then
		got=$(sha256sum "$tmp/$file")
	elif command -v shasum >/dev/null 2>&1; then
		got=$(shasum -a 256 "$tmp/$file")
	else
		reason="there is neither sha256sum nor shasum to check it"
		return 1
	fi
	if [ -z "$want" ] || [ "$want" != "${got%% *}" ]; then
		reason="the SHA-256 of $file is not the one in checksums.txt"
		return 1
	fi
	if ! tar -xzf "$tmp/$file" -C "$tmp" comeback; then
		reason="could not unpack $file"
		return 1
	fi
}

if from_release; then
	mkdir -p bin && chmod +x "$tmp/comeback" && mv -f "$tmp/comeback" bin/comeback || exit 1
	echo "install.sh: bin/comeback from the v$version release"
	exit 0
fi
echo "install.sh: $reason" >&2
if ! command -v go >/dev/null 2>&1; then
	echo "install.sh: Go is not installed to build it instead: install Go (https://go.dev/dl) and try again" >&2
	exit 1
fi
echo "install.sh: building bin/comeback with go build instead" >&2
if ! go build -o "$tmp/comeback" .; then
	echo "install.sh: go build failed" >&2
	exit 1
fi
mkdir -p bin && mv -f "$tmp/comeback" bin/comeback || exit 1
echo "install.sh: bin/comeback built with Go"
