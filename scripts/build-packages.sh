#!/bin/sh
# Puts a program built by build-release.sh in a .deb and in a .rpm, in the
# folder of that program. Both hold the same files but for the user of chrony and
# the socket for AIDE, and the program unchanged. They are for the processor of this program, whatever
# that of this machine.
# Needs Go, then dpkg-deb and rpmbuild, from the packages "dpkg" and "rpm" of
# Debian and Ubuntu. Installs nothing.
# Usage: scripts/build-packages.sh PATH_TO_FARAMAN VERSION DATE
set -eu
program=$(realpath "$1")
version=$2
src=$(realpath "$(dirname "$0")/..")
out=$(dirname "$program")
for tool in dpkg-deb rpmbuild; do
  command -v $tool > /dev/null || { echo "build-packages: $tool is missing. On Debian or Ubuntu: apt install dpkg rpm" >&2; exit 1; }
done
# The program itself says for which processor it was built. Debian and Red Hat
# each have their own names.
deb=$(go version -m "$program" | sed -n 's/^\tbuild\tGOARCH=//p')
case "$deb" in
  amd64) rpm=x86_64 ;;
  arm64) rpm=aarch64 ;;
  *) echo "build-packages: no package for the processor \"$deb\"" >&2; exit 1 ;;
esac
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
umask 022

# The same files give the same packages, whoever builds them and when.
SOURCE_DATE_EPOCH=$(date -u -d "$3" +%s)
export SOURCE_DATE_EPOCH

root=$dir/root
cd "$src"
install -D -m 755 "$program" "$root/usr/bin/faraman"
for unit in faraman.service faraman-agent.service; do
  install -d "$root/usr/lib/systemd/system"
  sed 's|/usr/local/bin/faraman|/usr/bin/faraman|' "packaging/$unit" > "$root/usr/lib/systemd/system/$unit"
done
# The sockets for AIDE, chrony and WireGuard. Nothing opens them before someone
# asks.
install -m 644 -t "$root/usr/lib/systemd/system" packaging/faraman-aide* packaging/faraman-chrony* packaging/faraman-wireguard*
install -D -m 644 packaging/sysusers.conf "$root/usr/lib/sysusers.d/faraman.conf"
install -D -m 644 -t "$root/usr/share/faraman" packaging/faraman.json packaging/agent-*.json packaging/agent-*.conf
install -D -m 644 -t "$root/usr/share/doc/faraman" docs/install.md docs/privacy.md CHANGELOG.md
# The licences, in the layout of Debian: a space before each line, a dot on the
# empty ones. Those of Go are the two blocks of code of THIRD-PARTY.md.
awk -v dir="$dir" '/^```/ { if (on = !on) n++; next } on { print > (dir (n == 1 ? "/bsd" : "/mit")) }' THIRD-PARTY.md
awk -v dir="$dir" '
  function put(file, line) { while ((getline line < file) > 0) print (line == "" ? " ." : " " line) }
  $0 == "@LICENSE@" { put("LICENSE"); next }
  $0 == "@BSD@" { put(dir "/bsd"); next }
  $0 == "@MIT@" { put(dir "/mit"); next }
  { print }' packaging/deb/copyright > "$dir/copyright"
install -m 644 "$dir/copyright" "$root/usr/share/doc/faraman/"
install -D -m 644 -t "$root/etc/systemd" packaging/journald@faraman.conf
install -d -m 750 "$root/etc/faraman"
install -d -m 700 "$root/var/lib/faraman"

echo "== .deb"
mkdir "$dir/deb"
cp -a "$root" "$dir/deb/faraman"
mkdir "$dir/deb/faraman/DEBIAN"
size=$(find "$root" -type f -printf '%s\n' | awk '{ n += $1 } END { print int(n / 1024) + 1 }')
sed "s/@VERSION@/$version/; s/@ARCH@/$deb/; s/@SIZE@/$size/" packaging/deb/control > "$dir/deb/faraman/DEBIAN/control"
echo /etc/systemd/journald@faraman.conf > "$dir/deb/faraman/DEBIAN/conffiles"
install -m 755 -t "$dir/deb/faraman/DEBIAN" packaging/deb/postinst packaging/deb/prerm packaging/deb/postrm
(cd "$dir/deb/faraman" && find . -type f ! -path './DEBIAN/*' -printf '%P\n' | LC_ALL=C sort | xargs md5sum) > "$dir/md5sums"
install -m 644 "$dir/md5sums" "$dir/deb/faraman/DEBIAN/"
find "$dir/deb" "$root" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +
# xz, because Ubuntu would choose a compression that older systems cannot read.
dpkg-deb --root-owner-group -Zxz --build "$dir/deb/faraman" "$out/faraman_${version}_$deb.deb"

echo "== .rpm"
# AlmaLinux and Fedora have no daily check of AIDE, and another user for chrony.
rm "$root"/usr/lib/systemd/system/faraman-aide*
sed -i 's/^User=_chrony$/User=chrony/' "$root/usr/lib/systemd/system/faraman-chrony@.service"
grep -q '^User=chrony$' "$root/usr/lib/systemd/system/faraman-chrony@.service"
find "$root" -exec touch -h -d "@$SOURCE_DATE_EPOCH" {} +
sed "/@SYSUSERS@/ { r packaging/sysusers.conf
d; }" packaging/faraman.spec > "$dir/faraman.spec"
rpmbuild --quiet -bb --target $rpm-linux \
  --define "_topdir $dir/rpm" --define "prepared $root" --define "number $version" \
  --define "_buildhost faraman" --define "use_source_date_epoch_as_buildtime 1" \
  --define "_binary_payload w6.xzdio" --define "_binary_filedigest_algorithm 8" \
  --define "_rpmformat 4" --define "_rpmfilename faraman-$version-1.$rpm.rpm" --define "_rpmdir $out" "$dir/faraman.spec"

# Neither tool may change the program.
sum=$(sha256sum < "$program" | cut -d ' ' -f 1)
[ "$(dpkg-deb --fsys-tarfile "$out/faraman_${version}_$deb.deb" | tar -xO ./usr/bin/faraman | sha256sum | cut -d ' ' -f 1)" = "$sum" ]
rpm -qp --qf '[%{FILENAMES} %{FILEDIGESTS}\n]' "$out/faraman-$version-1.$rpm.rpm" | grep -Fqx "/usr/bin/faraman $sum"
