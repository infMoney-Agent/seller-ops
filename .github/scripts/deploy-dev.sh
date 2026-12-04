#!/usr/bin/env bash
set -euo pipefail

# This remains the forced command for the existing Actions SSH key.
if [[ ! ${SSH_ORIGINAL_COMMAND:-} =~ ^deploy\ ([a-f0-9]{40})$ ]]; then
  echo 'Expected: deploy <commit SHA>' >&2
  exit 2
fi
revision=${BASH_REMATCH[1]}
umask 077
source "$HOME/.config/seller-ops-cd/dev.env"
: "${STATE_DIR:?}" "${NATIVE_RUNTIME_FILE:?}" "${NATIVE_DEPLOY_SCRIPT:?}"
: "${EXPECTED_BUSINESS_DATABASE:?}"
mkdir -p "$STATE_DIR"
# The parent owns the lock; no application, Docker daemon, or descendant inherits it.
# The native target has its own mutex, separate from the retired Docker trial.
exec flock --exclusive --wait "${LOCK_WAIT_SECONDS:-60}" --conflict-exit-code 75 --close \
  "$STATE_DIR/native-deploy.lock" "${NODE_BIN:-node}" "$NATIVE_DEPLOY_SCRIPT" \
  "$revision" "$STATE_DIR" "$NATIVE_RUNTIME_FILE" "$EXPECTED_BUSINESS_DATABASE"
