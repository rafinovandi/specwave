#!/bin/sh
# Install test of the npm package from the built release assets (TRD §11,
# FR-02, NFR-08; change add-npm-launcher). Run by the CI npm install matrix on
# macOS, Linux and Windows (Git Bash), and locally after
# `make release-snapshot`.
#
# Usage: scripts/npm-install-test.sh ASSETS_DIR
#
#   ASSETS_DIR  the collected release assets (scripts/release-check.sh collect)
#
# It packs the package with pins generated from ASSETS_DIR/checksums.txt
# (scripts/npm-package.sh, which publishes nothing), serves ASSETS_DIR from a
# local HTTPS server on 127.0.0.1 (the launcher's only network access), and
# runs the packed tarball with `npx --package <tarball> -- specwave ...`, with a
# scratch cache and a scratch npm cache, never the real ~/.cache/specwave:
#   1. `version` downloads, verifies, caches and prints "specwave <version>";
#   2. the cache holds the binary of this platform byte for byte, mode 0700;
#   3. with the server stopped, a second run works from the cache, silently;
#   4. `serve --port 0 --detach --quiet` and `stop` pass through the launcher;
#   5. a tampered cached binary is deleted, not run, and exits non-zero;
#   6. `--demo` passes through the launcher to the binary's demo command
#      (scripts/install-test.sh checks the demo the binary serves).

set -eu
set -f

name=specwave

die() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::error::npm-install-test: %s\n' "$*" >&2
	else
		printf 'npm-install-test: FAIL: %s\n' "$*" >&2
	fi
	exit 1
}

ok() {
	printf 'npm-install-test: ok: %s\n' "$*"
}

[ "$#" -eq 1 ] || die "usage: scripts/npm-install-test.sh ASSETS_DIR"
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
assets=$(CDPATH='' cd -- "$1" && pwd -P) || die "cannot open $1"
version=${SPECWAVE_VERSION:-}
[ -n "$version" ] || version=$("$root/scripts/release-version.sh") || exit 1
command -v node >/dev/null 2>&1 || die "node not found"
command -v npx >/dev/null 2>&1 || die "npx not found"

exe=
case $(uname -s) in
Darwin) os=darwin ;;
Linux) os=linux ;;
MINGW* | MSYS* | CYGWIN*)
	os=windows
	exe=.exe
	;;
*) die "unsupported operating system $(uname -s)" ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "unsupported CPU architecture $(uname -m)" ;;
esac
[ "$os" = windows ] && arch=amd64
raw=${name}_${version}_${os}_$arch$exe
[ -f "$assets/$raw" ] || die "$raw not found in $assets"
printf 'npm-install-test: %s %s on %s/%s, node %s\n' "$name" "$version" "$os" "$arch" "$(node --version)"

# mode_of FILE: prints the first field of `ls -ld`, e.g. -rwx------.
mode_of() {
	# Splitting the ls line into fields is the point; globbing is off (set -f).
	# shellcheck disable=SC2046
	set -- $(ls -ld -- "$1")
	printf '%s\n' "$1"
}

# native PATH: the form node.exe understands on Windows; unchanged elsewhere.
native() {
	if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else printf '%s\n' "$1"; fi
}

work=$(mktemp -d "${TMPDIR:-/tmp}/$name-npm-install-test.XXXXXX") || die "cannot create a temp directory"
server=
cleanup() {
	if [ -n "$server" ]; then kill "$server" 2>/dev/null || true; fi
	if [ -d "$work/project" ] && [ -n "${cache:-}" ]; then
		(cd "$work/project" && "$cache" stop >/dev/null 2>&1) || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT
trap 'cleanup; exit 1' HUP INT TERM

# 1. the package, pinned to these assets, packed and dry-run published.
mkdir "$work/pack" "$work/home" "$work/xdg" "$work/npm-cache" "$work/project"
tarball=$("$root/scripts/npm-package.sh" pack "$assets" "$work/pack") || die "scripts/npm-package.sh failed"
ok "packed $(basename "$tarball") with pins from $assets/checksums.txt; npm publish --dry-run published nothing"

# 2. the release host: HTTPS on 127.0.0.1, the assets under /v<version>/.
node "$root/npm/spec/support/serve-release.js" "$(native "$assets")" "$version" "$(native "$work/port")" "$(native "$work/ca.pem")" &
server=$!
tries=0
while [ ! -s "$work/port" ]; do
	tries=$((tries + 1))
	[ "$tries" -le 100 ] || die "the local release host did not start"
	sleep 0.1
done
port=$(cat "$work/port")
ok "serving the assets on https://127.0.0.1:$port"

HOME=$work/home
USERPROFILE=$(native "$work/home")
XDG_CACHE_HOME=$(native "$work/xdg")
SPECWAVE_RELEASE_BASE_URL=https://127.0.0.1:$port
NODE_EXTRA_CA_CERTS=$(native "$work/ca.pem")
npm_config_cache=$(native "$work/npm-cache")
npm_config_update_notifier=false
npm_config_fund=false
npm_config_audit=false
export HOME USERPROFILE XDG_CACHE_HOME SPECWAVE_RELEASE_BASE_URL NODE_EXTRA_CA_CERTS npm_config_cache npm_config_update_notifier npm_config_fund npm_config_audit

cache=$work/xdg/$name/$version/$name$exe
tar_arg=$(native "$tarball")

# 3. first run: download, verify, cache, run.
out=$(cd "$work/project" && npx --yes --package "$tar_arg" -- specwave version 2>"$work/first.err") || die "npx version failed: $(cat "$work/first.err")"
case $out in
"$name $version "*) ok "npx version printed: $out" ;;
*) die "npx version printed \"$out\", want \"$name $version ...\"" ;;
esac
grep -q downloading "$work/first.err" || die "the first run did not report a download: $(cat "$work/first.err")"
[ -f "$cache" ] || die "the binary was not cached at $cache"
cmp -s "$cache" "$assets/$raw" || die "the cached binary differs from $raw"
ok "the first run downloaded $raw and cached it at $cache"
# The cached binary is owner-only (ADR-069), as the plugin launcher writes it.
# Windows has no mode bits to read.
if [ "$os" != windows ]; then
	mode=$(mode_of "$cache")
	# A trailing @ or + (extended attributes, ACLs) is not part of the mode.
	case $mode in
	-rwx------*) ok "the cached binary is owner-only: $mode" ;;
	*) die "the cached binary has mode $mode, want -rwx------" ;;
	esac
fi

# 4. second run, with the release host gone: from the cache, no network.
kill "$server" 2>/dev/null || true
wait "$server" 2>/dev/null || true
server=
SPECWAVE_RELEASE_BASE_URL=https://127.0.0.1:1
export SPECWAVE_RELEASE_BASE_URL
out=$(cd "$work/project" && npx --yes --package "$tar_arg" -- specwave version 2>"$work/second.err") || die "the offline run failed: $(cat "$work/second.err")"
case $out in
"$name $version "*) ok "second run, host stopped: $out" ;;
*) die "the offline run printed \"$out\"" ;;
esac
[ ! -s "$work/second.err" ] || die "the cached run printed on stderr: $(cat "$work/second.err")"

# 5. serve and stop pass through the launcher (never port 4777).
(cd "$work/project" && npx --yes --package "$tar_arg" -- specwave serve --port 0 --detach --quiet) || die "serve through the launcher failed"
server_json=$work/project/.$name/run/server.json
[ -f "$server_json" ] || die "serve did not write $server_json"
sport=$(sed -n 's/.*"port"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\).*/\1/p' "$server_json" | head -n 1)
[ -n "$sport" ] || die "no port in $server_json"
status=$(curl -q -s -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:$sport/healthz") || status=000
[ "$status" = 200 ] || die "GET /healthz on port $sport answered $status"
(cd "$work/project" && npx --yes --package "$tar_arg" -- specwave stop) >/dev/null || die "stop through the launcher failed"
[ ! -f "$server_json" ] || die "$server_json still present after stop"
ok "serve and stop worked through the launcher (127.0.0.1:$sport)"

# 6. a tampered cached binary is deleted, never run. The copy is changed
# and renamed over the cache: the server stopped in step 5 may still be
# exiting, and writing to a running executable fails with "Text file busy".
cp "$cache" "$cache.tamper" || die "could not copy $cache"
printf 'x' >>"$cache.tamper" || die "could not change the copy of $cache"
mv -f "$cache.tamper" "$cache" || die "could not rename the copy over $cache"
if (cd "$work/project" && npx --yes --package "$tar_arg" -- specwave version >"$work/tamper.out" 2>"$work/tamper.err"); then
	die "the launcher ran a tampered binary"
fi
grep -q 'checksum mismatch' "$work/tamper.err" || die "the tampered run did not name the mismatch: $(cat "$work/tamper.err")"
[ ! -s "$work/tamper.out" ] || die "the tampered binary produced output: $(cat "$work/tamper.out")"
[ ! -e "$cache" ] || die "the tampered binary was not deleted"
ok "a tampered cached binary was refused and deleted: $(grep 'checksum mismatch' "$work/tamper.err")"

# 7. `npx @santekno/specwave --demo` (TRD §4.1, FR-73; add-demo-session):
# the flag reaches the binary's demo command. The cache step 6 emptied is
# refilled with this platform's binary from the assets, which the launcher
# checks against its pin before running it. The demo the binary serves is
# checked by scripts/install-test.sh step 6 (scripts/demo-check.sh).
cp "$assets/$raw" "$cache.seed" || die "could not copy $raw into the cache"
chmod 700 "$cache.seed" || die "could not make the cached copy executable"
mv -f "$cache.seed" "$cache" || die "could not rename the copy over $cache"
out=$(cd "$work/project" && npx --yes --package "$tar_arg" -- specwave --demo --help 2>&1) || die "npx specwave --demo --help failed: $out"
case $out in
*"Usage: $name demo "*) ok "--demo reached $name demo through the launcher" ;;
*) die "npx specwave --demo --help did not print the demo usage: $out" ;;
esac

ok "all checks passed on $os/$arch"
