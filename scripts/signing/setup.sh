#!/usr/bin/env bash
# Creates a self-signed code-signing identity for Voicer.
#
# Why: ad-hoc signatures change on every rebuild, so macOS treats each build as a
# new app and asks for Screen Recording again. A certificate-backed signature
# keeps the designated requirement stable across rebuilds.
#
# The identity is stored in a dedicated keychain; the generated keychain password
# is kept in a 0600 file outside the repository. Re-running the script is safe.
#
#   ./scripts/signing/setup.sh
#
# Override with:
#   VOICER_SIGN_IDENTITY, VOICER_SIGN_KEYCHAIN, VOICER_SIGN_PASSWORD_FILE
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
# shellcheck source=scripts/signing/config.sh
. "$ROOT/scripts/signing/config.sh"

if signing_identity_available; then
  signing_add_keychain_to_search_list
  echo "voicer: signing identity already available: $VOICER_SIGN_IDENTITY"
  exit 0
fi

if [ -e "$VOICER_SIGN_KEYCHAIN" ]; then
  echo "voicer: $VOICER_SIGN_KEYCHAIN exists but has no identity $VOICER_SIGN_IDENTITY" >&2
  echo "Remove it and re-run this script:" >&2
  echo "  security delete-keychain \"$VOICER_SIGN_KEYCHAIN\"" >&2
  exit 1
fi

mkdir -p "$(dirname "$VOICER_SIGN_KEYCHAIN")" "$(dirname "$VOICER_SIGN_PASSWORD_FILE")"
umask 077
PASSWORD="$(openssl rand -hex 24)"
printf '%s' "$PASSWORD" >"$VOICER_SIGN_PASSWORD_FILE"
chmod 600 "$VOICER_SIGN_PASSWORD_FILE"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/voicer-signing.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

echo "voicer: creating self-signed code-signing identity: $VOICER_SIGN_IDENTITY"
security create-keychain -p "$PASSWORD" "$VOICER_SIGN_KEYCHAIN"
security set-keychain-settings -lut 21600 "$VOICER_SIGN_KEYCHAIN"
security unlock-keychain -p "$PASSWORD" "$VOICER_SIGN_KEYCHAIN"

openssl req -x509 -newkey rsa:2048 -sha256 -days 3650 -nodes \
  -keyout "$tmp/key.pem" \
  -out "$tmp/cert.pem" \
  -subj "/CN=$VOICER_SIGN_IDENTITY" \
  -addext "keyUsage=critical,digitalSignature" \
  -addext "extendedKeyUsage=critical,codeSigning" \
  -addext "basicConstraints=critical,CA:false" >/dev/null 2>&1

P12_PASSWORD="$(openssl rand -hex 16)"
openssl pkcs12 -export \
  -inkey "$tmp/key.pem" \
  -in "$tmp/cert.pem" \
  -name "$VOICER_SIGN_IDENTITY" \
  -out "$tmp/cert.p12" \
  -passout "pass:$P12_PASSWORD" >/dev/null 2>&1

security import "$tmp/cert.p12" \
  -k "$VOICER_SIGN_KEYCHAIN" \
  -P "$P12_PASSWORD" \
  -T /usr/bin/codesign \
  -T /usr/bin/security >/dev/null
security set-key-partition-list \
  -S apple-tool:,apple: \
  -s -k "$PASSWORD" \
  "$VOICER_SIGN_KEYCHAIN" >/dev/null 2>&1

# Trust the certificate for code signing in the user's trust domain. Without
# this, codesign can import the key but refuses to treat it as an identity.
security add-trusted-cert \
  -r trustRoot \
  -p codeSign \
  -k "$VOICER_SIGN_KEYCHAIN" \
  "$tmp/cert.pem"

signing_add_keychain_to_search_list

if ! signing_identity_available; then
  echo "voicer: identity was not created; inspect the keychain with:" >&2
  echo "  security find-identity -v -p codesigning \"$VOICER_SIGN_KEYCHAIN\"" >&2
  exit 1
fi

echo "voicer: signing identity ready: $VOICER_SIGN_IDENTITY"
echo "voicer: keychain: $VOICER_SIGN_KEYCHAIN"
echo "voicer: password file: $VOICER_SIGN_PASSWORD_FILE"
echo "voicer: re-grant Screen Recording once after switching from ad-hoc signing."
