#!/bin/bash
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "$root/tmp"
fixture=$(mktemp -d "$root/tmp/release-test.XXXXXXXX")
trap 'rm -rf "$fixture"' EXIT

cd "$fixture"
for arch in arm64 amd64; do
	printf 'fixture for %s\n' "$arch" > "pshell-0.4.41-darwin-$arch.dmg"
	printf 'zip fixture for %s\n' "$arch" > "pshell-0.4.41-darwin-$arch.zip"
done
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum pshell-* > SHA256SUMS
else
	shasum -a 256 pshell-* > SHA256SUMS
fi
check() {
	bash "$root/tools/release.sh" --check-dir "$fixture" --version 0.4.41 --platforms mac
}
check

package=pshell-0.4.41-darwin-arm64.zip
mv "$package" motty-0.4.41-darwin-arm64.zip
if check >/dev/null 2>&1; then
	echo "release check accepted an upstream package name" >&2
	exit 1
fi
mv motty-0.4.41-darwin-arm64.zip "$package"
printf 'corrupt\n' >> "$package"
if check >/dev/null 2>&1; then
	echo "release check accepted a changed package" >&2
	exit 1
fi
