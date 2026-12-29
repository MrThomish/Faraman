# Puts in a package the files that scripts/build-packages.sh has prepared in
# the folder "prepared". Nothing is compiled here.
Name: planier
Version: %{number}
Release: 1
Summary: Read-only web view of self-hosted services
License: AGPL-3.0-only AND BSD-3-Clause
URL: https://github.com/MrThomish/Planier
Requires(pre): systemd >= 245
Requires(post,preun,postun): systemd

# The program stays exactly the one that was built and tested.
%global debug_package %{nil}
%global __os_install_post %{nil}
%global _build_id_links none

%description
Planier shows DHCP leases, VPN sessions, virtual machines and more in one
accessible place. It never changes a service.

This package holds the web interface and the agents, which are one program.
It starts nothing by itself: a machine becomes the interface or an agent once
it is configured.

%install
cp -a %{prepared}/. %{buildroot}/

%files
/usr/bin/planier
/usr/lib/systemd/system/planier.service
/usr/lib/systemd/system/planier-agent.service
/usr/lib/sysusers.d/planier.conf
/usr/share/planier
%dir /usr/share/doc/planier
%doc /usr/share/doc/planier/*.md
%license /usr/share/doc/planier/copyright
%config(noreplace) /etc/systemd/journald@planier.conf
%dir %attr(750, root, planier) /etc/planier
%dir %attr(700, planier, planier) /var/lib/planier

%pre
# From version 4.19, RPM does this by itself. AlmaLinux 9 has an older one.
systemd-sysusers --replace=/usr/lib/sysusers.d/planier.conf - <<'END'
@SYSUSERS@
END

%post
# A program installed by hand comes first: leave it alone, and say so.
if [ -e /usr/local/bin/planier ] || grep -qs /usr/local/bin/planier /etc/systemd/system/planier*.service; then
  echo "planier: the program installed by hand is still the one in use. To switch to this package, see \"From a manual installation\" in /usr/share/doc/planier/install.md"
fi
%preun
[ "$1" = 0 ] || exit 0
for unit in planier.service planier-agent.service; do
  # A service installed by hand is not ours to stop.
  if ! grep -qs /usr/local/bin/planier "/etc/systemd/system/$unit"; then
    systemctl disable --now "$unit" || true
  fi
done
%postun
systemctl daemon-reload || true
# On an update, restart what was running.
if [ "$1" -ge 1 ]; then
  systemctl try-restart planier.service planier-agent.service || true
fi
