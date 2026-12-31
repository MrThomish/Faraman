#!/bin/sh
# Writes, next to the packages of a version, the files that make this version a
# repository for apt: Packages describes each package, Release gives the checksum
# of Packages, and faraman.sources tells apt where to look and which key to
# trust. Release is signed afterwards, see docs/releasing.md.
# Usage: scripts/build-index.sh DATE PUBLIC_KEY PACKAGE...
# The packages are those of one version, one for each processor, in one folder.
set -eu
date=$1
key=$(realpath "$2")
shift 2
cd "$(dirname "$1")"
umask 022
sum() { sha256sum < "$1" | cut -d ' ' -f 1; }

for path in "$@"; do
  deb=$(basename "$path")
  dpkg-deb -f "$deb"
  echo "Filename: $deb"
  echo "Size: $(stat -c %s "$deb")"
  echo "SHA256: $(sum "$deb")"
  echo
done > Packages

# apt asks every user for a confirmation if one of the first four ever changes.
cat > Release <<END
Origin: Faraman
Label: Faraman
Suite: stable
Codename: stable
Architectures: amd64 arm64
Date: $(LC_ALL=C date -u -d "$date" '+%a, %d %b %Y %H:%M:%S UTC')
Description: Faraman $(dpkg-deb -f "$deb" Version)
SHA256:
 $(sum Packages) $(stat -c %s Packages) Packages
END

# GitHub sends this address to the files of the last published version. In the
# key, a dot stands for an empty line.
{
  cat <<END
# The versions of Faraman, from its releases on GitHub, for apt.
Types: deb
URIs: https://github.com/MrThomish/Faraman/releases/latest/download
Suites: /
Architectures: amd64 arm64
Signed-By:
END
  sed 's/^$/./; s/^/ /' "$key"
} > faraman.sources
