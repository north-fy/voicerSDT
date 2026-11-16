#!/usr/bin/env bash
# Signs a Voicer .app bundle.
#
# Uses the stable self-signed identity from scripts/signing/setup.sh when it is
# available, otherwise falls back to ad-hoc signing. Nested code (the
# ScreenCaptureKit helper) is signed before the bundle.
#
#   ./scripts/signing/sign.sh bin/voicer.app
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/signing/config.sh
. "$ROOT/scripts/signing/config.sh"

APP="${1:-}"
if [ -z "$APP" ] || [ ! -d "$APP" ]; then
  echo "usage: $0 path/to/Voicer.app" >&2
  exit 2
fi

xattr -cr "$APP"

if ! signing_identity_available; then
  echo "voicer: no stable signing identity; using ad-hoc signature"
  echo "voicer: run ./scripts/signing/setup.sh to keep Screen Recording permission across rebuilds"
  codesign --force --deep --sign - "$APP"
  codesign --verify --deep --strict "$APP"
  exit 0
fi

if [ ! -f "$VOICER_SIGN_PASSWORD_FILE" ]; then
  echo "voicer: missing keychain password file: $VOICER_SIGN_PASSWORD_FILE" >&2
  exit 1
fi

security unlock-keychain -p "$(cat "$VOICER_SIGN_PASSWORD_FILE")" "$VOICER_SIGN_KEYCHAIN"
signing_add_keychain_to_search_list

# Sign nested executables first; --deep then seals them into the app.
if [ -f "$APP/Contents/MacOS/audiocap" ]; then
  codesign --force --sign "$VOICER_SIGN_IDENTITY" "$APP/Contents/MacOS/audiocap"
fi
codesign --force --deep --sign "$VOICER_SIGN_IDENTITY" "$APP"
codesign --verify --deep --strict "$APP"

echo "voicer: signed $APP with \"$VOICER_SIGN_IDENTITY\""
