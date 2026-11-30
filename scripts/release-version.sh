#!/bin/sh
# Print the release version and check that every channel carries it
# (ARCHITECTURE §14, docs/RELEASING.md, change add-release-pipeline).
#
# Usage: scripts/release-version.sh [--tag TAG]
#
# The version is the "version" in .claude-plugin/plugin.json, the same value
# the plugin launchers read. When npm/package.json exists (add-npm-launcher)
# its "version" must be the same. With --tag, TAG must be "v<version>".
# Prints the version (no leading v) on stdout; on any mismatch prints one line
# naming both values on stderr and exits 1.

set -eu
set -f

die() {
	printf '%s\n' "release-version: $*" >&2
	exit 1
}

tag=
case $# in
0) ;;
2)
	[ "$1" = --tag ] || die "usage: scripts/release-version.sh [--tag TAG]"
	tag=$2
	;;
*) die "usage: scripts/release-version.sh [--tag TAG]" ;;
esac

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
manifest=.claude-plugin/plugin.json
npm=npm/package.json

# json_version FILE: the first top-level "version" string, one key per line
# as in the shipped manifests.
json_version() {
	sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*$/\1/p' "$root/$1" | head -n 1
}

[ -r "$root/$manifest" ] || die "cannot read $manifest"
version=$(json_version "$manifest")
[ -n "$version" ] || die "no \"version\" in $manifest"

# SemVer 2.0 core with an optional prerelease; no build metadata, because the
# version is part of every asset name and of the tag.
if ! printf '%s\n' "$version" |
	grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'; then
	die "version \"$version\" in $manifest is not SemVer (MAJOR.MINOR.PATCH[-PRERELEASE])"
fi

if [ -f "$root/$npm" ]; then
	npm_version=$(json_version "$npm")
	[ "$npm_version" = "$version" ] ||
		die "$npm version \"$npm_version\" differs from $manifest version \"$version\""
fi

if [ -n "$tag" ] && [ "$tag" != "v$version" ]; then
	die "tag $tag does not match $manifest version $version (expected tag v$version)"
fi

printf '%s\n' "$version"
