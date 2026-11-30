#!/bin/sh
# Regenerate bin/checksums.txt, the SHA-256 values the plugin launchers pin
# (ARCHITECTURE §10, change add-claude-code-plugin).
#
# Usage: scripts/pin-checksums.sh SOURCE [OUTPUT]
#
#   SOURCE  the release-candidate snapshot's checksums.txt (GoReleaser
#           format), or a directory holding the release binaries themselves
#   OUTPUT  file to write; defaults to bin/checksums.txt next to this script's
#           plugin root
#
# The version comes from .claude-plugin/plugin.json. All five FR-03 binaries
# must be present: specwave_<version>_<os>_<arch>, with .exe on windows.
# Unlike the launchers this is a release tool: it fails loudly (exit 1) and
# leaves OUTPUT untouched on any error.

set -eu
set -f

name=specwave
targets='darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 windows_amd64'

die() {
	printf '%s\n' "pin-checksums: $*" >&2
	exit 1
}

[ "$#" -ge 1 ] && [ "$#" -le 2 ] || die "usage: scripts/pin-checksums.sh SOURCE [OUTPUT]"
source=$1

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
manifest=$root/.claude-plugin/plugin.json
out=${2:-$root/bin/checksums.txt}

version=$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*$/\1/p' "$manifest" | head -n 1)
case $version in
'' | *[!0-9A-Za-z.+-]*) die "no usable \"version\" in $manifest" ;;
esac

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum "$1")
	elif command -v shasum >/dev/null 2>&1; then
		sum=$(shasum -a 256 "$1")
	else
		sum=$(openssl dgst -sha256 -r "$1")
	fi
	printf '%s\n' "${sum%% *}" | tr 'ABCDEF' 'abcdef'
}

tmp=$(mktemp "${out}.XXXXXX") || die "cannot create a temp file next to $out"
trap 'rm -f "$tmp"' EXIT

cat >"$tmp" <<EOF
# Pinned SHA-256 checksums of the $name release binaries, version $version.
#
# bin/$name and bin/$name.ps1 refuse to run a downloaded or cached binary
# whose SHA-256 differs from its line here. Written by scripts/pin-checksums.sh
# before the tag, from the checksums.txt of CI's release-candidate snapshot;
# the release job only verifies the pins (ADR-039). Never edit it by hand.
#
# Format: one "<64 lowercase hex>  <asset>" line per release binary, the same
# line format as GoReleaser's checksums.txt. Lines starting with # are ignored.
EOF

for target in $targets; do
	asset=${name}_${version}_${target}
	case $target in windows_*) asset=$asset.exe ;; esac
	if [ -d "$source" ]; then
		[ -f "$source/$asset" ] || die "missing $asset in $source"
		hex=$(sha256 "$source/$asset")
	elif [ -f "$source" ]; then
		hex=$(awk -v f="$asset" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$source" |
			tr 'ABCDEF' 'abcdef')
		[ -n "$hex" ] || die "no line for $asset in $source"
	else
		die "$source is neither a checksums file nor a directory"
	fi
	case $hex in *[!0-9a-f]*) die "malformed SHA-256 for $asset: $hex" ;; esac
	[ "${#hex}" -eq 64 ] || die "malformed SHA-256 for $asset: $hex"
	printf '%s  %s\n' "$hex" "$asset" >>"$tmp"
done

chmod 644 "$tmp"
mv -f "$tmp" "$out"
trap - EXIT
printf '%s\n' "pin-checksums: wrote $out for $name $version"
