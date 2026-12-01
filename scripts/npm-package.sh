#!/bin/sh
# Build the npm package from a release's assets, and never publish it
# (ARCHITECTURE §14, docs/RELEASING.md; change add-npm-launcher).
#
# Usage: scripts/npm-package.sh pack ASSETS_DIR OUT_DIR [--pinned]
#
#   ASSETS_DIR  the collected release assets (scripts/release-check.sh
#               collect): the five raw binaries and checksums.txt
#   OUT_DIR     where the tarball is written (created when missing)
#   --pinned    also require the committed npm/checksums.json to equal the
#               pins generated from ASSETS_DIR/checksums.txt (the release does)
#
# The dry run of a release: it
#   1. checks that each of the five raw binaries in ASSETS_DIR has the SHA-256
#      that checksums.txt lists;
#   2. stages a copy of npm/ and generates its checksums.json from that
#      checksums.txt, so the package pins exactly the archives' binaries;
#   3. runs `npm pack`, and checks that the tarball holds only the launcher,
#      checksums.json, README.md, LICENSE and package.json;
#   4. runs `npm publish --dry-run` on the tarball, which uploads nothing.
# Prints the tarball path on stdout. Exit 1, with one line, on any failure.
# scripts/npm-install-test.sh installs the tarball it makes.

set -eu
set -f

name=specwave
targets='darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 windows_amd64'

die() {
	printf '%s\n' "npm-package: $*" >&2
	exit 1
}

note() {
	printf '%s\n' "npm-package: $*" >&2
}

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

[ "${1:-}" = pack ] || die "usage: scripts/npm-package.sh pack ASSETS_DIR OUT_DIR [--pinned]"
shift
[ "$#" -ge 2 ] && [ "$#" -le 3 ] || die "usage: scripts/npm-package.sh pack ASSETS_DIR OUT_DIR [--pinned]"
pinned=0
if [ "$#" -eq 3 ]; then
	[ "$3" = --pinned ] || die "usage: scripts/npm-package.sh pack ASSETS_DIR OUT_DIR [--pinned]"
	pinned=1
fi

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
assets=$(CDPATH='' cd -- "$1" 2>/dev/null && pwd -P) || die "cannot open $1"
mkdir -p "$2"
out=$(CDPATH='' cd -- "$2" && pwd -P)
command -v npm >/dev/null 2>&1 || die "npm not found"

version=${SPECWAVE_VERSION:-}
[ -n "$version" ] || version=$("$root/scripts/release-version.sh") || exit 1
[ -f "$assets/checksums.txt" ] || die "$assets/checksums.txt not found"

# 1. every raw binary is what checksums.txt says.
for t in $targets; do
	asset=${name}_${version}_${t}
	case $t in windows_*) asset=$asset.exe ;; esac
	want=$(awk -v f="$asset" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$assets/checksums.txt" |
		tr 'ABCDEF' 'abcdef')
	[ -n "$want" ] || die "no line for $asset in $assets/checksums.txt"
	[ -f "$assets/$asset" ] || die "$asset is listed in checksums.txt but missing from $assets"
	got=$(sha256 "$assets/$asset")
	[ "$got" = "$want" ] || die "$asset is $got, checksums.txt says $want"
done
note "the five $name $version binaries match $assets/checksums.txt"

# 2. stage the package with pins generated from this release.
stage=$(mktemp -d "${TMPDIR:-/tmp}/npm-package.XXXXXX") || die "cannot create a temp directory"
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/package/bin" "$stage/package/lib"
cp "$root/npm/package.json" "$root/npm/README.md" "$root/npm/LICENSE" "$stage/package/"
cp "$root/npm/bin/$name.js" "$stage/package/bin/"
for f in constants download launcher platform; do
	cp "$root/npm/lib/$f.js" "$stage/package/lib/"
done
"$root/scripts/pin-npm-checksums.sh" "$assets/checksums.txt" "$stage/package/checksums.json" >/dev/null ||
	die "cannot pin the npm package to $assets/checksums.txt"
if [ "$pinned" = 1 ]; then
	"$root/scripts/pin-npm-checksums.sh" --check --strict "$assets/checksums.txt" >/dev/null ||
		die "the committed npm/checksums.json does not equal this release's pins"
elif ! cmp -s "$stage/package/checksums.json" "$root/npm/checksums.json"; then
	note "notice: the committed npm/checksums.json differs from this build's pins (not pinned yet; scripts/pin-npm-checksums.sh writes it)"
fi

# 3. pack, and check what is in the tarball.
(cd "$stage/package" && npm pack --ignore-scripts --pack-destination "$out" >"$stage/pack.log" 2>&1) ||
	{ cat "$stage/pack.log" >&2; die "npm pack failed"; }
tarball=$out/santekno-$name-$version.tgz
[ -f "$tarball" ] || die "npm pack wrote no tarball into $out"
listing=$(tar -tzf "$tarball" | sed 's|^package/||' | LC_ALL=C sort | tr '\n' ' ')
expected='LICENSE README.md bin/specwave.js checksums.json lib/constants.js lib/download.js lib/launcher.js lib/platform.js package.json '
[ "$listing" = "$expected" ] || die "the tarball holds [$listing], expected [$expected]"
note "$(basename "$tarball") holds only the launcher, checksums.json, README.md, LICENSE and package.json"

# 4. a publish that publishes nothing.
if ! (cd "$stage" && npm publish "$tarball" --dry-run --ignore-scripts >"$stage/publish.log" 2>&1); then
	cat "$stage/publish.log" >&2
	die "npm publish --dry-run failed"
fi
note "npm publish --dry-run succeeded; nothing was published"

printf '%s\n' "$tarball"
