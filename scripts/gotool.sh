#!/usr/bin/env bash
# Runs a tool declared in go.mod: scripts/gotool.sh [-modfile=FILE] NAME ARGS...
#
# `go tool NAME` exits 0 when the tool is killed by a signal (out of memory):
# cmd/go passes the exit code -1 to SetExitStatus, which keeps the larger
# value, 0. A killed vulnerability scan then counts as passed. Running the
# built binary directly keeps the real exit status.
set -euo pipefail

mod=()
case "${1-}" in -modfile=*) mod=("$1"); shift ;; esac
name="${1:?usage: scripts/gotool.sh [-modfile=FILE] NAME ARGS...}"
shift
bin="$("${GO:-go}" tool ${mod[@]+"${mod[@]}"} -n "$name")"
[ -x "$bin" ] || { echo "gotool: no binary for $name" >&2; exit 1; }
exec "$bin" "$@"
