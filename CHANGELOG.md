# Changelog

What changes for those who use or install Faraman, most recent version first. Up to version 0.3.0 it was called Planier, and the sections of these versions keep that name. The layout follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the numbers follow [Semantic Versioning](https://semver.org/). How a version is made is in `docs/releasing.md`.

## [Unreleased]

Each device has a page that gathers what all services know of it, the machines have a page of their own, apart from the services that they run, and Faraman shows the backups of Proxmox VE and the result of AIDE.

**To do when updating from 0.6.0:** nothing is required, and interface and agents can be updated in any order. Update the agents too if you want the page of a device to be complete: with older ones, it misses the name of the device, its requests to the time server, its VPN session and its state as a Linux machine.

To go back to 0.6.0 on a machine where the agent reads the result of AIDE, first take the setting `aide_socket` away from `/etc/faraman/agent.json`: the older version does not know it, and its agent would not start.

### Added

- **A page for each device.** In a table or in the results of a search, the first cell of a row leads to all that Faraman knows of the same device: its lease, its virtual machine, its backups, its state if it is a Linux machine, its last request to the time server. The MAC address makes the link, or the IP address as long as the lease is active. A VPN gives no MAC address: a session that only has the same name is shown apart, as not certain. Nothing to set, and everyone still sees the sources of their groups only.
- **Machines**, a page and a block of the overview, with one row for each Linux machine: updates that wait, restart needed, services that failed, fullest disk. The name opens the detail, as before.
- Proxmox VE: the table "Backups" says when each virtual machine and container was last saved with success, and whether the last try failed. Nothing to set: the rights of the token are enough. Read what it does not see under "Proxmox VE" in the [installation guide](docs/install.md#6-proxmox-ve).
- Linux machines: the result of the daily check of AIDE, on Debian and Ubuntu, if you ask for it. The agent only gets numbers and dates, never the name of a file. See "AIDE" in the [installation guide](docs/install.md#aide). The assistant proposes it on a new agent.
- Linux machines: the summary gives the share of the fullest disk, and the agent gives the MAC addresses of the network cards, which lead to the page of the device.

### Changed

- The page of a service no longer holds the tables of its machine. A button leads to them, and the page of a machine names the services that it runs. A source that only reads a machine is no longer in the menu, nor among the blocks: it is under "Machines". On an overview that you arranged, the new block comes last, and can be moved or removed. The addresses of the pages and the rights do not change: who sees a source sees its machine.
- The demonstration has a time server, and shows the machine of each agent.
- If AIDE watches a machine where the agent reads its result, add the socket `faraman-aide` to the rules, as "If AIDE watches the machine" says in the [installation guide](docs/install.md#if-aide-watches-the-machine).

## [0.6.0] - 2026-12-31

Administrators can have the certificate of the pages signed by an authority that their browsers trust, Faraman runs on 64-bit ARM processors, and the pages were reviewed with the grid of the French accessibility rules, the RGAA.

**To do when updating from 0.5.0:** nothing.

Interface and agents can be updated in any order.

To go back to 0.5.0 after keeping a certificate made in the interface: the older version does not know it, and serves the original one again until you update. Browsers that accepted the other one can then refuse it: open Faraman with the IP address of its machine.

### Added

- **Administration** has a part "Certificate", about the one that browsers check when they open Faraman. It says who signed it, for which names, and when it expires. Faraman can make a key and a signing request, which you give to an authority that your browsers already trust, then take the signed certificate. The private key never leaves the machine. A new certificate serves for 10 minutes only, unless an administrator who reached the pages through it keeps it, so a wrong one locks nobody out. You can go back to the original one in the same way. The certificates of the agents are not managed there. See "The certificate of the pages" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.6.0/docs/install.md#the-certificate-of-the-pages).
- Packages, programs and a container image for 64-bit ARM processors, such as that of a Raspberry Pi with a 64-bit system. `apt` installs and updates the right package by itself. For a downloaded file, take the one whose name holds `arm64` or `aarch64`. Read "On an ARM processor" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.6.0/docs/install.md#on-an-arm-processor) first: on Raspberry Pi OS, the limits of memory of the services must be turned on.
- `faraman certificate show` says which certificate serves, and `faraman certificate original` brings the original one back when no browser opens the pages. `faraman serve -check` reports the certificate too.
- Each version comes with a proof, signed through GitHub, that its files were built from this repository. Checking it is optional: see "Where a file comes from" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.6.0/docs/install.md#where-a-file-comes-from).

### Changed

- Every field that must be filled says "required", and those with a format of their own say which one before you type.
- When a form is refused, the field to correct has a thicker red border, and screen readers say why. The message about a wrong e-mail address shows what one looks like.
- The title of the window says which account, which search, or which page of a long table is open.

### Fixed

- Accessibility, after a review of all the pages with the 106 criteria of RGAA 4.1.2: Safari no longer called some lists "lists", the buttons that move a block did not say which one, a few texts of the help relied on the place or the shape of what they spoke of, and texts that an agent gives in another language were not always said to be. This review is neither an audit nor a trial with a screen reader: see [accessibility.md](https://github.com/MrThomish/Faraman/blob/v0.6.0/docs/accessibility.md).
- Linux: a machine whose clock has no battery, such as most Raspberry Pi, was said to have started in 1970. The page now gives the right time once the machine knows it, and nothing before.
- Kea: a reservation whose MAC address mixes separators, such as a slip of the keyboard that Kea would refuse too, no longer hides everything about this server. Its address is now an empty cell.
- The demonstration, `faraman demo`, no longer writes harmless "TLS handshake error" lines in the terminal, which looked like a failure.

## [0.5.0] - 2026-12-31

`apt` installs and updates Faraman, which also reads Linux machines, chrony and WireGuard.

**To do when updating from 0.4.0:** nothing is required, and a port that you gave to the interface by hand keeps working. Two things are worth doing:

- To let `apt` install the next versions on Debian and Ubuntu, run once the commands of "With apt" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#with-apt), on each machine.
- **If you installed Faraman without a package,** the agent keeps the user of the interface until you copy the new files: see "Without a package" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#without-a-package).

Interface and agents can be updated in any order. An interface of version 0.4.0 already shows what the new modules read, but its page "Your data" does not speak of it: update it too before you add one.

To go back to 0.4.0 after adding one of the new modules to an agent, first take it away from `/etc/faraman/agent.json`. An agent of version 0.4.0 does not know it, and would not start.

### Security

- **The agent has a user of its own,** `faraman-agent`. On a machine that also runs the interface, someone who takes over the agent no longer reaches the accounts, nor the keys and passwords of the interface. The package creates this user, and your configuration does not change. In the same way, the agent of Kea can no longer read the password of the Kea API, which the group of Kea opens.
- **Someone without an account could stop the interface or an agent,** by opening thousands of connections until the service had no memory left. This concerns 0.4.0 and the versions before it, wherever the port can be reached: update them. Connections, sign-ins that wait and pages asked at the same time are now limited, and whoever takes too much loses their own connections first. HTTP/2 is no longer offered.
- The delays after a wrong password count an IPv6 network as one visitor. A machine used to escape them by changing its address. Names typed in large numbers no longer cancel the delays of the others.
- An agent, or a Proxmox VE, that someone took over could fill the memory of the interface with a huge answer. The size of the answers is limited: about 60,000 DHCP leases for an agent, several thousand machines for Proxmox VE.
- A form that stayed open while someone else changed the same account or group is refused, and shows it as it is now. It used to give back rights that had been taken away in the meantime.
- `faraman setup` always says to put the key of the authority in a safe place, and before you import the authority in a browser.
- An error of the mail server that quotes an e-mail address no longer brings this address into the log.

### Added

- `apt` installs Faraman on Debian and Ubuntu, and `apt upgrade` updates it with the rest of the system. There is one file to download on each machine, which tells `apt` where the versions are and which key signs them. A version that is not signed with this key is refused. For AlmaLinux and Fedora, the package is still downloaded at each version.
- The checksums of the files of a version are signed too: see "With a downloaded package" in the installation guide.
- Faraman shows the state of Linux machines: updates that wait and those for security, restart needed, services that failed, space on the disks, and certificates about to expire. It installs, downloads and restarts nothing. `faraman setup` proposes it for a new machine. For a machine that already has an agent, see "Linux machines" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#linux-machines). Nothing changes if you do not use it.
- Faraman reads the time server chrony: whether its clock is right, by how much it can be wrong, and its sources, even when its local port is closed. If you ask for it, it also shows the machines that take their time from it, with their IP addresses: tell their users, as [privacy.md](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/privacy.md) explains. `faraman setup` proposes it for a new machine. For a machine that already has an agent, see "chrony" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#chrony).
- Faraman reads WireGuard: which peers have a session, since when, from which address, and how much was exchanged. You can give a name to each. The agent never receives a private or preshared key. `faraman setup` proposes it for a new machine. For a machine that already has an agent, see "WireGuard" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#wireguard).
- The interface can use any port from the start, 443 included: `faraman setup` then gives its service the right to open the ports below 1024, says so in its summary, and nothing else changes. It also refuses a port that another program uses. To change the port of an interface already installed, see "The port" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md#the-port).
- Five sets of colours to choose from on the page "Display", each in light and dark: Lighthouse, the usual one, Slate, Salt pans, Garrigue and High contrast. The choice stays in the browser, in a cookie named on the page "Your data".
- Proxmox VE: the page of the guests says when high availability decides where a machine runs, and the network cards show the other VLANs that they carry.
- The bottom of each page names the time zone of the times that it shows.
- The [installation guide](https://github.com/MrThomish/Faraman/blob/v0.5.0/docs/install.md) says how to renew the certificates, which settings exist, what to do when a browser refuses the page, and where to look when something does not work.

### Changed

- When a service cannot be read any more, its last known data no longer has green ticks. "Session open" or "Running" was true at the last reading, and may not be any more: a neutral diamond stands in front of these states, in tables, in the search and on the overview. A problem keeps its icon. The same goes for the sessions of an OpenVPN server that no longer writes its file.
- "Cannot be read" replaces "Unreachable", which was wrong when the machine answers and a file is missing. The pages say "source" for what is read, and "service" for what runs on it.
- The filter "Contains" of a table compares what you see: "Address conflict", "50.9 MiB" or "1,021" now find their lines.
- The notice that a person receives after an administrator changed their access is in English and in French. It used to follow the language of the administrator.
- Kea: a reservation is compared with the device, not only with the address. One whose address is taken by another device says so, and one made by a name of the client finds its lease. Reservations that the settings of Kea ignore are not shown as used. The gateway of a subnet is only given when every device receives it.
- The certificates that Faraman makes last 825 days, and no longer one hour more: some Apple devices refused them.
- The colours of the statuses are further apart. For some people who are colour-blind, several of them had almost the same colour. The icon and the words already told them apart, and still do.
- A device that asks for more contrast now gets the set High contrast, whatever was chosen, and the page "Display" says so. With the forced colours of Windows, the arrows and icons follow them too.
- In the dark theme, the search field of the header has a visible outline.
- `faraman setup` asks for the ID of the token of Proxmox VE, then for its secret, as Proxmox VE shows them. It used to ask for both in one line, which nothing shows in this form.
- `faraman setup` no longer asks to copy a file to the very machine where it runs, nor to open a port that only this machine uses. Two services on one machine become one agent. When one of its commands fails, it lists those that remain.
- "Show all rows" is offered up to 2,000 rows. A larger table is shown page by page, and its CSV file still has everything.
- The name of a CSV file gives the time when its data was read, instead of that of the export. It also says when the page showed old or incomplete data, for example `faraman-vpn-vpn-sessions-old-data-20261229-1805.csv`. The table itself does not change.
- `faraman agent -check` waits for the end of the count of the updates, which can be long on a slow machine. This check and that of the interface refuse a port written in a wrong way.
- What follows the last brace of a configuration file is refused. It used to be ignored without a word. So is a file of accounts from which someone deleted a role by hand: such an account used to see everything.

### Fixed

- OpenVPN: a device whose certificate is right but whose password is refused was shown as "Connected" for the time of the attempt. Without certificates of the clients, everybody stayed "Signing in". In the status format 1, the address in the tunnel could be that of the network behind the device.
- The identifier of a Kea subnet above 999 was written as a quantity, "1,000". CSV files were already right.
- After the reset of the wrong factor of an account, an administrator could not reset the other one.
- "Your changes are saved" came back when the table of the accounts was sorted.
- A form sent more than 10 minutes after the last confirmation spoke of a wrong password that had not been asked for.
- When the file of the accounts cannot be read, the page and the log say why, and the open sessions wait instead of ending.
- An empty cell was read as "Not known" by screen readers, even where it means "none".
- "Ends at the latest", in the list of the sessions, was the end without activity: it says so.
- A very long name no longer makes a page wider than a narrow screen.
- Removing the package left the service that keeps the log of sign-ins running. After `apt purge faraman`, this service wrote the end of this log again when the machine stopped. The package now stops it.
- `apt purge faraman` deleted the accounts of an installation made by hand and still in use. It leaves them.
- With the rules of the guide for AIDE, the daily check failed when the files of root are closed to others by default (umask 027). If you added them, run `chmod 644 /etc/aide/aide.conf.d/31_aide_faraman`.
- A service that was never read had two full stops at the end of its message.
- The folders that `faraman setup` creates for systemd are open to reading even when root closes its files by default, and it creates `/etc/faraman` again if it was deleted.
- In a container, the check of the files at an update failed because of the previous `compose.yaml`: the guide checks the image alone.

## [0.4.0] - 2026-12-29

Planier is now called Faraman, and has a licence.

**To do when updating from Planier 0.3.0:** the new name changes the package, the command, the services, the folders and the certificates. Remove Planier from every machine, then install Faraman as on a new one: follow "From Planier, the former name" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.4.0/docs/install.md#from-planier-the-former-name). The accounts, the second factors and the log of sign-ins are lost, and everyone sets up the display again.

### Changed

- Planier becomes Faraman, to avoid any confusion with another product. An interface and an agent of the two names do not understand each other.

### Added

- Faraman now has a licence: the GNU Affero General Public License, version 3 only. You can use, change and share it. If you change it and open it to other people, you must offer them your source code. The help page says so and links to the source, and `faraman license` prints the texts, with those of the components.
- `SECURITY.md` says how to report a flaw in private, `CONTRIBUTING.md` how to report a problem or propose a change.

### Fixed

- Proxmox VE: a token whose role covers only a part of the server, for example a single machine, was accepted without a word, and the rest was missing from the tables. The document is now shown as incomplete, and says which right is missing and where. If this appears after the update, give the role `PVEAuditor` on the path `/`, as in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.4.0/docs/install.md#6-proxmox-ve). A token made with the commands of the guide is not affected.
- Lost access by e-mail: anyone who could open the sign-in page, even without an account, could stop the interface. A few thousand requests for a link, sent in seconds under other names, took more memory than the service is allowed. systemd then started it again, and everyone was signed out. They also cancelled the limit on the messages sent to an account. Refused requests are no longer remembered. This only concerns installations with the section `mail`: update them.
- Tables saved as CSV: a name that starts with a line feed, or with a wide sign such as `＝`, is now neutralised as the other formulas are.
- A page opened at the very moment when its account was deleted answers "Page not found" instead of nothing.
- On a machine that holds both the interface and an agent, an update or a restart could start the interface first. Its pages then said "Page not found", or showed the agent as unreachable, for 30 seconds. The interface now asks such an agent again after one second.
- Installation guide: AIDE also reports a folder of the agent after each of its restarts. If AIDE watches a machine that only has an agent, add the rules of "If AIDE watches the machine" there too.

## [0.3.0] - 2026-12-29

Packages and an assistant to install Planier, and accounts managed in the interface.

**To do when updating from 0.2.0:**

1. On each machine, preferably change to the package: follow "From a manual installation to the package" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.3.0/docs/install.md). The next updates then take one command. An installation by hand still works, and agents then have nothing else to do than replace the program.
2. On the machine of the interface, follow "From 0.2.0 to 0.3.0: accounts" in the same guide. It moves the accounts to `/var/lib/planier`, and creates their key and the first administrator. Without this step everything works as before, but accounts can only be managed from the command line.
3. Unless you use Planier privately at home, add the section `privacy` to `/etc/planier/planier.json`, as in the example `planier.json`, and read `docs/privacy.md`.

The log of the interface is now kept apart and deleted after 180 days. Read it with `journalctl --namespace=planier`. Lines written before stay in the log of the machine.

### Added

- Packages for Debian and Ubuntu (`.deb`), AlmaLinux and Fedora (`.rpm`). One command installs the program, its user, its folders and its services, and another one updates or removes them. A package starts nothing before you have configured it, and never replaces your configuration.
- `planier setup` configures a machine with a few questions in the terminal: its role, the services to read, then the options, which are off by default. It creates the certificates, the configuration and the first administrator, prepares one file for each agent, and starts Planier. It never changes a machine that is already configured.
- A container image of the interface, for those who already use Docker or Podman, with the file `compose.yaml` that starts it. The assistant also runs in it. Agents stay in packages. Read `docs/container.md` first: it says what changes, in particular for the log of sign-ins.
- Administrators manage accounts in the interface: create, block, reset a password or a second factor, delete. A new person receives a link, valid once for 24 hours, to choose a password and scan a QR code.
- Groups say which sources their members see. Everything else is hidden from them, in every page and export. Existing accounts keep seeing everything.
- Administrators see the open sessions, with their address and duration, and can end them.
- "Account" page: everyone can change their password, second factor and e-mail address, see their sessions, and download what Planier keeps about them.
- People who forgot their password or lost their second factor can replace it by themselves, with a link sent by e-mail and the factor they still have. This is an option: add the section `mail` to `/etc/planier/planier.json`, see "Lost access, by e-mail" in the [installation guide](https://github.com/MrThomish/Faraman/blob/v0.3.0/docs/install.md). Without it, the page says to ask an administrator. The setting `support` says whom to contact.
- With a mail server, people who gave an address receive a message each time their access changes.
- `planier user init` creates the first administrator and the key of the accounts, and lets this administrator in again when nobody else can sign in. The account is let in by itself when no other administrator is left.
- `planier user` accepts `-config` instead of `-file`, and `planier user list` shows the rights and the state of each account.
- The overview can be arranged on the page itself. "Add a module" brings a service back or shows the first 10 rows of any table. The handle in the corner of a block drags it to another place, or to the area "Remove from the page" that appears at the bottom; a click on it opens a menu that does the same. The browser keeps the choice, as it does for the theme. A service in trouble is still announced when its block was removed, and a service added to the configuration appears by itself.
- A page "Your data", open without an account and linked from every page. It says what Planier holds about people, for how long, which cookies it uses, and who is responsible if the configuration gives it.
- The log says who saved which table as CSV, and from which IP address. The filter in use is not written.
- The overview shows the version of Planier that each agent runs, and says when it differs from that of the interface. Agents up to 0.2.0 do not give their version: they are shown as older until you update them.
- `docs/privacy.md`: what the law asks of the person who installs Planier, with a ready entry for the record of processing activities.

### Changed

- The status "Up to date" is now called "Data up to date". It was read as "the agent is up to date", but it only speaks about the data.
- Proxmox VE: the table of virtual machines says that "Running for" counts from when Proxmox VE started the machine, not from the last restart of its system.
- E-mail addresses and second factors are encrypted in the accounts file, with a key kept in another file.
- New passwords under 20 characters must mix three kinds of characters, and those of administrators need at least 15. Existing passwords still work.
- An account made with `planier user add` sees nothing until it belongs to a group. Add `-groups all-agents` to let it see everything, as before.
- The interface now writes one file, its accounts. The service only lets it write to `/var/lib/planier`.
- The menu shows each service as a list that folds and unfolds. The service of the current page is always unfolded, and the browser remembers the others.

### Fixed

- Proxmox VE, in a cluster: when a host went offline, its machines were still shown as running for up to 5 minutes, and the network cards of the other hosts could be missing. The state of these machines is now shown as not known, the overview names the host, and the rest stays complete. Nothing changes with a single host.
- Proxmox VE: the column "Static address" of containers is now called "Static IPv4 address", because a static IPv6 address is not shown there.
- Installation guide: what to add when AIDE reports the log of the interface every day.
- The Proxmox VE module was tried on a real server for the first time: version 9.3.1, one host with virtual machines. `docs/testing.md` says what this covers.
- Ctrl+C stops `planier user` while it waits for an answer. It had no effect before.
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

[Unreleased]: https://github.com/MrThomish/Faraman/compare/v0.6.0...main
[0.6.0]: https://github.com/MrThomish/Faraman/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/MrThomish/Faraman/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/MrThomish/Faraman/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/MrThomish/Faraman/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/MrThomish/Faraman/releases/tag/v0.2.0
