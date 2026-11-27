#!/usr/bin/env bash
# Tests for scripts/publish-mirror.sh that need no network: the mirror token
# must never reach the build of the exported tree. A stub `go` on PATH records
# its environment; the remote is a local bare repository.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/go" <<'STUB'
#!/usr/bin/env bash
env > "$GO_ENV_LOG"
STUB
chmod +x "$tmp/bin/go"
git init -q --bare "$tmp/remote.git"
fail=0

# The token is set in the caller's environment and must be gone for go.
out="$(MIRROR_GITHUB_TOKEN=test-token-value GO_ENV_LOG="$tmp/go.env" PATH="$tmp/bin:$PATH" \
  PUBLISH_REMOTE="$tmp/remote.git" DRY_RUN=1 bash "$root/scripts/publish-mirror.sh" 9.9.9 2>&1)" ||
  { echo "FAIL: dry run exited non-zero: $out"; fail=1; }
if [ ! -f "$tmp/go.env" ]; then
  echo "FAIL: go build did not run"; fail=1
elif grep -q 'test-token-value\|^MIRROR_GITHUB_TOKEN=' "$tmp/go.env"; then
  echo "FAIL: MIRROR_GITHUB_TOKEN reached go build"; fail=1
else
  echo "ok: go build runs without MIRROR_GITHUB_TOKEN"
fi
case "$out" in *"would contain:"*) echo "ok: dry run lists the release files" ;; *) echo "FAIL: dry run output: $out"; fail=1 ;; esac

# A bad version is refused before anything runs.
rm -f "$tmp/go.env"
if GO_ENV_LOG="$tmp/go.env" PATH="$tmp/bin:$PATH" DRY_RUN=1 bash "$root/scripts/publish-mirror.sh" not-a-version >/dev/null 2>&1; then
  echo "FAIL: bad version accepted"; fail=1
elif [ -f "$tmp/go.env" ]; then
  echo "FAIL: go ran for a bad version"; fail=1
else
  echo "ok: bad version refused"
fi

# Without DRY_RUN and without PUBLISH_REMOTE, a missing token is an error.
if env -u MIRROR_GITHUB_TOKEN GO_ENV_LOG="$tmp/go.env" PATH="$tmp/bin:$PATH" bash "$root/scripts/publish-mirror.sh" 9.9.9 >/dev/null 2>&1; then
  echo "FAIL: publish without a token was accepted"; fail=1
else
  echo "ok: publish without a token is refused"
fi
exit "$fail"
