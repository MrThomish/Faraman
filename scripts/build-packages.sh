#!/bin/sh
# Puts a program built by build-release.sh in a .deb and in a .rpm, in the
# folder of that program. Both hold the same files, and the program unchanged.
# Needs dpkg-deb and rpmbuild, from the packages "dpkg" and "rpm" of Debian and
# Ubuntu. Installs nothing.
# Usage: scripts/build-packages.sh PATH_TO_PLANIER VERSION DATE
set -eu
program=$(realpath "$1")
version=$2
src=$(realpath "$(dirname "$0")/..")
out=$(dirname "$program")
for tool in dpkg-deb rpmbuild; do
  command -v $tool > /dev/null || { echo "build-packages: $tool is missing. On Debian or Ubuntu: apt install dpkg rpm" >&2; exit 1; }
done
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
umask 022

# The same files give the same packages, whoever builds them and when.
SOURCE_DATE_EPOCH=$(date -u -d "$3" +%s)
export SOURCE_DATE_EPOCH

root=$dir/root
cd "$src"
install -D -m 755 "$program" "$root/usr/bin/planier"
for unit in planier.service planier-agent.service; do
  install -d "$root/usr/lib/systemd/system"
  sed 's|/usr/local/bin/planier|/usr/bin/planier|' "packaging/$unit" > "$root/usr/lib/systemd/system/$unit"
done
install -D -m 644 packaging/sysusers.conf "$root/usr/lib/sysusers.d/planier.conf"
install -D -m 644 -t "$root/usr/share/planier" packaging/planier.json packaging/agent-dhcp.json packaging/agent-vpn.json
install -D -m 644 -t "$root/usr/share/doc/planier" docs/install.md docs/privacy.md CHANGELOG.md
# The licences, in the layout of Debian: a space before each line, a dot on the
# empty ones. That of Go is the block of code of THIRD-PARTY.md.
awk '/^```/ { on = !on; next } on' THIRD-PARTY.md > "$dir/bsd"
awk -v dir="$dir" '
  function put(file, line) { while ((getline line < file) > 0) print (line == "" ? " ." : " " line) }
  $0 == "@LICENSE@" { put("LICENSE"); next }
  $0 == "@BSD@" { put(dir "/bsd"); next }
  { print }' packaging/deb/copyright > "$dir/copyright"
install -m 644 "$dir/copyright" "$root/usr/share/doc/planier/"
install -D -m 644 -t "$root/etc/systemd" packaging/journald@planier.conf
install -d -m 750 "$root/etc/planier"
install -d -m 700 "$root/var/lib/planier"

echo "== .deb"
mkdir "$dir/deb"
cp -a "$root" "$dir/deb/planier"
mkdir "$dir/deb/planier/DEBIAN"
size=$(find "$root" -type f -printf '%s\n' | awk '{ n += $1 } END { print int(n / 1024) + 1 }')
sed "s/@VERSION@/$version/; s/@SIZE@/$size/" packaging/deb/control > "$dir/deb/planier/DEBIAN/control"
echo /etc/systemd/journald@planier.conf > "$dir/deb/planier/DEBIAN/conffiles"
install -m 755 -t "$dir/deb/planier/DEBIAN" packaging/deb/postinst packaging/deb/prerm packaging/deb/postrm
(cd "$dir/deb/planier" && find . -type f ! -path './DEBIAN/*' -printf '%P\n' | LC_ALL=C sort | xargs md5sum) > "$dir/md5sums"
install -m 644 "$dir/md5sums" "$dir/deb/planier/DEBIAN/"
find "$dir/deb" "$root" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +
# xz, because Ubuntu would choose a compression that older systems cannot read.
dpkg-deb --root-owner-group -Zxz --build "$dir/deb/planier" "$out/planier_${version}_amd64.deb"

echo "== .rpm"
sed "/@SYSUSERS@/ { r packaging/sysusers.conf
d; }" packaging/planier.spec > "$dir/planier.spec"
rpmbuild --quiet -bb --target x86_64-linux \
  --define "_topdir $dir/rpm" --define "prepared $root" --define "number $version" \
  --define "_buildhost planier" --define "use_source_date_epoch_as_buildtime 1" \
  --define "_binary_payload w6.xzdio" --define "_binary_filedigest_algorithm 8" \
  --define "_rpmformat 4" --define "_rpmfilename planier-$version-1.x86_64.rpm" --define "_rpmdir $out" "$dir/planier.spec"

# Neither tool may change the program.
sum=$(sha256sum < "$program" | cut -d ' ' -f 1)
[ "$(dpkg-deb --fsys-tarfile "$out/planier_${version}_amd64.deb" | tar -xO ./usr/bin/planier | sha256sum | cut -d ' ' -f 1)" = "$sum" ]
rpm -qp --qf '[%{FILENAMES} %{FILEDIGESTS}\n]' "$out/planier-$version-1.x86_64.rpm" | grep -Fqx "/usr/bin/planier $sum"
