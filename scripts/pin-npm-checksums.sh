#!/bin/sh
# Write or check npm/checksums.json, the SHA-256 values the npm launcher pins
# (ARCHITECTURE §10, §14; change add-npm-launcher).
#
# Usage:
#   scripts/pin-npm-checksums.sh [SOURCE [OUTPUT]]
#       Write OUTPUT (default npm/checksums.json) from SOURCE: a checksums
#       file in GoReleaser's format. The default SOURCE is bin/checksums.txt,
#       so the npm pins are the plugin pins (build -> pin -> tag, ADR-039);
#       the release's own checksums.txt works too. All five raw binaries or
#       none: a source that pins nothing writes an empty "assets" object (the
#       state before the first pin), and the launcher then refuses to run.
#   scripts/pin-npm-checksums.sh --check [--strict] [SOURCE]
#       Fail (exit 1) unless npm/checksums.json is exactly what would be
#       written from SOURCE. --strict also requires all five pins, as the
#       release does. Nothing is written.
#
# The version comes from .claude-plugin/plugin.json, the same value the
# launchers and scripts/release-version.sh read. Exit 1 with one line on any
# error; OUTPUT is left untouched.

set -eu
set -f

name=specwave
targets='darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 windows_amd64'

die() {
	printf '%s\n' "pin-npm-checksums: $*" >&2
	exit 1
}

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
manifest=$root/.claude-plugin/plugin.json
json=$root/npm/checksums.json

check=0
strict=0
case ${1:-} in
--check)
	check=1
	shift
	if [ "${1:-}" = --strict ]; then
		strict=1
		shift
	fi
	[ "$#" -le 1 ] || die "usage: scripts/pin-npm-checksums.sh [SOURCE [OUTPUT]] | --check [--strict] [SOURCE]"
	;;
*)
	[ "$#" -le 2 ] || die "usage: scripts/pin-npm-checksums.sh [SOURCE [OUTPUT]] | --check [--strict] [SOURCE]"
	;;
esac
source=${1:-$root/bin/checksums.txt}
out=$json
[ "$check" = 1 ] || out=${2:-$json}

version=$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*$/\1/p' "$manifest" | head -n 1)
case $version in
'' | *[!0-9A-Za-z.+-]*) die "no usable \"version\" in $manifest" ;;
esac
[ -f "$source" ] || die "$source is not a checksums file"

# render: the JSON for SOURCE on stdout; sets nothing, prints one asset per line.
render() {
	found=0
	lines=
	for target in $targets; do
		asset=${name}_${version}_${target}
		case $target in windows_*) asset=$asset.exe ;; esac
		hex=$(awk -v f="$asset" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$source" |
			tr 'ABCDEF' 'abcdef')
		[ -n "$hex" ] || continue
		case $hex in *[!0-9a-f]*) die "malformed SHA-256 for $asset in $source: $hex" ;; esac
		[ "${#hex}" -eq 64 ] || die "malformed SHA-256 for $asset in $source: $hex"
		found=$((found + 1))
		lines="${lines}${lines:+,
}    \"$asset\": \"$hex\""
	done
	if [ "$found" -ne 0 ] && [ "$found" -ne 5 ]; then
		die "$source pins $found of the 5 $name $version binaries; expected all or none"
	fi
	if [ "$strict" = 1 ] && [ "$found" -ne 5 ]; then
		die "$source pins none of the $name $version binaries (--strict)"
	fi
	printf '{\n  "version": "%s",\n' "$version"
	if [ "$found" -eq 0 ]; then
		printf '  "assets": {}\n'
	else
		printf '  "assets": {\n%s\n  }\n' "$lines"
	fi
	printf '}\n'
}

want=$(mktemp "${TMPDIR:-/tmp}/pin-npm.XXXXXX") || die "cannot create a temp file"
trap 'rm -f "$want"' EXIT
render >"$want"

if [ "$check" = 1 ]; then
	[ -f "$json" ] || die "npm/checksums.json not found"
	if ! cmp -s "$want" "$json"; then
		printf '%s\n' "pin-npm-checksums: npm/checksums.json differs from the pins in $source:" >&2
		diff "$json" "$want" >&2 || true
		die "regenerate it with scripts/pin-npm-checksums.sh and commit it with bin/checksums.txt"
	fi
	printf '%s\n' "pin-npm-checksums: npm/checksums.json matches $source"
	exit 0
fi

tmp=$(mktemp "${out}.XXXXXX") || die "cannot create a temp file next to $out"
trap 'rm -f "$want" "$tmp"' EXIT
cp "$want" "$tmp"
chmod 644 "$tmp"
mv -f "$tmp" "$out"
printf '%s\n' "pin-npm-checksums: wrote $out for $name $version"
