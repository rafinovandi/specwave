#!/bin/sh
# Release checks (ARCHITECTURE §14, docs/RELEASING.md, change add-release-pipeline).
#
# Usage:
#   scripts/release-check.sh binary PATH OS ARCH
#       GoReleaser post-build hook for one binary: smaller than 25 MB
#       (NFR-04), built with CGO_ENABLED=0, -trimpath and no VCS stamp
#       (ADR-039), as recorded by `go version -m`. With
#       SPECWAVE_REQUIRE_PINNED=1 its SHA-256 must equal the line for
#       specwave_<version>_<os>_<arch>[.exe] in bin/checksums.txt (NFR-12).
#   scripts/release-check.sh collect GORELEASER_DIST OUT
#       Copies what a release uploads into the empty directory OUT, under the
#       asset names: the five raw binaries (GoReleaser keeps them in its
#       per-target build directories), the archives, checksums.txt, the SBOMs
#       and the signature bundle when present.
#   scripts/release-check.sh dist DIR [--pinned]
#       On a collected DIR: DIR/checksums.txt lists the five raw binaries
#       and the five archives (FR-03), every listed file matches its line,
#       and the binary for this machine, when there is one, prints
#       "specwave <version>". --pinned also requires the pins check below.
#   scripts/release-check.sh pins DIR [--strict]
#       Compares the raw-binary lines of DIR/checksums.txt with
#       bin/checksums.txt. Without --strict a missing or different pin is
#       reported and the exit status is 0 (pins describe the released build,
#       not every commit); with --strict it exits 1.
#   scripts/release-check.sh pins-changed BASE
#       Prints "changed" when a pin line (64 hex digits and an asset name) of
#       bin/checksums.txt differs between commit BASE and HEAD, or the file is
#       not a regular 100644 blob at either, else "unchanged"; header comments
#       do not count. An unknown BASE exits 1.
#   scripts/release-check.sh pins-ci DIR
#       The CI pin step: pins DIR --strict when STRICT_PINS=true or when
#       EVENT_NAME=pull_request and pins-changed BASE_SHA does not print
#       "unchanged"; otherwise report only. An unknown or empty BASE_SHA on a
#       pull request fails.
#
# The version is SPECWAVE_VERSION, or scripts/release-version.sh when unset.
# Exit 0 on success, 1 on any failed check, with one line per problem.

set -eu
set -f

name=specwave
targets='darwin_arm64 darwin_amd64 linux_amd64 linux_arm64 windows_amd64'
max_bytes=26214400 # 25 MiB (NFR-04)

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
pins_file=$root/bin/checksums.txt

# say LEVEL MESSAGE: a GitHub annotation in Actions, plain text elsewhere.
say() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::%s::%s\n' "$1" "release-check: $2"
	else
		printf '%s\n' "release-check: $1: $2"
	fi
}

die() {
	say error "$*" >&2
	exit 1
}

usage() {
	die "usage: scripts/release-check.sh binary PATH OS ARCH | dist DIR [--pinned] | pins DIR [--strict] | pins-changed BASE | pins-ci DIR"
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

# lookup FILE ASSET: the lowercase hex on ASSET's line of a checksums file.
lookup() {
	[ -f "$1" ] || return 0
	awk -v f="$2" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$1" |
		tr 'ABCDEF' 'abcdef'
}

# asset_for OS_ARCH: the raw binary asset name.
asset_for() {
	case $1 in
	windows_*) printf '%s\n' "${name}_${version}_$1.exe" ;;
	*) printf '%s\n' "${name}_${version}_$1" ;;
	esac
}

archive_for() {
	case $1 in
	windows_*) printf '%s\n' "${name}_${version}_$1.zip" ;;
	*) printf '%s\n' "${name}_${version}_$1.tar.gz" ;;
	esac
}

load_version() {
	version=${SPECWAVE_VERSION:-}
	[ -n "$version" ] || version=$("$root/scripts/release-version.sh") || exit 1
}

check_binary() {
	[ "$#" -eq 3 ] || usage
	bin=$1
	target=$2_$3
	load_version
	[ -f "$bin" ] || die "$bin not found"
	asset=$(asset_for "$target")

	size=$(wc -c <"$bin" | tr -d ' ')
	[ "$size" -lt "$max_bytes" ] ||
		die "$asset is $size bytes, limit $max_bytes (25 MiB, NFR-04)"

	# Build settings recorded by the Go toolchain (go version -m).
	info=$(go version -m "$bin") || die "go version -m $bin failed"
	printf '%s\n' "$info" | grep -q '[[:space:]]build[[:space:]]CGO_ENABLED=0$' ||
		die "$asset was not built with CGO_ENABLED=0 (NFR-04)"
	printf '%s\n' "$info" | grep -q '[[:space:]]build[[:space:]]-trimpath=true$' ||
		die "$asset was not built with -trimpath (NFR-12)"
	if printf '%s\n' "$info" | grep -q '[[:space:]]build[[:space:]]vcs'; then
		die "$asset carries a VCS stamp; build with -buildvcs=false (ADR-039)"
	fi
	# -trimpath keeps -ldflags out of the build info, so the ldflags are
	# checked in .goreleaser.yaml by scripts/releasecheck, and the version a
	# binary prints by `dist` below and by scripts/install-test.sh.

	got=$(sha256 "$bin")
	if [ "${SPECWAVE_REQUIRE_PINNED:-}" = 1 ]; then
		pinned=$(lookup "$pins_file" "$asset")
		[ -n "$pinned" ] || die "no pinned checksum for $asset in bin/checksums.txt (built sha256 $got); pin before tagging (docs/RELEASING.md)"
		[ "$got" = "$pinned" ] ||
			die "rebuilt $asset is $got but bin/checksums.txt pins $pinned; the tag does not reproduce the pinned build (NFR-12, ADR-039)"
		say notice "$asset $size bytes, sha256 $got equals the pin"
	else
		say notice "$asset $size bytes, sha256 $got"
	fi
}

# pins_changed BASE: do the pins of bin/checksums.txt differ between BASE and
# HEAD? Prints changed or unchanged. A pin line is read the way lookup() and
# the launchers read it (leading blanks allowed). A file that is not a regular
# 100644 blob at BASE or HEAD (a symlink swap, an executable bit) counts as
# changed. An unknown BASE is an error, never "unchanged".
pins_changed() {
	base=$1
	git -C "$root" rev-parse --verify --quiet "$base^{commit}" >/dev/null || die "unknown base commit $base"
	for rev in "$base" HEAD; do
		mode=$(git -C "$root" ls-tree "$rev" -- bin/checksums.txt | awk '{ print $1; exit }')
		if [ -n "$mode" ] && [ "$mode" != 100644 ]; then
			echo changed
			return 0
		fi
	done
	if git -C "$root" diff -U0 "$base" HEAD -- bin/checksums.txt |
		grep -Eq '^[+-][[:space:]]*[0-9a-fA-F]{64}[[:space:]]'; then
		echo changed
	else
		echo unchanged
	fi
}

# pins_ci DIR: the pin comparison of the CI snapshot job. Strict on a release
# tag (STRICT_PINS=true) and on a pull request unless its pin lines are
# provably unchanged (PR base BASE_SHA, EVENT_NAME=pull_request); any other
# event only reports. Failing to tell (an unknown or empty BASE_SHA) fails the
# step instead of silently reporting.
pins_ci() {
	strict=0
	if [ "${STRICT_PINS:-}" = true ]; then
		strict=1
	elif [ "${EVENT_NAME:-}" = pull_request ]; then
		changed=$(pins_changed "${BASE_SHA:-}") || exit 1
		if [ "$changed" != unchanged ]; then
			say notice "this pull request changes bin/checksums.txt: every pin must equal this build"
			strict=1
		fi
	fi
	check_pins "$1" "$strict"
}

# pins DIR STRICT: compare DIR/checksums.txt with bin/checksums.txt.
check_pins() {
	dir=$1
	strict=$2
	sums=$dir/checksums.txt
	[ -f "$sums" ] || die "$sums not found"
	if [ ! -f "$pins_file" ]; then
		[ "$strict" = 1 ] && die "bin/checksums.txt not found"
		say notice "bin/checksums.txt not found; nothing pinned"
		return 0
	fi
	pinned_any=0
	bad=0
	for t in $targets; do
		asset=$(asset_for "$t")
		built=$(lookup "$sums" "$asset")
		[ -n "$built" ] || die "no line for $asset in $sums"
		pinned=$(lookup "$pins_file" "$asset")
		if [ -z "$pinned" ]; then
			[ "$strict" = 1 ] && say error "no pinned checksum for $asset in bin/checksums.txt (built sha256 $built)" >&2
			bad=1
			continue
		fi
		pinned_any=1
		if [ "$pinned" != "$built" ]; then
			level=warning
			[ "$strict" = 1 ] && level=error
			say "$level" "$asset built $built, pinned $pinned" >&2
			bad=1
		fi
	done
	if [ "$bad" = 0 ]; then
		say notice "bin/checksums.txt pins all five $name $version binaries and they equal this build"
		return 0
	fi
	[ "$strict" = 1 ] && die "bin/checksums.txt does not match this build (NFR-12)"
	if [ "$pinned_any" = 0 ]; then
		say notice "$name $version is not pinned yet; commit pinned-checksums.txt as bin/checksums.txt to pin this build (docs/RELEASING.md)"
	else
		say warning "bin/checksums.txt differs from this build; it describes the released $version binaries, which is expected after later commits"
	fi
	return 0
}

check_dist() {
	dir=$1
	pinned=$2
	load_version
	sums=$dir/checksums.txt
	[ -f "$sums" ] || die "$sums not found"
	for t in $targets; do
		for f in "$(asset_for "$t")" "$(archive_for "$t")"; do
			want=$(lookup "$sums" "$f")
			[ -n "$want" ] || die "no line for $f in $sums (FR-03)"
			[ -f "$dir/$f" ] || die "$f is listed in $sums but missing from $dir"
		done
	done
	# Every listed file must match; extra files (SBOMs) are verified too.
	awk '$1 !~ /^#/ && NF == 2 { print $1, $2 }' "$sums" | while read -r want f; do
		f=${f#\*}
		case $f in */* | .*) die "unexpected path $f in $sums" ;; esac
		[ -f "$dir/$f" ] || die "$f is listed in $sums but missing from $dir"
		got=$(sha256 "$dir/$f")
		want=$(printf '%s\n' "$want" | tr 'ABCDEF' 'abcdef')
		[ "$got" = "$want" ] || die "$f is $got, checksums.txt says $want"
	done
	say notice "every file in $sums matches"

	os=$(uname -s)
	arch=$(uname -m)
	case $os in Darwin) os=darwin ;; Linux) os=linux ;; MINGW* | MSYS* | CYGWIN*) os=windows ;; *) os= ;; esac
	case $arch in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) arch= ;; esac
	if [ -n "$os" ] && [ -n "$arch" ] && [ -f "$dir/$(asset_for "${os}_$arch")" ]; then
		host=$dir/$(asset_for "${os}_$arch")
		chmod +x "$host" 2>/dev/null || true
		out=$("$host" version) || die "$host version failed"
		case $out in
		"$name $version "*) say notice "$out" ;;
		*) die "$(asset_for "${os}_$arch") prints \"$out\", want \"$name $version ...\"" ;;
		esac
	fi

	if [ "$pinned" = 1 ]; then
		check_pins "$dir" 1
	fi
}

# collect SRC OUT: flatten a GoReleaser dist directory into the uploaded set.
collect() {
	[ "$#" -eq 2 ] || usage
	src=$1
	out=$2
	load_version
	[ -d "$src" ] || die "$src not found"
	[ -f "$src/checksums.txt" ] || die "$src/checksums.txt not found; run GoReleaser first"
	if [ -e "$out" ]; then
		if [ ! -d "$out" ] || [ -n "$(ls -A "$out")" ]; then
			die "$out exists and is not an empty directory"
		fi
	fi
	mkdir -p "$out"
	for t in $targets; do
		exe=
		case $t in windows_*) exe=.exe ;; esac
		# GoReleaser's build directory: <name>_<os>_<arch>_<level>, for
		# example specwave_linux_amd64_v1 or specwave_darwin_arm64_v8.0.
		found=
		set +f
		for d in "$src/${name}_${t}"_*; do
			[ -f "$d/$name$exe" ] || continue
			[ -z "$found" ] || die "more than one build directory for $t in $src"
			found=$d/$name$exe
		done
		set -f
		[ -n "$found" ] || die "no $name$exe build for $t in $src"
		cp "$found" "$out/$(asset_for "$t")"
		cp "$src/$(archive_for "$t")" "$out/" || die "missing $(archive_for "$t") in $src"
	done
	cp "$src/checksums.txt" "$out/"
	set +f
	for f in "$src"/*.sbom.json "$src"/checksums.txt.sigstore.json; do
		[ -f "$f" ] && cp "$f" "$out/"
	done
	set -f
	say notice "collected the $name $version release assets into $out"
}

[ "$#" -ge 1 ] || usage
cmd=$1
shift
case $cmd in
binary) check_binary "$@" ;;
collect) collect "$@" ;;
dist)
	case $# in
	1) check_dist "$1" 0 ;;
	2) [ "$2" = --pinned ] || usage; check_dist "$1" 1 ;;
	*) usage ;;
	esac
	;;
pins)
	load_version
	case $# in
	1) check_pins "$1" 0 ;;
	2) [ "$2" = --strict ] || usage; check_pins "$1" 1 ;;
	*) usage ;;
	esac
	;;
pins-changed)
	[ "$#" -eq 1 ] || usage
	pins_changed "$1"
	;;
pins-ci)
	[ "$#" -eq 1 ] || usage
	load_version
	pins_ci "$1"
	;;
*) usage ;;
esac
