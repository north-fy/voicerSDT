#!/usr/bin/env bash
# Builds the ScreenCaptureKit audio helper.
#
# By default the helper is built universal (arm64 + x86_64) into bin/audiocap.
# Set AUDIOCAP_ARCHS to override, e.g. AUDIOCAP_ARCHS=arm64 for a faster loop.
set -euo pipefail

cd "$(dirname "$0")/../.."

ARCHS="${AUDIOCAP_ARCHS:-arm64 x86_64}"
MIN_MACOS="${AUDIOCAP_MIN_MACOS:-14.0}"
OUT="bin/audiocap"

mkdir -p bin
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

outputs=()
for arch in $ARCHS; do
  out="$tmp/audiocap-$arch"
  echo "building audiocap for $arch (macOS $MIN_MACOS)"
  swiftc \
    -O \
    -parse-as-library \
    -swift-version 5 \
    -target "$arch-apple-macos$MIN_MACOS" \
    native/audiocap/main.swift \
    -o "$out"
  outputs+=("$out")
done

if [ "${#outputs[@]}" -eq 1 ]; then
  cp "${outputs[0]}" "$OUT"
else
  lipo -create "${outputs[@]}" -output "$OUT"
fi

codesign --force --sign - "$OUT" >/dev/null 2>&1 || true
echo "built $OUT ($(lipo -archs "$OUT" 2>/dev/null || true))"
