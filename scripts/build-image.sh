#!/bin/sh
# Puts a program built by build-release.sh in a container image, saved in one
# file next to that program, with the file compose.yaml that starts it. The
# image holds the program unchanged. Needs Docker.
# Usage: scripts/build-image.sh PATH_TO_PLANIER VERSION DATE
set -eu
program=$(realpath "$1")
version=$2
src=$(realpath "$(dirname "$0")/../packaging/container")
out=$(dirname "$program")
image=planier:$version
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

install -m 755 "$program" "$dir/planier"
docker build --quiet --pull --platform linux/amd64 --file "$src/Dockerfile" --tag "$image" \
  --label org.opencontainers.image.title=Planier \
  --label org.opencontainers.image.version="$version" \
  --label org.opencontainers.image.created="$3T00:00:00Z" \
  --label org.opencontainers.image.source=https://github.com/MrThomish/Planier \
  --label "org.opencontainers.image.licenses=AGPL-3.0-only AND BSD-3-Clause AND MPL-2.0 AND MIT" \
  "$dir"
docker save "$image" | gzip -9n > "$out/planier-$version-image-amd64.tar.gz"
sed "s/planier:VERSION/$image/" "$src/compose.yaml" > "$out/compose.yaml"
ls -l "$out/planier-$version-image-amd64.tar.gz" "$out/compose.yaml"
