#!/bin/sh
# Build wmux-notifier.app (notifier/): a universal (arm64, x86_64) helper that posts macOS notifications as wmux.
# It is signed ad hoc; macOS allows its notifications once the user does, as long as the app is not in a temporary
# folder (Homebrew installs it in libexec). scripts/release.sh puts it in each release archive.
#
#   scripts/build-notifier.sh OUT_DIR [VERSION]   ->  OUT_DIR/wmux-notifier.app
set -eu
out=${1:?usage: scripts/build-notifier.sh OUT_DIR [VERSION]}
version=${2:-0.0.0}
root=$(cd "$(dirname "$0")/.." && pwd)
app="$out/wmux-notifier.app"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
for arch in arm64 x86_64; do
  xcrun swiftc -O -swift-version 5 -target "$arch-apple-macos13.0" "$root/notifier/main.swift" -o "$work/wmux-notifier-$arch"
done
lipo -create "$work/wmux-notifier-arm64" "$work/wmux-notifier-x86_64" -output "$app/Contents/MacOS/wmux-notifier"
sed "s/__VERSION__/$version/g" "$root/notifier/Info.plist" > "$app/Contents/Info.plist"
printf 'APPL????' > "$app/Contents/PkgInfo"
cp "$root/notifier/AppIcon.icns" "$app/Contents/Resources/AppIcon.icns"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
