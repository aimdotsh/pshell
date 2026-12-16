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
# Names and digests match, but none of the fixtures has a ticket. A strict
# verification must fail even on a machine without Apple's tools.
if bash "$root/tools/release.sh" --check-dir "$fixture" --version 0.4.41 --platforms mac --notarize >/dev/null 2>&1; then
	echo "accepted checksum-only fixtures as notarized" >&2
	exit 1
fi
if bash "$root/tools/release.sh" --check-dir "$fixture" --version 0.4.41 --platforms linux --notarize >/dev/null 2>&1; then
	echo "accepted notarization without a macOS target" >&2
	exit 1
fi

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

if bash "$root/tools/release.sh" --no-sign --notarize --check-dir "$fixture" --version 0.4.41 --platforms mac >options.log 2>&1 ||
	! grep -q 'incompatible' options.log; then
	echo "release must reject conflicting signing options" >&2
	exit 1
fi

[ "$(uname -s)" = Darwin ] || exit 0
# Only local fixtures, no publisher credentials, app launch or Apple submission.
case "$(uname -m)" in
	arm64) arch=arm64 ;;
	x86_64) arch=amd64 ;;
	*) exit 1 ;;
esac
mkdir -p source/pshell.app/Contents/{MacOS,Resources} packages
app=source/pshell.app
printf 'int main(void) { return 0; }\n' | clang -x c - -o "$app/Contents/MacOS/pshell"
printf 'fixture\n' > "$app/Contents/Resources/test.txt"
cat > "$app/Contents/Info.plist" <<'PLIST'
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>io.github.aimdotsh.pshell</string>
<key>CFBundleShortVersionString</key><string>0.5.15</string>
<key>CFBundleExecutable</key><string>pshell</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
PLIST
stem="packages/pshell-0.5.15-darwin-$arch"
verify() {
	bash "$root/tools/verify_macos_package.sh" "$fixture/packages" 0.5.15 "$arch" 0
}
ditto -c -k --keepParent "$app" unsigned.zip
codesign --force --sign - "$app"
ditto -c -k --keepParent "$app" "$stem.zip"
hdiutil create -quiet -srcfolder source -format UDZO "$stem.dmg"
codesign --sign - "$stem.dmg"
verify
mv "$stem.zip" signed.zip
mv unsigned.zip "$stem.zip"
if verify >unsigned.log 2>&1; then
	echo "accepted an app with no bundle signature" >&2
	exit 1
fi
mv signed.zip "$stem.zip"
printf 'changed\n' >> "$app/Contents/Resources/test.txt"
hdiutil create -quiet -srcfolder source -format UDZO changed.dmg
codesign --sign - changed.dmg
mv changed.dmg "$stem.dmg"
if verify >tampered.log 2>&1; then
	echo "accepted a changed resource inside a signed disk image" >&2
	exit 1
fi
