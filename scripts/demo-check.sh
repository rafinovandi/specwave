#!/bin/sh
# Headless check of the bundled demo session (FR-73, TRD §11 release gate;
# change add-demo-session). Step 6 of scripts/install-test.sh runs it with the
# installed binary on every install-matrix leg (macOS, Linux glibc and musl,
# Windows Git Bash). It needs only sh, awk, sed, cmp, ls, and curl, so busybox
# is enough.
#
# Usage: scripts/demo-check.sh SPECWAVE
#
#   SPECWAVE  the specwave binary to check
#
# It runs `SPECWAVE demo --port 0 --open=false` in an empty scratch project,
# reads the dashboard link it prints, and checks, each failing the run with
# one line:
#   1. GET /v1/state with the link's token is testdata/sessions/demo.expected.json
#      byte for byte (the file with its formatting whitespace removed), followed
#      by the settings member the server adds;
#   2. GET /v1/stream sends the lines of testdata/sessions/demo.events.jsonl,
#      byte for byte and in order, and ends;
#   3. a decision request gets 409 (the demo is read-only, SEC-07);
#   4. after the demo is stopped its port is closed, and it wrote no file.

set -eu
set -f

name=specwave

die() {
	if [ "${GITHUB_ACTIONS:-}" = true ]; then
		printf '::error::demo-check: %s\n' "$*" >&2
	else
		printf 'demo-check: FAIL: %s\n' "$*" >&2
	fi
	exit 1
}

ok() {
	printf 'demo-check: ok: %s\n' "$*"
}

[ "$#" -eq 1 ] || die "usage: scripts/demo-check.sh SPECWAVE"
bin=$1
[ -f "$bin" ] || die "$bin not found"
case $bin in
/*) ;;
*) bin=$(pwd -P)/$bin ;;
esac
root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
expected=$root/testdata/sessions/demo.expected.json
events=$root/testdata/sessions/demo.events.jsonl
for f in "$expected" "$events"; do
	[ -f "$f" ] || die "$f not found"
done
windows=0
case $(uname -s) in
MINGW* | MSYS* | CYGWIN*) windows=1 ;;
esac

work=$(mktemp -d "${TMPDIR:-/tmp}/$name-demo-check.XXXXXX") || die "cannot create a temp directory"
pid=
# stop ends the demo. On Windows, Git Bash's kill cannot always end a native
# process, so its Windows process is ended by id too.
stop() {
	[ -n "$pid" ] || return 0
	winpid=
	if [ "$windows" = 1 ] && [ -r "/proc/$pid/winpid" ]; then winpid=$(cat "/proc/$pid/winpid"); fi
	kill "$pid" 2>/dev/null || true
	if [ -n "$winpid" ]; then taskkill //F //PID "$winpid" >/dev/null 2>&1 || true; fi
	wait "$pid" 2>/dev/null || true
	pid=
}
cleanup() {
	stop
	rm -rf "$work"
}
# PIPE too: a reader that stops early (| head) must not leave the demo running.
trap cleanup EXIT
trap 'cleanup; exit 1' HUP INT TERM PIPE

# minify prints a JSON file without the whitespace outside its strings (JSON
# strings never span lines), as Go's json.Marshal writes it: the form of the
# /v1/state body.
minify() {
	LC_ALL=C awk '
	{
		out = ""
		n = length($0)
		for (i = 1; i <= n; i++) {
			c = substr($0, i, 1)
			if (str) {
				out = out c
				if (esc) esc = 0
				else if (c == "\\") esc = 1
				else if (c == "\"") str = 0
			} else if (c == "\"") {
				str = 1
				out = out c
			} else if (c != " " && c != "\t" && c != "\r") {
				out = out c
			}
		}
		printf "%s", out
	}
	END { printf "\n" }' "$1"
}

# The demo, on a free port, in an empty project, with no browser.
mkdir "$work/project"
(cd "$work/project" && exec "$bin" demo --port 0 --open=false) >"$work/out" 2>"$work/err" &
pid=$!
link=
tries=0
while :; do
	link=$(sed -n "s|^$name dashboard: \\(http://127\\.0\\.0\\.1:[0-9][0-9]*/#token=[A-Za-z0-9_-][A-Za-z0-9_-]*&replay=[0-9]\\)\$|\\1|p" "$work/out" | head -n 1)
	[ -z "$link" ] || break
	kill -0 "$pid" 2>/dev/null || die "$name demo exited: $(cat "$work/err")"
	tries=$((tries + 1))
	[ "$tries" -le 20 ] || die "$name demo printed no dashboard link in 20 s: $(cat "$work/out" "$work/err")"
	sleep 1
done
base=${link%%/#*}
port=${base##*:}
token=${link#*#token=}
token=${token%%&*}
grep -q "^$name demo: bundled demo session, [0-9][0-9]* events, read-only at $base/ " "$work/out" ||
	die "$name demo did not say it serves the bundled session read-only: $(cat "$work/out")"
auth="Authorization: Bearer $token"
ok "$name demo serves on $base"

# 1. the final projection.
status=$(curl -q -s -o "$work/state" -w '%{http_code}' --max-time 10 -H "$auth" "$base/v1/state") || status=000
[ "$status" = 200 ] || die "GET /v1/state answered $status"
want=$(minify "$expected")
got=$(cat "$work/state")
case $want in
*"}") ;;
*) die "$expected does not end with }" ;;
esac
case $got in
"${want%?}"',"settings":'*) ;;
*) die "GET /v1/state is not testdata/sessions/demo.expected.json byte for byte (${#got} bytes served, ${#want} expected before the settings)" ;;
esac
ok "GET /v1/state equals testdata/sessions/demo.expected.json byte for byte"

# 2. every event, in order, then the end of the stream.
curl -q -s -o "$work/stream" --max-time 30 -H "$auth" "$base/v1/stream" || die "GET /v1/stream failed or did not end"
sed -n 's/^data: //p' "$work/stream" >"$work/stream.events"
cmp -s "$work/stream.events" "$events" ||
	die "GET /v1/stream did not send the lines of testdata/sessions/demo.events.jsonl ($(sed -n '$=' "$work/stream.events") of $(sed -n '$=' "$events") lines)"
ok "GET /v1/stream sent the $(sed -n '$=' "$events") events of testdata/sessions/demo.events.jsonl and ended"

# 3. read-only: the recorded decision is all there is.
status=$(curl -q -s -o "$work/decision" -w '%{http_code}' --max-time 10 -H "$auth" -H 'Content-Type: application/json' \
	-X POST --data '{"outcome":"allow"}' "$base/v1/approvals/any/decision") || status=000
[ "$status" = 409 ] || die "POST /v1/approvals/any/decision answered $status, want 409"
grep -q 'read-only' "$work/decision" || die "the 409 does not say read-only: $(cat "$work/decision")"
ok "a decision request got 409: $(cat "$work/decision")"

# 4. stop: the port closes and the project stays empty.
stop
if curl -q -s -o /dev/null --max-time 2 "http://127.0.0.1:$port/healthz"; then
	die "the demo still answers on port $port after it was stopped"
fi
left=$(ls -A "$work/project")
[ -z "$left" ] || die "$name demo wrote into the project: $left"
ok "the demo stopped and wrote no file"
