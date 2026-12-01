#!/bin/sh
# Install the pinned Syft release binary for CI (change add-release-pipeline).
#
# Usage: scripts/install-syft.sh DEST_DIR
#
# Syft writes the SBOMs that GoReleaser attaches to a release. It is a CI-only
# tool: it is never distributed and none of its code enters the binary,
# web/dist, or a release asset (TRD §14, ADR-021 and ADR-040).
#
# The exact release is downloaded by URL, never through Syft's install.sh from
# a movable tag, and used only when both checks pass:
#   1. cosign verifies the keyless signature bundle of syft_<v>_checksums.txt
#      against Anchore's release workflow identity and the GitHub OIDC issuer
#      (the values Syft's own install.sh uses at v1.57.2, line 606-607:
#      https://github.com/anchore/syft/blob/v1.57.2/install.sh);
#   2. the archive's SHA-256 equals its line in that verified checksums file.
# DEST_DIR then holds the `syft` binary; the caller adds it to PATH.
#
# Environment:
#   SYFT_RELEASE_BASE_URL  replaces https://github.com/anchore/syft/releases/download
#                          (tests); assets are read from <base>/v<version>/.

set -eu
set -f
umask 022

syft_version=1.57.2
identity=https://github.com/anchore/syft/.github/workflows/release.yaml@refs/heads/main
issuer=https://token.actions.githubusercontent.com

die() {
	printf '%s\n' "install-syft: $*" >&2
	exit 1
}

[ "$#" -eq 1 ] || die "usage: scripts/install-syft.sh DEST_DIR"
dest=$1

os=$(uname -s)
case $os in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) die "unsupported operating system $os" ;;
esac
arch=$(uname -m)
case $arch in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "unsupported CPU architecture $arch" ;;
esac
command -v cosign >/dev/null 2>&1 || die "cosign not found; install it first (sigstore/cosign-installer)"
command -v curl >/dev/null 2>&1 || die "curl not found"

base=${SYFT_RELEASE_BASE_URL:-https://github.com/anchore/syft/releases/download}
proto='=https'
[ -z "${SYFT_RELEASE_BASE_URL:-}" ] || proto='=https,http,file'
url=$base/v$syft_version
archive=syft_${syft_version}_${os}_${arch}.tar.gz
sums=syft_${syft_version}_checksums.txt
bundle=$sums.sigstore.json

tmp=$(mktemp -d "${TMPDIR:-/tmp}/syft-install.XXXXXX") || die "cannot create a temp directory"
trap 'rm -rf "$tmp"' EXIT
trap 'rm -rf "$tmp"; exit 1' HUP INT TERM

for f in "$sums" "$bundle" "$archive"; do
	# GitHub's release download host sometimes answers a transient error
	# (seen as HTTP 618 in CI); retry for up to two minutes before failing.
	curl -q -fsSL --proto "$proto" --proto-redir "$proto" --connect-timeout 10 --max-time 300 \
		--retry 5 --retry-delay 5 --retry-all-errors --retry-max-time 120 \
		--max-filesize 104857600 -o "$tmp/$f" "$url/$f" || die "cannot download $url/$f"
done

cosign verify-blob --bundle "$tmp/$bundle" \
	--certificate-identity "$identity" \
	--certificate-oidc-issuer "$issuer" "$tmp/$sums" >/dev/null 2>&1 ||
	die "the signature of $sums does not verify for $identity; not installing"

want=$(awk -v f="$archive" '$1 !~ /^#/ && NF == 2 && ($2 == f || $2 == "*" f) { print $1; exit }' "$tmp/$sums" |
	tr 'ABCDEF' 'abcdef')
case $want in
'' | *[!0-9a-f]*) die "no usable line for $archive in $sums" ;;
esac
[ "${#want}" -eq 64 ] || die "no usable line for $archive in $sums"
if command -v sha256sum >/dev/null 2>&1; then
	got=$(sha256sum "$tmp/$archive")
elif command -v shasum >/dev/null 2>&1; then
	got=$(shasum -a 256 "$tmp/$archive")
else
	die "no SHA-256 tool found (sha256sum or shasum)"
fi
got=$(printf '%s\n' "${got%% *}" | tr 'ABCDEF' 'abcdef')
[ "$got" = "$want" ] || die "checksum mismatch for $archive: got $got, $sums says $want; not installing"

mkdir -p "$dest" || die "cannot create $dest"
mkdir "$tmp/x"
tar -xzf "$tmp/$archive" -C "$tmp/x" syft || die "cannot extract syft from $archive"
{ [ -f "$tmp/x/syft" ] && [ ! -L "$tmp/x/syft" ]; } || die "$archive has no regular syft file"
chmod 755 "$tmp/x/syft"
mv -f "$tmp/x/syft" "$dest/syft"
printf '%s\n' "install-syft: installed syft $syft_version ($os/$arch) into $dest, signature and SHA-256 verified"
