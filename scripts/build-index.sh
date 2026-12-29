#!/bin/sh
# Writes, next to the package of a version, the files that make this version a
# repository for apt: Packages describes the package, Release gives the checksum
# of Packages, and faraman.sources tells apt where to look and which key to
# trust. Release is signed afterwards, see docs/releasing.md.
# Usage: scripts/build-index.sh PATH_TO_DEB DATE PUBLIC_KEY
set -eu
key=$(realpath "$3")
deb=$(basename "$1")
cd "$(dirname "$1")"
umask 022
sum() { sha256sum < "$1" | cut -d ' ' -f 1; }

{
  dpkg-deb -f "$deb"
  echo "Filename: $deb"
  echo "Size: $(stat -c %s "$deb")"
  echo "SHA256: $(sum "$deb")"
} > Packages

# apt asks every user for a confirmation if one of the first four ever changes.
cat > Release <<END
Origin: Faraman
Label: Faraman
Suite: stable
Codename: stable
Architectures: amd64
Date: $(LC_ALL=C date -u -d "$2" '+%a, %d %b %Y %H:%M:%S UTC')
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
Architectures: amd64
Signed-By:
END
  sed 's/^$/./; s/^/ /' "$key"
} > faraman.sources
