#!/usr/bin/env bash
# Tests scripts/gotool.sh with a tool that exits, prints or kills itself.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/gotool.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/probe" "$tmp/tools"
printf 'module example.test/m\n\ngo 1.26\n\ntool example.test/m/probe\n' >"$tmp/go.mod"
printf 'module example.test/m\n\ngo 1.26\n\ntool example.test/m/other\n' >"$tmp/tools/other.mod"
mkdir "$tmp/other"
cat >"$tmp/probe/main.go" <<'GO'
package main

import (
	"fmt"
	"os"
	"syscall"
)

func main() {
	switch os.Args[1] {
	case "print":
		fmt.Println(os.Args[2])
	case "fail":
		os.Exit(3)
	case "killed":
		_ = syscall.Kill(syscall.Getpid(), syscall.SIGKILL)
		select {}
	}
}
GO
cp "$tmp/probe/main.go" "$tmp/other/main.go"
cd "$tmp"

expect() { # expect STATUS ARGS...
  local want="$1" got=0
  shift
  "$script" "$@" >out 2>err || got=$?
  [ "$got" = "$want" ] || { echo "gotool_test: '$*' exited $got, want $want" >&2; cat err >&2; exit 1; }
}
expect 0 probe print "two words"
[ "$(cat out)" = "two words" ] || { echo "gotool_test: arguments changed: $(cat out)" >&2; exit 1; }
expect 3 probe fail
expect 137 probe killed
expect 0 -modfile=tools/other.mod other print x
expect 137 -modfile=tools/other.mod other killed
got=0
"$script" no-such-tool >/dev/null 2>&1 || got=$?
[ "$got" != 0 ] || { echo "gotool_test: an unknown tool passed" >&2; exit 1; }

# Every check has to go through the helper.
root="$(dirname "$script")/.."
if grep -nE '(^|[^`])(go|\$\(GO\)) tool (-modfile=[^ ]+ )?[a-z]' "$root/Makefile" "$root"/scripts/*.sh "$root/bitbucket-pipelines.yml" |
  grep -vE 'scripts/gotool(_test)?\.sh:|^[^:]*:[0-9]+:[[:space:]]*#'; then
  echo "gotool_test: call scripts/gotool.sh, not go tool" >&2
  exit 1
fi
echo "gotool: ok"
