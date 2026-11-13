#!/usr/bin/env bash
# Tests for scripts/ci-tests.sh: bash scripts/ci-tests_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=scripts/ci-tests.sh disable=SC1091
source "$here/ci-tests.sh"

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir -p "$work/internal/a" "$work/internal/b" "$work/docs"
touch "$work/main.go" "$work/internal/a/a.go" "$work/internal/b/b_test.go"
cd "$work"

failures=0
check() {
  local name=$1 input=$2 want=$3 got
  got=$(printf '%s' "$input" | select_packages | tr '\n' ' ')
  if [ "$got" = "$want" ]; then
    echo "ok   $name"
  else
    echo "FAIL $name: got '$got', want '$want'"
    failures=$((failures + 1))
  fi
}

check "changed files map to their packages, deduplicated" \
  $'internal/a/a.go\ninternal/a/a_test.go\ninternal/b/b_test.go\nmain.go' \
  ". ./internal/a ./internal/b "
check "non-Go files select nothing" $'README.md\ndocs/x.md' ""
check "a removed package is skipped" $'internal/gone/gone.go' ""
check "go.mod selects every package" $'internal/a/a.go\ngo.mod' "./... "
check "go.sum selects every package" "go.sum" "./... "
check "space-separated input works" "internal/a/a.go internal/b/b_test.go" "./internal/a ./internal/b "

for guard in "${GUARD_TESTS[@]}"; do
  pkg=${guard%%:*}
  if compgen -G "$here/../$pkg/*_test.go" >/dev/null; then
    echo "ok   guard $pkg has tests"
  else
    echo "FAIL guard $pkg has no test files"
    failures=$((failures + 1))
  fi
done

if [ "$failures" -ne 0 ]; then exit 1; fi
