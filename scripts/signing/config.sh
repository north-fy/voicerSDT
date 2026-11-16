#!/usr/bin/env bash
# Shared settings for Voicer's local code-signing identity.
#
# The identity lives in a dedicated keychain so it can be created without
# touching the login keychain. The keychain password is generated once and kept
# outside the repository (0600).
#
# shellcheck shell=bash

VOICER_SIGN_IDENTITY="${VOICER_SIGN_IDENTITY:-Voicer Self-Signed}"
VOICER_SIGN_KEYCHAIN="${VOICER_SIGN_KEYCHAIN:-$HOME/Library/Keychains/voicer-signing.keychain-db}"
VOICER_SIGN_PASSWORD_FILE="${VOICER_SIGN_PASSWORD_FILE:-$HOME/Library/Keychains/voicer-signing.password}"

# signing_identity_available reports whether the dedicated keychain exists and
# contains a valid code-signing identity.
signing_identity_available() {
  [ -f "$VOICER_SIGN_KEYCHAIN" ] || return 1
  security find-identity -v -p codesigning "$VOICER_SIGN_KEYCHAIN" 2>/dev/null |
    grep -Fq "\"$VOICER_SIGN_IDENTITY\""
}

# signing_add_keychain_to_search_list adds the signing keychain to the user's
# search list if it is not there yet. codesign has no --keychain flag, so the
# keychain must be discoverable.
signing_add_keychain_to_search_list() {
  local line
  local current=()
  while IFS= read -r line; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%\"}"
    line="${line#\"}"
    [ -n "$line" ] && current+=("$line")
  done < <(security list-keychains -d user)

  for line in "${current[@]}"; do
    if [ "$line" = "$VOICER_SIGN_KEYCHAIN" ]; then
      return 0
    fi
  done
  security list-keychains -d user -s "${current[@]}" "$VOICER_SIGN_KEYCHAIN"
}
