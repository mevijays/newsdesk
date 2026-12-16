#!/bin/sh
# Builds NewsDesk.app and its disk image from two macOS binaries.
#
#   scripts/package-mac.sh VERSION ARM64_BINARY AMD64_BINARY OUT_DIR
#
# Unsigned (ad-hoc signed) unless these are set:
#   APPLE_SIGN_IDENTITY  e.g. "Developer ID Application: Name (TEAMID)", in this Mac's keychain
#   APPLE_NOTARY_PROFILE a profile saved with: xcrun notarytool store-credentials
# See docs/RELEASING.md.
set -eu

version=$1 arm64=$2 amd64=$3 out=$4
mkdir -p "$out" && out=$(cd "$out" && pwd) # absolute: makensis resolves paths from its script's folder
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

app="$work/stage/NewsDesk.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create -output "$app/Contents/MacOS/NewsDesk" "$arm64" "$amd64"
# macOS wants plain numbers in the version fields: 1.0.0-beta is shown as 1.0.0 there.
sed -e "s/@NUMBER@/${version%%-*}/g" -e "s/@VERSION@/$version/g" "$root/packaging/macos/Info.plist.in" > "$app/Contents/Info.plist"
plutil -lint -s "$app/Contents/Info.plist"
cp "$root/packaging/macos/NewsDesk.icns" "$app/Contents/Resources/"
printf 'APPL????' > "$app/Contents/PkgInfo"

identity=${APPLE_SIGN_IDENTITY:-}
if [ -n "$identity" ]; then
	codesign --force --timestamp --options runtime --sign "$identity" "$app"
else
	codesign --force --options runtime --sign - "$app"   # ad-hoc: required on Apple silicon
	cp "$root/packaging/macos/How to open NewsDesk.txt" "$work/stage/"
fi
codesign --verify --strict --verbose=1 "$app"

notarize() { # file
	# APPLE_NOTARY_KEYCHAIN: where the profile was saved, if not the login keychain (CI).
	xcrun notarytool submit "$1" --keychain-profile "$APPLE_NOTARY_PROFILE" ${APPLE_NOTARY_KEYCHAIN:+--keychain "$APPLE_NOTARY_KEYCHAIN"} --wait
}
if [ -n "$identity" ] && [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
	# The app is notarized and stapled first, so it opens offline once copied out of the image.
	ditto -c -k --keepParent "$app" "$work/app.zip"
	notarize "$work/app.zip"
	xcrun stapler staple "$app"
fi

ln -s /Applications "$work/stage/Applications"
mkdir -p "$out"
dmg="$out/NewsDesk-$version-mac.dmg"
rm -f "$dmg"
hdiutil create -quiet -volname "NewsDesk" -srcfolder "$work/stage" -fs HFS+ -format ULFO -ov "$dmg"

if [ -n "$identity" ]; then
	codesign --force --timestamp --sign "$identity" "$dmg"
	if [ -n "${APPLE_NOTARY_PROFILE:-}" ]; then
		notarize "$dmg"
		xcrun stapler staple "$dmg"
	fi
fi
echo "$dmg"
