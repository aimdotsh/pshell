#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VIVA_DIR="$(dirname "$ROOT_DIR")/viva"
VIVA_REPO="https://github.com/vivaui/viva.git"
VIVA_REF=$(sed -n 's/^  VIVA_REF: *//p' "$ROOT_DIR/.github/workflows/tests.yml" | head -1)
if [[ ! $VIVA_REF =~ ^[0-9a-f]{40}$ ]]; then
  echo "Expected a full Viva commit in .github/workflows/tests.yml." >&2
  exit 1
fi

if [ ! -e "$VIVA_DIR" ]; then
  git init --quiet "$VIVA_DIR"
  git -C "$VIVA_DIR" remote add origin "$VIVA_REPO"
fi
if [ ! -e "$VIVA_DIR/.git" ]; then
  echo "Expected a Viva Git checkout at $VIVA_DIR, the location used by go.mod." >&2
  exit 1
fi

current_ref=$(git -C "$VIVA_DIR" rev-parse --verify HEAD 2>/dev/null || true)
if [ -z "$current_ref" ]; then
  echo "Fetching Viva $VIVA_REF into $VIVA_DIR ..."
  git -C "$VIVA_DIR" fetch --depth 1 "$VIVA_REPO" "$VIVA_REF"
  git -C "$VIVA_DIR" checkout --detach FETCH_HEAD
elif [ "$current_ref" != "$VIVA_REF" ]; then
  printf 'Viva at %s is at %s. Check out the CI revision %s, then rerun bootstrap.\n' \
    "$VIVA_DIR" "$current_ref" "$VIVA_REF" >&2
  exit 1
fi

cd "$ROOT_DIR"
go test -tags vivahead ./internal/ai/agent ./internal/i18n
go test -tags vivahead -run '^$' ./internal/workbench
echo "Bootstrap complete. Run 'go test -tags vivahead ./...' to execute the full suite."
