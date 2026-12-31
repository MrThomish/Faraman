# Puts in a package the files that scripts/build-packages.sh has prepared in
# the folder "prepared". Nothing is compiled here.
Name: faraman
Version: %{number}
Release: 1
Summary: Read-only web view of self-hosted services
License: AGPL-3.0-only AND BSD-3-Clause AND MIT
URL: https://github.com/MrThomish/Faraman
Requires(pre): systemd >= 245
Requires(post,preun,postun): systemd

# The program stays exactly the one that was built and tested.
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none

%description
Faraman shows DHCP leases, VPN sessions, virtual machines and more in one
accessible place. It never changes a service.

This package holds the web interface and the agents, which are one program.
It starts nothing by itself: a machine becomes the interface or an agent once
it is configured.

%install
cp -a %{prepared}/. %{buildroot}/

%files
/usr/bin/faraman
/usr/lib/systemd/system/faraman.service
/usr/lib/systemd/system/faraman-agent.service
/usr/lib/systemd/system/faraman-chrony.socket
/usr/lib/systemd/system/faraman-chrony@.service
/usr/lib/systemd/system/faraman-wireguard.socket
/usr/lib/systemd/system/faraman-wireguard@.service
/usr/lib/sysusers.d/faraman.conf
/usr/share/faraman
%dir /usr/share/doc/faraman
%doc /usr/share/doc/faraman/*.md
%license /usr/share/doc/faraman/copyright
%config(noreplace) /etc/systemd/journald@faraman.conf
%dir %attr(750, root, faraman) /etc/faraman
%dir %attr(700, faraman, faraman) /var/lib/faraman

%pre
# From version 4.19, RPM does this by itself. AlmaLinux 9 has an older one.
systemd-sysusers --replace=/usr/lib/sysusers.d/faraman.conf - <<'END'
@SYSUSERS@
END

%post
# A program installed by hand comes first: leave it alone, and say so.
if [ -e /usr/local/bin/faraman ] || grep -qs /usr/local/bin/faraman /etc/systemd/system/faraman*.service; then
  echo "faraman: the program installed by hand is still the one in use. To switch to this package, see \"From a manual installation\" in /usr/share/doc/faraman/install.md"
fi
%preun
[ "$1" = 0 ] || exit 0
# What was installed by hand is not ours to stop.
by_hand() { grep -qs /usr/local/bin/faraman "/etc/systemd/system/$1"; }
by_hand faraman.service || systemctl disable --now faraman.service || true
by_hand faraman-agent.service || systemctl disable --now faraman-agent.service faraman-chrony.socket faraman-wireguard.socket || true
# systemd keeps the log of the interface with a service of its own. Left
# running, it would write its last lines after the deletion of this log.
if ! systemctl is-active --quiet faraman.service; then
  systemctl stop 'systemd-journald*@faraman.*' || true
fi
%postun
systemctl daemon-reload || true
# On an update, restart what was running.
if [ "$1" -ge 1 ]; then
  systemctl try-restart faraman-chrony.socket faraman-wireguard.socket faraman-agent.service faraman.service || true
fi
