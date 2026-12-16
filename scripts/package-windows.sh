#!/bin/sh
# Builds the Windows programs (with icon and version details), portable copies
# and the installer.
#
#   scripts/package-windows.sh VERSION LDFLAGS OUT_DIR
#
# Unsigned unless WINDOWS_SIGN_COMMAND is set: a command that signs the file
# named as its last argument, for example
#   WINDOWS_SIGN_COMMAND='osslsigncode-sign.sh'   (see docs/RELEASING.md)
set -eu

version=$1 ldflags=$2 out=$3
mkdir -p "$out" && out=$(cd "$out" && pwd) # absolute: makensis resolves paths from its script's folder
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work" "$root"/cmd/newsdesk/rsrc_windows_*.syso' EXIT
version4="${version%%-*}.0" # Windows wants four plain numbers; 1.0.0-beta is 1.0.0.0 there
sign=${WINDOWS_SIGN_COMMAND:-}

# Icon, version details and manifest, linked in from .syso files next to main.go.
sed -e "s/@VERSION4@/$version4/g" -e "s/@VERSION@/$version/g" "$root/packaging/windows/winres.json.in" > "$work/winres.json"
cp "$root/packaging/windows/NewsDesk.ico" "$work/"
(cd "$work" && go -C "$root" tool go-winres make --in "$work/winres.json" --out "$root/cmd/newsdesk/rsrc" --arch amd64,arm64)

mkdir -p "$out"
for arch in amd64 arm64; do
	exe="$work/NewsDesk-$arch.exe"
	(cd "$root" && CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -ldflags "$ldflags -H windowsgui" -o "$exe" ./cmd/newsdesk)
	[ -n "$sign" ] && $sign "$exe"
	name=x64; [ $arch = arm64 ] && name=arm64
	cp "$exe" "$out/NewsDesk-$version-windows-$name-portable.exe"
done

set --
[ -n "$sign" ] && set -- "-DSIGN_COMMAND=$sign"
cp "$root/packaging/windows/installer.nsi" "$root/packaging/windows/NewsDesk.ico" "$work/"
# makensis crashes (std::bad_alloc) under the C locale.
LC_ALL=en_US.UTF-8 makensis -V2 -WX "-DVERSION=$version" "-DVERSION4=$version4" \
	"-DEXE_X64=$work/NewsDesk-amd64.exe" "-DEXE_ARM64=$work/NewsDesk-arm64.exe" \
	"-DOUTFILE=$out/NewsDesk-$version-windows-setup.exe" "$@" "$work/installer.nsi"
echo "$out/NewsDesk-$version-windows-setup.exe"
