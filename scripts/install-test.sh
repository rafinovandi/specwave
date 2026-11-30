#!/bin/sh
# Install test from built release assets on this machine (TRD §11, NFR-08,
# change add-release-pipeline). Run by the CI install matrix on macOS, Linux
# (glibc and musl) and Windows (Git Bash), and locally after
# `make release-snapshot`.
#
# Usage: scripts/install-test.sh ASSETS_DIR
#
#   ASSETS_DIR  the collected release assets (scripts/release-check.sh collect):
#               raw binaries, archives, checksums.txt
#
# Steps, each failing the run with one line:
#   1. the raw binary and the archive for this OS/arch match checksums.txt;
#   2. the binary in the archive is byte-identical to the raw binary;
#   3. on macOS and Linux, scripts/install.sh installs it from a file://
#      release and refuses a corrupted copy of the archive;
#   4. `specwave version` prints "specwave <version>";
#   5. `serve --port 0 --detach --quiet` in a scratch project answers
#      GET /healthz with 200, and `stop` stops it;
#   6. the demo replay check (below).
#
# SPECWAVE_REQUIRE_DEMO=1 (non-prerelease tags) makes a missing demo session
# fail the run, as the TRD §11 release gate requires; otherwise it is reported.
# The version is SPECWAVE_VERSION, or scripts/release-version.sh when unset.

set -eu
set -f

name=specwave

die() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::error::install-test: %s\n' "$*" >&2
	else
		printf 'install-test: FAIL: %s\n' "$*" >&2
	fi
	exit 1
}

ok() {
	printf 'install-test: ok: %s\n' "$*"
}

note() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::notice::install-test: %s\n' "$*"
	else
		printf 'install-test: note: %s\n' "$*"
	fi
}

[ "$#" -eq 1 ] || die "usage: scripts/install-test.sh ASSETS_DIR"
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
assets=$(CDPATH='' cd -- "$1" && pwd -P) || die "cannot open $1"
version=${SPECWAVE_VERSION:-}
[ -n "$version" ] || version=$("$root/scripts/release-version.sh") || exit 1

os=$(uname -s)
exe=
case $os in
Darwin) os=darwin ;;
Linux) os=linux ;;
MINGW* | MSYS* | CYGWIN*)
	os=windows
	exe=.exe
	;;
*) die "unsupported operating system $os" ;;
esac
arch=$(uname -m)
case $arch in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "unsupported CPU architecture $arch" ;;
esac
libc=
if [ "$os" = linux ]; then
	# Globbing is off (set -f above); turn it on for the loader lookup only.
	set +f
	for loader in /lib/ld-musl-*; do
		[ -e "$loader" ] && libc=" (musl)"
	done
	set -f
fi
target=${os}_$arch
raw=${name}_${version}_$target$exe
if [ "$os" = windows ]; then archive=${name}_${version}_$target.zip; else archive=${name}_${version}_$target.tar.gz; fi
printf 'install-test: %s %s on %s/%s%s\n' "$name" "$version" "$os" "$arch" "$libc"

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum "$1")
	elif command -v shasum >/dev/null 2>&1; then
		sum=$(shasum -a 256 "$1")
	else
		sum=$(openssl dgst -sha256 -r "$1")
	fi
	sum=${sum%% *}
	printf '%s\n' "${sum#\\}" | tr 'ABCDEF' 'abcdef'
}

listed() {
	awk -v f="$1" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$assets/checksums.txt" |
		tr 'ABCDEF' 'abcdef'
}

work=$(mktemp -d "${TMPDIR:-/tmp}/$name-install-test.XXXXXX") || die "cannot create a temp directory"
bin=
cleanup() {
	if [ -n "$bin" ] && [ -d "$work/project" ]; then
		(cd "$work/project" && "$bin" stop >/dev/null 2>&1) || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT
trap 'cleanup; exit 1' HUP INT TERM

# 1. checksums
for f in "$raw" "$archive"; do
	[ -f "$assets/$f" ] || die "$f not found in $assets"
	want=$(listed "$f")
	[ -n "$want" ] || die "no line for $f in checksums.txt"
	got=$(sha256 "$assets/$f")
	[ "$got" = "$want" ] || die "$f is $got, checksums.txt says $want"
done
ok "$raw and $archive match checksums.txt"

# 2. archive contents
mkdir "$work/x"
if [ "$os" = windows ]; then
	if command -v unzip >/dev/null 2>&1; then
		unzip -q "$assets/$archive" -d "$work/x"
	else
		powershell.exe -NoLogo -NoProfile -NonInteractive -Command \
			"Expand-Archive -LiteralPath '$(cygpath -w "$assets/$archive")' -DestinationPath '$(cygpath -w "$work/x")'"
	fi
else
	tar -xzf "$assets/$archive" -C "$work/x"
fi
[ -f "$work/x/$name$exe" ] || die "$archive has no $name$exe"
cmp -s "$work/x/$name$exe" "$assets/$raw" || die "the binary in $archive differs from $raw"
for f in LICENSE README.md; do
	[ -f "$work/x/$f" ] || die "$archive has no $f"
done
ok "$archive holds $name$exe identical to $raw, LICENSE and README.md"

# 3. scripts/install.sh from a file:// release
mkdir -p "$work/bin"
bin=$work/bin/$name$exe
if [ "$os" = windows ]; then
	cp "$work/x/$name$exe" "$bin"
	note "scripts/install.sh is for macOS and Linux; installed $archive by extraction"
else
	mkdir -p "$work/releases/v$version" "$work/bad/v$version"
	for f in checksums.txt "$archive"; do cp "$assets/$f" "$work/releases/v$version/"; done
	SPECWAVE_RELEASE_BASE_URL=file://$work/releases PATH=$(dirname "$(command -v curl)"):/usr/bin:/bin \
		sh "$root/scripts/install.sh" --version "$version" --dir "$work/bin" ||
		die "scripts/install.sh failed"
	[ -x "$bin" ] || die "scripts/install.sh did not install $bin"
	cmp -s "$bin" "$assets/$raw" || die "scripts/install.sh installed a binary that differs from $raw"
	ok "scripts/install.sh installed $name into $work/bin"

	# A corrupted archive is refused and nothing is installed.
	cp "$assets/checksums.txt" "$work/bad/v$version/"
	cp "$assets/$archive" "$work/bad/v$version/"
	printf 'x' >>"$work/bad/v$version/$archive"
	mkdir "$work/badbin"
	if SPECWAVE_RELEASE_BASE_URL=file://$work/bad PATH=$(dirname "$(command -v curl)"):/usr/bin:/bin \
		sh "$root/scripts/install.sh" --version "$version" --dir "$work/badbin" >"$work/bad.log" 2>&1; then
		die "scripts/install.sh accepted a corrupted archive"
	fi
	grep -q 'checksum mismatch' "$work/bad.log" || die "scripts/install.sh failed without naming the mismatch: $(cat "$work/bad.log")"
	[ ! -e "$work/badbin/$name" ] || die "scripts/install.sh left a binary after a mismatch"
	ok "scripts/install.sh refused a corrupted archive: $(grep 'checksum mismatch' "$work/bad.log")"
fi

# 4. version
out=$("$bin" version) || die "$name version failed"
case $out in
"$name $version "*) ok "$out" ;;
*) die "$name version printed \"$out\", want \"$name $version ...\"" ;;
esac

# 5. serve and stop in a scratch project (never port 4777, never the repository's .specwave)
mkdir "$work/project"
(cd "$work/project" && "$bin" serve --port 0 --detach --quiet) || die "$name serve --port 0 --detach failed"
server_json=$work/project/.$name/run/server.json
[ -f "$server_json" ] || die "serve did not write $server_json"
port=$(sed -n 's/.*"port"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$server_json" | head -n 1)
[ -n "$port" ] || die "no port in $server_json"
status=$(curl -q -s -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:$port/healthz") || status=000
[ "$status" = 200 ] || die "GET /healthz on port $port answered $status"
ok "serve answered GET /healthz with 200 on 127.0.0.1:$port"
(cd "$work/project" && "$bin" stop) >/dev/null || die "$name stop failed"
[ ! -f "$server_json" ] || die "$server_json still present after stop"
if curl -q -s -o /dev/null --max-time 2 "http://127.0.0.1:$port/healthz"; then
	die "server still answers on port $port after stop"
fi
ok "stop stopped the server"

# 6. demo replay (TRD §11). The replay and the comparison with
# testdata/sessions/demo.expected.json are wired by add-demo-session (user
# decision 2026-11-30), which must replace this block. Until `specwave demo`
# exists the step is skipped on pull requests and fails for a release tag
# (SPECWAVE_REQUIRE_DEMO=1). Once the command and the expected projection are
# both present but nothing replays them here, the run fails, so the gate
# cannot pass unwired.
expected=$root/testdata/sessions/demo.expected.json
have_demo=1
"$bin" demo -h >"$work/demo.out" 2>&1 || true
if grep -q 'unknown command' "$work/demo.out"; then have_demo=0; fi
if [ "$have_demo" = 0 ] || [ ! -f "$expected" ]; then
	if [ "${SPECWAVE_REQUIRE_DEMO:-}" = 1 ]; then
		die "no demo replay: the TRD §11 release gate needs specwave demo to replay on every platform (add-demo-session)"
	fi
	note "demo replay skipped: add-demo-session not merged (no specwave demo or testdata/sessions/demo.expected.json yet); a non-prerelease tag fails here"
else
	die "specwave demo and $expected exist but this script does not replay the demo yet; wire it (add-demo-session)"
fi

ok "all checks passed on $os/$arch$libc"
