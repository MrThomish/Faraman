#!/bin/sh
# Puts a program built by build-release.sh in a container image, saved in one
# file next to that program, with the file compose.yaml that starts it. The
# image holds the program unchanged, and is for its processor, whatever that of
# this machine: nothing runs while it is built. Needs Go and Docker.
# Usage: scripts/build-image.sh PATH_TO_FARAMAN VERSION DATE
set -eu
program=$(realpath "$1")
version=$2
src=$(realpath "$(dirname "$0")/../packaging/container")
out=$(dirname "$program")
image=faraman:$version
arch=$(go version -m "$program" | sed -n 's/^\tbuild\tGOARCH=//p')
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

install -m 755 "$program" "$dir/faraman"
docker build --quiet --pull --platform "linux/$arch" --file "$src/Dockerfile" --tag "$image" \
  --label org.opencontainers.image.title=Faraman \
  --label org.opencontainers.image.version="$version" \
  --label org.opencontainers.image.created="$3T00:00:00Z" \
  --label org.opencontainers.image.source=https://github.com/MrThomish/Faraman \
  --label "org.opencontainers.image.licenses=AGPL-3.0-only AND BSD-3-Clause AND MPL-2.0 AND MIT" \
  "$dir"
docker save "$image" | gzip -9n > "$out/faraman-$version-image-$arch.tar.gz"
sed "s/faraman:VERSION/$image/" "$src/compose.yaml" > "$out/compose.yaml"
ls -l "$out/faraman-$version-image-$arch.tar.gz" "$out/compose.yaml"
