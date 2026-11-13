#!/usr/bin/env bash
# Publishes a release (the manual Bitbucket step on a v* tag; RELEASING.md):
# imports the OhAuthCat release key into a throwaway keyring, pushes the tagged
# source to github.com/ohauthcat/terraform-provider-ohauthcat
# (scripts/publish-mirror.sh) and runs GoReleaser, which builds, signs the
# SHA256SUMS and creates the GitHub Release the Terraform Registry and the
# OpenTofu registry read.
#
# Secured variables (shared with the SDK releases): MIRROR_GITHUB_TOKEN,
# MAVEN_GPG_KEY (ASCII-armored secret key), MAVEN_GPG_PASSPHRASE. None is
# ever printed. The signing fingerprint is read from the imported key.
set -euo pipefail
set +x
for v in MIRROR_GITHUB_TOKEN MAVEN_GPG_KEY MAVEN_GPG_PASSPHRASE; do
  [ -n "${!v:-}" ] || { echo "missing $v: see RELEASING.md" >&2; exit 1; }
done
version="${1:-${BITBUCKET_TAG:-}}"
version="${version#v}"
root="$(cd "$(dirname "$0")/.." && pwd)"
export GNUPGHOME
GNUPGHOME="$(mktemp -d)"
chmod 700 "$GNUPGHOME"
cleanup() { gpgconf --kill gpg-agent >/dev/null 2>&1 || true; rm -rf "$GNUPGHOME"; }
trap cleanup EXIT
# Preset the passphrase in the agent so GoReleaser's `gpg --batch --detach-sign`
# signs without a prompt.
printf 'allow-preset-passphrase\n' > "$GNUPGHOME/gpg-agent.conf"
printf '%s\n' "$MAVEN_GPG_KEY" |
  gpg --batch --quiet --pinentry-mode loopback --passphrase-fd 3 --import 3<<<"$MAVEN_GPG_PASSPHRASE"
gpg-connect-agent reloadagent /bye >/dev/null
# The primary key's fingerprint (exactly one secret key must be imported).
fprs="$(gpg --batch --with-colons --list-secret-keys | awk -F: '$1=="sec"{p=1;next} p&&$1=="fpr"{print $10;p=0}')"
[ "$(printf '%s\n' "$fprs" | grep -c .)" = 1 ] || { echo "MAVEN_GPG_KEY must hold exactly one secret key" >&2; exit 1; }
export GPG_FINGERPRINT="$fprs"
preset="$(gpgconf --list-dirs libexecdir)/gpg-preset-passphrase"
while IFS=: read -r kind _ _ _ _ _ _ _ _ grip _; do
  [ "$kind" = grp ] || continue
  printf '%s' "$MAVEN_GPG_PASSPHRASE" | "$preset" --preset "$grip"
done < <(gpg --batch --with-colons --with-keygrip --list-secret-keys "$GPG_FINGERPRINT")
cd "$root"
bash scripts/publish-mirror.sh "$version"
GITHUB_TOKEN="$MIRROR_GITHUB_TOKEN" go tool -modfile=tools/goreleaser.mod goreleaser release --clean
