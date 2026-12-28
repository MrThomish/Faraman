#!/bin/sh
# Builds the files of a version in dist/: the program for Linux, its SHA-256
# checksum, and the notes taken from CHANGELOG.md.
# Usage: scripts/build-release.sh [final]
# Without "final" it is a rehearsal: the program calls itself "dev" and names
# its commit, so that it can never pass for a published version.
set -eu
cd "$(dirname "$0")/.."

fail() { echo "build-release: $*" >&2; exit 1; }

# The version is the first one of the changelog, after the unreleased changes.
heading=$(grep '^## ' CHANGELOG.md | grep -Fvx '## [Unreleased]' | head -n 1)
version=$(printf '%s\n' "$heading" |
  sed -n 's/^## \[\([0-9]\{1,\}\.[0-9]\{1,\}\.[0-9]\{1,\}\)\] - [0-9]\{4\}-[0-9]\{2\}-[0-9]\{2\}$/\1/p')
[ -n "$version" ] || fail "\"$heading\" in CHANGELOG.md must look like: ## [1.2.3] - 2026-12-31"

case "${1-}" in
  final)
    waiting=$(awk '/^## / { on = ($0 == "## [Unreleased]"); next } on && NF' CHANGELOG.md)
    [ -z "$waiting" ] || fail "changes are still under Unreleased in CHANGELOG.md: move them to a version"
    ;;
  "") version=dev-$(git rev-parse --short=7 HEAD) ;;
  *) fail "unknown argument: $1" ;;
esac

file=planier-$version-linux-amd64
rm -rf dist
mkdir dist

# -trimpath and -buildvcs=false leave out the folder, the commit and the tag.
# The tag does not exist yet when the program is built: with it, nobody could
# build the same file again afterwards.
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
  -ldflags "-s -w -X main.version=$version" -o "dist/$file" ./cmd/planier
go=$(go version "dist/$file" | sed 's/.*: //')
(cd dist && sha256sum "$file" > SHA256SUMS)

if [ "$(uname -s)-$(uname -m)" = Linux-x86_64 ]; then
  said=$("dist/$file" version)
  [ "$said" = "planier $version" ] || fail "the program says \"$said\" instead of \"planier $version\""
fi

{
  awk -v heading="$heading" '$0 == heading { on = 1; next } /^## / || /^\[[^]]*\]: / { on = 0 } on' CHANGELOG.md | sed '/./,$!d'
  cat <<NOTES
### Files

- \`$file\`: the program, for Linux on a 64-bit Intel or AMD processor. Built with $go.
- \`SHA256SUMS\`: its checksum, \`$(cut -d ' ' -f 1 dist/SHA256SUMS)\`

The installation guide, \`docs/install.md\`, says how to check the program, install it, update it and go back.
NOTES
} > dist/notes.md
echo "$version" > dist/version
cat dist/SHA256SUMS
