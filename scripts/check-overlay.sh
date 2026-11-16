#!/usr/bin/env bash
# Verifies that the running Voicer overlay is floating and excluded from capture.
#
# Start Voicer first, then:
#   ./scripts/check-overlay.sh
#
# This is an automated substitute for the manual screen-share check; it still
# needs one real call in Zoom/Meet to confirm the behaviour end to end.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TARGET="${1:-Voicer}"

output="$(swift "$ROOT/scripts/window-info.swift" "$TARGET")"
echo "$output"

if ! grep -q 'layer=3' <<<"$output"; then
  echo "voicer: expected the overlay at layer 3 (floating)" >&2
  exit 1
fi
if ! grep -q 'sharing=0' <<<"$output"; then
  echo "voicer: expected sharing=0 (excluded from screen capture)" >&2
  exit 1
fi
if ! grep -q 'Width = 380' <<<"$output"; then
  echo "voicer: warning: overlay width is not 380; layout may have changed" >&2
fi

echo "voicer: overlay is floating and excluded from screen capture"
