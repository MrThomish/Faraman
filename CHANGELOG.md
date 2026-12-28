# Changelog

What changes for those who use or install Planier, most recent version first. The layout follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the numbers follow [Semantic Versioning](https://semver.org/). How a version is made is in `docs/releasing.md`.

## [Unreleased]

**To do when updating:** nothing is required, and an unchanged configuration still works. Unless you use Planier privately at home, do two things on the machine of the interface, described in `docs/privacy.md`:

1. Add the section `privacy` to `/etc/planier/planier.json`, as in `packaging/planier.json`.
2. Limit how long the log is kept: copy the new `packaging/planier.service` to `/etc/systemd/system/` and `packaging/journald@planier.conf` to `/etc/systemd/`, then run `systemctl daemon-reload` and `systemctl restart planier`. The log is then read with `journalctl --namespace=planier`. Lines written before stay in the log of the machine.

### Added

- The overview can be customised: which services it shows, in which order, and the first 10 rows of any table as a block of its own. The browser keeps the choice, as it does for the theme. A service in trouble is still announced when its block was removed, and a service added to the configuration appears by itself.
- A page "Your data", open without an account and linked from every page. It says what Planier holds about people, for how long, which cookies it uses, and who is responsible if the configuration gives it.
- The log says who saved which table as CSV, and from which IP address. The filter in use is not written.
- `docs/privacy.md`: what the law asks of the person who installs Planier, with a ready entry for the record of processing activities.

### Changed

- The menu shows each service as a list that folds and unfolds. The service of the current page is always unfolded, and the browser remembers the others.

### Fixed

- Installation guide: the group that can read the files of Kea is `_kea` on Debian, but `kea` on AlmaLinux and Fedora. The guide only gave the first one. Nothing to do if your agent already reads Kea.
- Installation guide: on AlmaLinux, `sudo planier` is not found, and the guide now says what to write.
- The README lists the Linux systems on which Planier was tried, and recommends Debian 13. AlmaLinux 10 was checked with SELinux enabled.

## [0.2.0] - 2026-12-28

First published version.

**To do when updating from 0.1.0:** look at the name of the OpenVPN rule on the machine of the agent, see "Fixed" below. The configuration files do not change. The interface and the agents can be updated in any order.

### Added

- Proxmox VE module: guests, hosts, storage and network cards, read with a token that can only read. Nothing is installed on Proxmox VE. It was written from the official source code and has not been tried on a real server yet.
- `planier user add` shows a QR code to scan with an authenticator application. `-qr=false` shows the key only, for screen readers.
- `planier serve -check` also reports the state of the modules that the interface runs itself.
- Numbered versions, each with a program for Linux, its SHA-256 checksum and this changelog.

### Changed

- Whole numbers in text columns are sorted as numbers: 200 comes before 1000.
- `agent_tls` can be left out of the configuration of the interface when no source is an agent.

### Fixed

- Installation guide: the rule that lets the agent read OpenVPN sessions had no effect after a restart of the machine. If `/etc/tmpfiles.d/planier-openvpn.conf` exists, rename it: `mv /etc/tmpfiles.d/planier-openvpn.conf /etc/tmpfiles.d/10-planier-openvpn.conf`
- Drop-down lists no longer go past the edge of a narrow screen.

## 0.1.0 - 2026-12-28

First prototype, built by hand and never published: Kea DHCPv4 and OpenVPN modules, web interface in English and French, accounts with a second factor, global search and CSV export.

[Unreleased]: https://github.com/MrThomish/Planier/compare/v0.2.0...main
[0.2.0]: https://github.com/MrThomish/Planier/releases/tag/v0.2.0
