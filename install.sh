#!/bin/sh
# Installs punch for the current user, in ~/.punch:
#
#   curl -fsSL https://raw.githubusercontent.com/glsorre/atomic-punch/master/install.sh | sh
#
# It downloads the newest punch to a temporary directory, verifies it, and has it
# install punch from the Shared Catalogue like any other Package. That puts it on
# the Wanted List and says what to add to your PATH.
set -eu

# A developer setting, for trying out this script.
release_url=${PUNCH_RELEASE_URL:-https://github.com/glsorre/atomic-punch/releases/latest/download}

fail() {
	echo "install.sh: $1" >&2
	exit 1
}

# platform prints this platform's name as Recipes have it.
platform() {
	system=$(uname -s)
	machine=$(uname -m)
	# On Apple Silicon, a shell that Rosetta translates is told it is on Intel.
	if [ "$system $machine" = "Darwin x86_64" ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
		machine=arm64
	fi
	case "$system $machine" in
	"Darwin arm64") echo macos-arm64 ;;
	"Linux x86_64") require_glibc && echo linux-x86_64 ;;
	"Linux aarch64" | "Linux arm64") require_glibc && echo linux-arm64 ;;
	*) fail "$system $machine is not supported. punch runs on macOS on Apple Silicon, and on Linux with glibc on x86-64 and arm64. Nothing was installed." ;;
	esac
}

require_glibc() {
	case "$(ldd --version 2>&1 || true)" in
	*musl*) fail "Linux with musl is not supported, since most Packages need glibc. Nothing was installed." ;;
	esac
}

# download saves the release's file $1 as $2.
download() {
	if command -v curl >/dev/null; then
		curl -fsSL -o "$2" "$release_url/$1"
	elif command -v wget >/dev/null; then
		wget -q -O "$2" "$release_url/$1"
	else
		fail "curl or wget is needed. Nothing was installed."
	fi || fail "cannot download $release_url/$1. Nothing was installed."
}

# sha256 prints the checksum of the file $1.
sha256() {
	if command -v sha256sum >/dev/null; then
		sha256sum <"$1"
	elif command -v shasum >/dev/null; then
		shasum -a 256 <"$1"
	else
		fail "sha256sum or shasum is needed to verify the download. Nothing was installed."
	fi | cut -d ' ' -f 1
}

main() {
	platform=$(platform)
	file=punch-$platform
	temporary=$(mktemp -d)
	trap 'rm -rf "$temporary"' EXIT
	trap 'exit 1' HUP INT TERM

	echo "Downloading $release_url/$file" >&2
	download "$file" "$temporary/punch"
	download SHA256SUMS "$temporary/SHA256SUMS"
	expected=$(awk -v file="$file" '$2 == file { print $1 }' "$temporary/SHA256SUMS")
	[ -n "$expected" ] || fail "the release has no checksum for $file. Nothing was installed."
	actual=$(sha256 "$temporary/punch")
	[ "$actual" = "$expected" ] ||
		fail "checksum mismatch: expected SHA-256 $expected, downloaded file has ${actual:-none}. Nothing was installed."

	chmod +x "$temporary/punch"
	"$temporary/punch" install punch
}

# Being last, this runs nothing if the download of this script was cut short.
main
