#!/usr/bin/env bash
# Picks the Go tests the pipeline runs, so a build never runs every package
# unless go.mod or go.sum changed, but still covers what a change can break:
#   1. every package that holds a changed .go file;
#   2. GUARD_TESTS, the cheap whole-repo invariant tests, on every build.
#
# Usage: scripts/ci-tests.sh [--dry-run]
# CI_TESTS_CHANGED (newline- or space-separated paths) replaces the git diff,
# for trying the selection locally. Pull requests diff against their
# destination; branch builds test the pushed commit.
set -euo pipefail

# "package:test regex" pairs.
GUARD_TESTS=(
  "./internal/client:TestEveryGoFileHasLicenceHeader"
)

# select_packages reads changed paths on stdin and prints the packages to test,
# or "./..." when the module definition changed.
select_packages() {
  local changed
  changed=$(cat)
  if printf '%s\n' "$changed" | tr ' ' '\n' | grep -qxE 'go\.(mod|sum)'; then
    echo "./..."
    return
  fi
  printf '%s\n' "$changed" | tr ' ' '\n' | { grep -E '\.go$' || true; } | while read -r file; do
    dir=$(dirname "$file")
    if [ "$dir" = "." ]; then echo "."; else echo "./$dir"; fi
  done | sort -u | while read -r pkg; do
    if compgen -G "$pkg/*.go" >/dev/null; then echo "$pkg"; fi
  done
}

changed_files() {
  if [ -n "${CI_TESTS_CHANGED+set}" ]; then
    printf '%s\n' "$CI_TESTS_CHANGED"
    return
  fi
  local base
  if [ -n "${BITBUCKET_PR_DESTINATION_BRANCH:-}" ]; then
    git rev-parse --verify -q "origin/${BITBUCKET_PR_DESTINATION_BRANCH}" >/dev/null ||
      git fetch origin "+refs/heads/${BITBUCKET_PR_DESTINATION_BRANCH}:refs/remotes/origin/${BITBUCKET_PR_DESTINATION_BRANCH}"
    base="origin/${BITBUCKET_PR_DESTINATION_BRANCH}"
  else
    base="HEAD~1"
  fi
  git diff --name-only "${base}...HEAD"
}

main() {
  local dry_run=false
  if [ "${1:-}" = "--dry-run" ]; then dry_run=true; fi
  local pkgs
  pkgs=$(changed_files | select_packages)

  echo "Changed packages:"
  if [ -n "$pkgs" ]; then printf '%s\n' "$pkgs" | sed 's/^/  /'; else echo "  (none)"; fi
  echo "Guard tests:"
  local guard
  for guard in "${GUARD_TESTS[@]}"; do echo "  ${guard%%:*} -run ${guard#*:}"; done
  if $dry_run; then return; fi

  if [ -n "$pkgs" ]; then
    # shellcheck disable=SC2086
    timeout 300 go test $pkgs
  fi
  # Guards inside a package that already ran in full are covered.
  if [ "$pkgs" = "./..." ]; then return; fi
  for guard in "${GUARD_TESTS[@]}"; do
    if printf '%s\n' "$pkgs" | grep -qxF "${guard%%:*}"; then continue; fi
    timeout 300 go test -run "${guard#*:}" "${guard%%:*}"
  done
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then main "$@"; fi
