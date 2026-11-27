#!/usr/bin/env bash
# Publishes the source of this release to the public repository
# github.com/ohauthcat/terraform-provider-ohauthcat as one release commit on
# top of its previous main, tagged v<version>. GoReleaser then attaches the
# signed release assets to that tag, and the Terraform Registry reads docs/
# from it. Only the files `git archive` exports leave this repository (see
# .gitattributes): no history, no agent or tracking files, no CI config. The
# exported tree must `go build ./...` on its own.
#
# Usage: scripts/publish-mirror.sh <version>   (default: BITBUCKET_TAG without v)
# Credentials: MIRROR_GITHUB_TOKEN (Contents read and write on the public
# repository), from the environment only, sent as an HTTP header to git and
# removed from the environment before anything else runs.
# DRY_RUN=1 builds the commit locally, prints its files and skips every push;
# with PUBLISH_REMOTE it also reads that remote (tests use a local bare repo).
set -euo pipefail
set +x
version="${1:-${BITBUCKET_TAG:-}}"
version="${version#v}"
root="$(cd "$(dirname "$0")/.." && pwd)"
repo="ohauthcat/terraform-provider-ohauthcat"
tag="v$version"
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "version must be MAJOR.MINOR.PATCH[-pre], got: ${version:-nothing}" >&2
  exit 2
fi
for f in LICENSE THIRD_PARTY_LICENSES README.md go.mod go.sum terraform-registry-manifest.json .goreleaser.yml; do
  [ -f "$root/$f" ] || { echo "$f is missing" >&2; exit 1; }
done
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
remote="${PUBLISH_REMOTE:-https://github.com/$repo.git}"
gitauth=()
if [ -z "${PUBLISH_REMOTE:-}" ] && [ "${DRY_RUN:-0}" != 1 ]; then
  [ -n "${MIRROR_GITHUB_TOKEN:-}" ] || { echo "missing MIRROR_GITHUB_TOKEN: see RELEASING.md" >&2; exit 1; }
  basic="$(printf 'x-access-token:%s' "$MIRROR_GITHUB_TOKEN" | base64 | tr -d '\n')"
  gitauth=(-c "http.https://github.com/.extraHeader=Authorization: Basic $basic")
fi
# From here the token reaches only the git calls, as the header above. The
# exported tree's build, and every other child process, never sees it.
unset MIRROR_GITHUB_TOKEN
if [ "${DRY_RUN:-0}" = 1 ] && [ -z "${PUBLISH_REMOTE:-}" ]; then
  git init -q -b main "$work/mirror"
  parent="none (offline dry run)"
else
  heads="$(git ${gitauth[@]+"${gitauth[@]}"} ls-remote --heads "$remote" main 2>/dev/null)" ||
    { echo "cannot reach $remote (does it exist?)" >&2; exit 1; }
  existing="$(git ${gitauth[@]+"${gitauth[@]}"} ls-remote --tags "$remote" "refs/tags/$tag" 2>/dev/null)" ||
    { echo "cannot list tags on $remote" >&2; exit 1; }
  [ -z "$existing" ] || { echo "$remote already has $tag; versions are never re-published" >&2; exit 1; }
  if [ -z "$heads" ]; then
    git init -q -b main "$work/mirror"
    parent="none (first release: root commit on a new main)"
  else
    git ${gitauth[@]+"${gitauth[@]}"} clone -q --depth 1 --no-tags --branch main "$remote" "$work/mirror" 2>/dev/null ||
      { echo "cannot clone main from $remote" >&2; exit 1; }
    parent="$(git -C "$work/mirror" rev-parse HEAD)"
  fi
fi
cd "$work/mirror"
git rm -q -r --ignore-unmatch . >/dev/null
git -C "$root" archive --format=tar HEAD | tar -x -C "$work/mirror"
# README sections between private:start and private:end markers point at
# private repositories and files; strip them from the public copy.
starts="$(grep -c '^<!-- private:start' README.md || true)"
ends="$(grep -c '^<!-- private:end -->' README.md || true)"
[ "$starts" = "$ends" ] || { echo "README.md: unbalanced private markers" >&2; exit 1; }
sed -i.orig '/^<!-- private:start/,/^<!-- private:end -->/d' README.md && rm -f README.md.orig
if grep -nE '\]\(\.\./|AGENTS\.md|RELEASING\.md|TASKS\.md|PLAN\.md|CLAUDE\.md|bitbucket\.org' README.md; then
  echo "README.md: the public README names files or repositories that are not published" >&2
  exit 1
fi
GOFLAGS=-mod=readonly go build ./... || { echo "the exported tree does not build" >&2; exit 1; }
git add -A
id=(-c user.name="OhAuthCat Release" -c user.email="releases@ohauthcat.com")
git "${id[@]}" commit -q --allow-empty -m "release $version"
git "${id[@]}" tag -a "$tag" -m "terraform-provider-ohauthcat $version"
if [ "${DRY_RUN:-0}" = 1 ]; then
  echo "dry run: $remote main, parent $parent; release commit, tag $tag, builds and would contain:"
  git ls-files
  exit 0
fi
# Never forced and atomic: a moved main or an existing tag fails the whole push.
git ${gitauth[@]+"${gitauth[@]}"} push -q --atomic "$remote" HEAD:refs/heads/main "refs/tags/$tag"
echo "published $remote at $tag (parent $parent)"
