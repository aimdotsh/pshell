#!/bin/bash
# Check the actual archives before they can be copied into the release.
# Usage: verify_macos_package.sh DIR VERSION {arm64|amd64} {0|1 (require notarization)}
set -euo pipefail
dir=$1 version=$2 arch=$3 notarize=$4
case "$arch" in
	arm64) cpu=arm64 ;;
	amd64) cpu=x86_64 ;;
	*) echo "unknown macOS architecture: $arch" >&2; exit 2 ;;
esac
case "$notarize" in 0|1) ;; *) exit 2 ;; esac
stem="$dir/pshell-$version-darwin-$arch"
scratch=$(mktemp -d "$dir/check.XXXXXXXX")
mounted=0
cleanup() {
	if [ "$mounted" = 1 ]; then
		hdiutil detach "$scratch/image" -quiet || exit 1
	fi
	rm -rf "$scratch"
}
trap cleanup EXIT

verify_app() {
	local app="$1/pshell.app"
	codesign --verify --deep --strict --verbose=2 "$app"
	# The executable alone can carry a valid linker signature.
	test -s "$app/Contents/_CodeSignature/CodeResources"
	test "$(plutil -extract CFBundleIdentifier raw -o - "$app/Contents/Info.plist")" = io.github.aimdotsh.pshell
	test "$(plutil -extract CFBundleShortVersionString raw -o - "$app/Contents/Info.plist")" = "$version"
	lipo "$app/Contents/MacOS/pshell" -verify_arch "$cpu"
	if [ "$notarize" = 1 ]; then
		xcrun stapler validate "$app"
		spctl --assess --type execute --verbose=2 "$app"
	fi
}

ditto -x -k "$stem.zip" "$scratch/zip"
verify_app "$scratch/zip"
codesign --verify --strict --verbose=2 "$stem.dmg"
if [ "$notarize" = 1 ]; then
	xcrun stapler validate "$stem.dmg"
	spctl --assess --type open --context context:primary-signature --verbose=2 "$stem.dmg"
fi
mkdir "$scratch/image"
hdiutil attach "$stem.dmg" -readonly -nobrowse -noautoopen -mountpoint "$scratch/image" -quiet
mounted=1
verify_app "$scratch/image"
cmp "$scratch/zip/pshell.app/Contents/MacOS/pshell" "$scratch/image/pshell.app/Contents/MacOS/pshell"
echo "   verified macOS $arch application in ZIP and DMG"
