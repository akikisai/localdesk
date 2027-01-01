#!/bin/bash
# Mac 用と Windows 用のアプリを dist/ に作る。
set -euo pipefail
cd "$(dirname "$0")/.."
go() { mise exec go@1.27.3 -- go "$@"; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# 版を入れない組み立ては開発用で、更新を確認しない。
ver="-X localdesk/internal/update.Version=${VERSION:-}"
mkdir -p dist

app="$work/LocalDesk.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$work/icon.iconset"
for a in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$a go build -trimpath -ldflags "-s -w $ver" -o "$work/s-$a" ./cmd/localdesk &
done
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui $ver" -o "$work/LocalDesk.exe" ./cmd/localdesk &
swiftc -O -target arm64-apple-macos12 -o "$work/w-arm64" packaging/mac/main.swift &
swiftc -O -target x86_64-apple-macos12 -o "$work/w-amd64" packaging/mac/main.swift &
for p in $(jobs -p); do wait "$p"; done

lipo -create "$work/s-arm64" "$work/s-amd64" -output "$app/Contents/MacOS/localdesk"
lipo -create "$work/w-arm64" "$work/w-amd64" -output "$app/Contents/MacOS/window"
for s in 16 32 128 256 512; do
  sips -Z $s assets/icon.png --out "$work/icon.iconset/icon_${s}x${s}.png" >/dev/null
  sips -Z $((s * 2)) assets/icon.png --out "$work/icon.iconset/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$work/icon.iconset" -o "$app/Contents/Resources/icon.icns"
cp packaging/mac/Info.plist "$app/Contents/Info.plist"
plutil -replace CFBundleShortVersionString -string "${VERSION:-0.0.0}" "$app/Contents/Info.plist"
codesign --force --sign - "$app/Contents/MacOS/localdesk"
codesign --force --sign - "$app"

rm -f dist/LocalDesk-mac.zip dist/LocalDesk-windows.zip
rm -rf "dist/LocalDesk.app"
ditto -c -k --keepParent "$app" dist/LocalDesk-mac.zip
ditto "$app" "dist/LocalDesk.app"
# Windows の展開で文字化けしないよう、ファイル名は英字にする。
zip -q -j -X dist/LocalDesk-windows.zip "$work/LocalDesk.exe"
ls -lh dist
