#!/bin/sh
# Builds the files of a version in dist/. For each processor, amd64 and arm64:
# the program for Linux, the packages and the container image that hold it. For
# both together: what apt needs to find the packages, the SHA-256 checksums, and
# the notes taken from CHANGELOG.md. Any computer builds the files of both. The
# images are left out on a machine without Docker. Nothing is signed here: see
# docs/releasing.md.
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
date=${heading##* }
# A number or a date that goes back would never be proposed as an update.
before=$(grep '^## \[[0-9]' CHANGELOG.md | sed -n 's/^## \[\([0-9.]*\)\] - \([0-9-]*\)$/\1 \2/p' | sed -n 2p)
if [ -n "$before" ]; then
  [ "$(printf '%s\n' "${before% *}" "$version" | sort -V | tail -n 1)" = "$version" ] && [ "${before% *}" != "$version" ] ||
    fail "$version in CHANGELOG.md does not come after ${before% *}"
  [ "$(date -u -d "${before#* }" +%s)" -le "$(date -u -d "$date" +%s)" ] || fail "$version in CHANGELOG.md is dated before ${before% *}"
fi
package=$version
key=packaging/faraman.asc

case "${1-}" in
  final)
    waiting=$(awk '/^## / { on = ($0 == "## [Unreleased]"); next } on && NF' CHANGELOG.md)
    [ -z "$waiting" ] || fail "changes are still under Unreleased in CHANGELOG.md: move them to a version"
    [ "$(date -u -d "$date" +%s)" -le "$(date -u +%s)" ] || fail "$date is still to come (in UTC), and apt refuses a version from the future"
    [ -f "$key" ] || fail "$key, the public key that checks the packages, is missing: see docs/releasing.md"
    ;;
  "")
    commit=$(git rev-parse --short=7 HEAD)
    version=dev-$commit
    package=$package+dev.$commit # a package needs a number: just after the last version
    ;;
  *) fail "unknown argument: $1" ;;
esac

rm -rf dist
mkdir dist

# -trimpath and -buildvcs=false leave out the folder, the commit and the tag.
# The tag does not exist yet when the program is built: with it, nobody could
# build the same file again afterwards.
for arch in amd64 arm64; do
  file=faraman-$version-linux-$arch
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X main.version=$version" -o "dist/$file" ./cmd/faraman
  # The one of this machine can say its name.
  if [ "$(go env GOHOSTOS GOHOSTARCH | tr '\n' ' ')" = "linux $arch " ]; then
    said=$("dist/$file" version)
    [ "$said" = "faraman $version" ] || fail "the program says \"$said\" instead of \"faraman $version\""
  fi
  sh scripts/build-packages.sh "dist/$file" "$package" "$date"
done
go=$(go version "dist/$file" | sed 's/.*: //')

files="faraman*"
apt=
if [ -f "$key" ]; then
  cp "$key" dist/
  sh scripts/build-index.sh "$date" "$key" "dist/faraman_${package}_amd64.deb" "dist/faraman_${package}_arm64.deb"
  files="$files Packages Release"
  apt="- \`faraman.sources\`, \`InRelease\`, \`Release\` and \`Packages\`: what \`apt\` reads to install this version and the next ones.
- \`SHA256SUMS.asc\`: the signature of \`SHA256SUMS\`. \`faraman.asc\` is the public key that checks it."
else
  echo "build-release: without $key, apt cannot read this version" >&2
fi
image=
if docker info > /dev/null 2>&1; then
  for arch in amd64 arm64; do
    echo "== container image, $arch"
    sh scripts/build-image.sh "dist/faraman-$version-linux-$arch" "$version" "$date"
  done
  files="$files compose.yaml"
  image="- \`faraman-$version-image-amd64.tar.gz\`, \`faraman-$version-image-arm64.tar.gz\` and \`compose.yaml\`: the interface alone, for Docker or Podman. See \`docs/container.md\`."
else
  echo "build-release: Docker does not answer, so there is no container image" >&2
fi
(cd dist && sha256sum $files > SHA256SUMS)
sum() { sed -n "s/  faraman-$version-linux-$1\$//p" dist/SHA256SUMS; }

{
  awk -v heading="$heading" '$0 == heading { on = 1; next } /^## / || /^\[[^]]*\]: / { on = 0 } on' CHANGELOG.md | sed '/./,$!d'
  cat <<NOTES
### Files

Those with \`amd64\` or \`x86_64\` in their name are for a 64-bit Intel or AMD processor, those with \`arm64\` or \`aarch64\` for a 64-bit ARM one, such as that of a Raspberry Pi. All are for Linux.

- \`faraman_${package}_amd64.deb\` and \`faraman_${package}_arm64.deb\`: the package for Debian and Ubuntu.
- \`faraman-$package-1.x86_64.rpm\` and \`faraman-$package-1.aarch64.rpm\`: the package for AlmaLinux and Fedora.
- \`faraman-$version-linux-amd64\` and \`faraman-$version-linux-arm64\`: the program alone, for other systems. The packages hold these very files. Built with $go.
${image:+$image
}- \`SHA256SUMS\`: their checksums. That of the program is \`$(sum amd64)\` for amd64 and \`$(sum arm64)\` for arm64.
${apt:+$apt
}- \`faraman-$version.sigstore.json\`: the proof that GitHub Actions built these files from this repository.

The installation guide, \`docs/install.md\`, says how to check a file, install it, update it and go back.
NOTES
} > dist/notes.md
echo "$version" > dist/version
cat dist/SHA256SUMS
