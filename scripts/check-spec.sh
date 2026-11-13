#!/usr/bin/env bash
# Local only: checks that spec/openapi-v1.yaml matches the commit named in
# spec/PINNED_FROM and that the pin is current with ohauthcat-core dev.
set -euo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/.." && pwd)
CORE=${1:-"$ROOT/../ohauthcat-core"}
read -r REPO SHA FILE < "$ROOT/spec/PINNED_FROM"
if [[ "$REPO" != "ohauthcat-core" || "$FILE" != "api/openapi-v1.yaml" || ! "$SHA" =~ ^[0-9a-f]{40}$ ]]; then
  echo "spec/PINNED_FROM is malformed" >&2
  exit 1
fi
DEV_SHA=$(git -C "$CORE" rev-parse --verify 'dev^{commit}')
if ! git -C "$CORE" merge-base --is-ancestor "$SHA" "$DEV_SHA"; then
  echo "pinned commit is not on core dev" >&2
  exit 1
fi
if ! git -C "$CORE" show "$SHA:$FILE" | cmp -s - "$ROOT/spec/openapi-v1.yaml"; then
  echo "spec differs from its pinned commit" >&2
  exit 1
fi
if ! git -C "$CORE" show "$DEV_SHA:$FILE" | cmp -s - "$ROOT/spec/openapi-v1.yaml"; then
  echo "spec pin is stale against core dev ($DEV_SHA)" >&2
  exit 1
fi
echo "spec pin matches core dev"
