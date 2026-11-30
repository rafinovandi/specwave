#!/bin/sh
# Install the specwave binary from a GitHub release, verified against the
# release's checksums.txt (NFR-12, docs/RELEASING.md, change add-release-pipeline).
#
#   curl -fsSL https://raw.githubusercontent.com/santekno/specwave/main/scripts/install.sh | sh
#   curl -fsSL https://raw.githubusercontent.com/santekno/specwave/main/scripts/install.sh | sh -s -- --version 0.1.0 --dir ~/.local/bin
#
# Options:
#   --version V   release to install, with or without the leading v
#                 (default: the latest release)
#   --dir D       install directory (default: $HOME/.local/bin)
#
# Steps: download checksums.txt and specwave_<version>_<os>_<arch>.tar.gz into
# a private temp directory; when cosign is installed, verify the keyless
# signature bundle checksums.txt.sigstore.json against the release workflow
# identity; compare the archive's SHA-256 with its checksums.txt line, and on a
# mismatch delete it, print both values and exit 1 without installing; then
# extract, check that the binary reports the version, and move it into place.
# macOS and Linux only; on Windows use the plugin or `npx @santekno/specwave`.
#
# Environment:
#   SPECWAVE_RELEASE_BASE_URL  replaces https://github.com/santekno/specwave/releases/download
#                              (tests and mirrors); assets are read from <base>/v<version>/.
#                              --version is then required. checksums.txt still applies.

set -eu
set -f
umask 022

name=specwave
repo=santekno/specwave
default_base=https://github.com/$repo/releases/download
identity_prefix=https://github.com/$repo/.github/workflows/release.yml@refs/tags/v
issuer=https://token.actions.githubusercontent.com

die() {
	printf '%s\n' "$name install: $*" >&2
	exit 1
}

say() {
	printf '%s\n' "$name install: $*"
}

version=
dir=${HOME:-}/.local/bin
while [ "$#" -gt 0 ]; do
	case $1 in
	--version)
		[ "$#" -ge 2 ] || die "--version needs a value"
		version=${2#v}
		shift 2
		;;
	--dir)
		[ "$#" -ge 2 ] || die "--dir needs a value"
		dir=$2
		shift 2
		;;
	-h | --help)
		sed -n '2,25p' "$0" 2>/dev/null || true
		exit 0
		;;
	*) die "unknown argument: $1" ;;
	esac
done

case $dir in
/*) ;;
*) die "install directory must be an absolute path: $dir" ;;
esac

os=$(uname -s)
case $os in
Darwin) os=darwin ;;
Linux) os=linux ;;
MINGW* | MSYS* | CYGWIN*) die "Windows is not supported by this installer; use the Claude Code plugin or npx @santekno/specwave" ;;
*) die "unsupported operating system: $os" ;;
esac
arch=$(uname -m)
case $arch in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "unsupported CPU architecture: $arch" ;;
esac

command -v curl >/dev/null 2>&1 || die "curl not found"
command -v tar >/dev/null 2>&1 || die "tar not found"

base=${SPECWAVE_RELEASE_BASE_URL:-$default_base}
proto='=https'
if [ -n "${SPECWAVE_RELEASE_BASE_URL:-}" ]; then
	proto='=https,http,file'
	[ -n "$version" ] || die "--version is required with SPECWAVE_RELEASE_BASE_URL"
fi

# -q first: no ~/.curlrc. HTTPS only unless the base URL is overridden.
fetch() {
	curl -q -fsSL --proto "$proto" --proto-redir "$proto" --connect-timeout 10 --max-time 300 \
		--max-filesize 104857600 -o "$2" "$1"
}

if [ -z "$version" ]; then
	# /releases/latest redirects to /releases/tag/v<version>.
	latest=$(curl -q -fsSLI --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 60 \
		-o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest") ||
		die "cannot resolve the latest release"
	version=${latest##*/}
	version=${version#v}
fi
# Only [0-9A-Za-z.-] can be a release version; this rejects a newline (grep
# matches per line) or a slash before the version reaches a URL or a path.
case $version in
'' | *[!0-9A-Za-z.-]*) die "not a release version: $version" ;;
esac
if ! printf '%s\n' "$version" |
	grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'; then
	die "not a release version: $version"
fi

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sum=$(sha256sum "$1")
	elif command -v shasum >/dev/null 2>&1; then
		sum=$(shasum -a 256 "$1")
	elif command -v openssl >/dev/null 2>&1; then
		sum=$(openssl dgst -sha256 -r "$1")
	else
		die "no SHA-256 tool found (sha256sum, shasum or openssl)"
	fi
	printf '%s\n' "${sum%% *}" | tr 'ABCDEF' 'abcdef'
}

archive=${name}_${version}_${os}_${arch}.tar.gz
url=$base/v$version

tmp=$(mktemp -d "${TMPDIR:-/tmp}/$name-install.XXXXXX") || die "cannot create a temp directory"
trap 'rm -rf "$tmp"' EXIT
trap 'rm -rf "$tmp"; exit 1' HUP INT TERM

say "downloading $name $version for $os/$arch"
fetch "$url/checksums.txt" "$tmp/checksums.txt" || die "cannot download $url/checksums.txt"

if command -v cosign >/dev/null 2>&1; then
	fetch "$url/checksums.txt.sigstore.json" "$tmp/checksums.txt.sigstore.json" ||
		die "cannot download $url/checksums.txt.sigstore.json"
	cosign verify-blob --bundle "$tmp/checksums.txt.sigstore.json" \
		--certificate-identity "${identity_prefix}$version" \
		--certificate-oidc-issuer "$issuer" "$tmp/checksums.txt" >/dev/null 2>&1 ||
		die "the signature of checksums.txt does not verify for ${identity_prefix}$version; not installing"
	say "checksums.txt signature verified (cosign)"
else
	say "cosign not found; checksums.txt signature not checked (docs/RELEASING.md shows how)"
fi

want=$(awk -v f="$archive" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$tmp/checksums.txt" |
	tr 'ABCDEF' 'abcdef')
case $want in
'' | *[!0-9a-f]*) die "no usable line for $archive in checksums.txt" ;;
esac
[ "${#want}" -eq 64 ] || die "no usable line for $archive in checksums.txt"

fetch "$url/$archive" "$tmp/$archive" || die "cannot download $url/$archive"
got=$(sha256 "$tmp/$archive")
if [ "$got" != "$want" ]; then
	rm -f "$tmp/$archive"
	die "checksum mismatch for $archive: got $got, checksums.txt says $want; deleted it, nothing installed"
fi

mkdir "$tmp/x"
tar -xzf "$tmp/$archive" -C "$tmp/x" "$name" || die "cannot extract $name from $archive"
if [ ! -f "$tmp/x/$name" ] || [ -L "$tmp/x/$name" ]; then
	die "$archive has no regular $name file"
fi
chmod 755 "$tmp/x/$name"
out=$("$tmp/x/$name" version 2>/dev/null) || die "the downloaded $name does not run on this machine"
case $out in
"$name $version "*) ;;
*) die "the downloaded binary reports \"$out\", expected $name $version" ;;
esac

mkdir -p "$dir" || die "cannot create $dir"
# Copy next to the target first, then rename, so a running copy is never
# half-written.
cp "$tmp/x/$name" "$dir/.$name.install.$$" || die "cannot write to $dir"
mv -f "$dir/.$name.install.$$" "$dir/$name" || {
	rm -f "$dir/.$name.install.$$"
	die "cannot move $name into $dir"
}
say "installed $out"
say "to $dir/$name"
case ":${PATH:-}:" in
*":$dir:"*) ;;
*) say "$dir is not on PATH; add it to run $name directly" ;;
esac
