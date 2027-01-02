<img src="internal/web/static/icon.svg" alt="Logo of Faraman: a lighthouse" width="96" height="96">

# Faraman

A lightweight, read-only web view of your self-hosted infrastructure: DHCP leases, VPN sessions, virtual machines and more, in one accessible place.

<img src="docs/images/overview.png" alt="Overview of the demonstration. It says that all 4 sources answer. Below, one block for each source: DHCP with Kea, VPN with OpenVPN and WireGuard. Each says when its data was read, and links to its tables: subnets, leases, sessions.">

Faraman is named after a French lighthouse, in the Camargue.

> **Status: prototype.** Version 0.5.0 and earlier ones were tried on one real installation, [within some limits](docs/testing.md#real-installation).

> **Written by an AI, and reviewed by no person.** Claude, the AI model of Anthropic, writes the code, the tests and the documentation. The owner of this repository, a person, decides what Faraman does and tries it on a real installation, but has not read the code. No independent audit has been made. See [Who writes it](#who-writes-it).

## What it does

- Shows subnets, leases, reservations and options of a **Kea** DHCPv4 server, and the sessions of an **OpenVPN** or **WireGuard** server.
- Shows the guests, hosts, storage and network cards of **Proxmox VE**, and the last backup of each guest.
- Shows the state of **Linux machines**, all on one page: updates that wait, restart needed, services that failed, disks, certificates about to expire, and on Debian and Ubuntu the result of **AIDE**, which watches the files.
- Shows whether the clock of a **chrony** time server is right, its sources, and the machines that take their time from it.
- Finds a device by its name, IP or MAC address across all services, and shows on one page what they know of it: its lease, its virtual machine, its state if it is a Linux machine.
- Sorts, filters and exports every table as CSV.
- Lets each reader add, move and remove the blocks of the overview.
- Shows each person the services of their groups only. Administrators manage accounts, groups and open sessions in the pages; everyone signs in with a second factor.
- Lets administrators have the certificate of the pages signed by the authority of their choice, and try it before they keep it.
- Lets people replace a forgotten password or a lost second factor by e-mail, if you give it a mail server.
- Says how old each piece of data is, and explains failures in plain words.
- Speaks English and French, in five sets of colours, each light and dark, and is designed for WCAG 2.2 AA.

It never changes a service: it only writes its own files, which are the accounts and, if you make one in the interface, the certificate of its pages. It sends no alerts, keeps no history and contacts no third party, except the mail server if you give one. A page tells people what it holds about them.

These pages follow the branch `main`, which can be ahead of the last version. What the [changelog](CHANGELOG.md) lists above [that version](https://github.com/MrThomish/Faraman/releases/latest) is not in the packages yet.

<img src="docs/images/search.png" width="49%" alt="Search for the name laptop-alice. It finds two results: its lease on the DHCP server, with its addresses, and its session on the VPN server, with the data exchanged."> <img src="docs/images/linux-machine-dark.png" width="49%" alt="State of a Linux machine, in the dark theme. A restart is needed to use a newer kernel, one service has failed, and 4 updates wait, of which 3 are for security.">

<img src="docs/images/virtual-machines.png" width="49%" alt="Virtual machines of Proxmox VE, in a table that can be filtered, sorted and exported: name, state, processor and memory used, size of the disk."> <img src="docs/images/leases.png" width="49%" alt="DHCP leases of Kea, in a table that can be filtered, sorted and exported: address, name, MAC address, state and end of each lease.">

These pictures show the demonstration of version 0.5.0, whose data is made up. You can open it yourself:

## Try it

Nothing to install, and no need to be root. On Linux with a 64-bit Intel or AMD processor:

```sh
curl -fsSLO https://github.com/MrThomish/Faraman/releases/download/v0.5.0/faraman-0.5.0-linux-amd64
curl -fsSLO https://github.com/MrThomish/Faraman/releases/download/v0.5.0/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS     # must answer: faraman-0.5.0-linux-amd64: OK
chmod +x faraman-0.5.0-linux-amd64
./faraman-0.5.0-linux-amd64 demo
```

Then open <http://localhost:8080> on the same machine. The sign-in page shows two accounts to use: an administrator, and a guest who sees one service only. The demonstration runs real agents and an imitation of Proxmox VE, with made-up services, and lets you simulate failures. It reads none of your services, contacts no other machine, and only answers the one where it runs. Ctrl+C stops it and removes its temporary files: only the two that you downloaded remain.

- **On a server without a browser,** first run `ssh -L 8080:localhost:8080 you@server` on your computer, start the demonstration there, then open the same address on your computer.
- **On Windows,** these commands should work in [WSL](https://learn.microsoft.com/en-us/windows/wsl/), but this was not tried.
- **From the source,** with [Go](https://go.dev/dl/) 1.27, `go run ./cmd/faraman demo` does the same on Linux and Windows.

## Install it

On each machine with Debian or Ubuntu, as root, tell `apt` where Faraman is, install it, then answer a few questions:

```sh
apt install ca-certificates curl
curl -fsSLo /etc/apt/sources.list.d/faraman.sources https://github.com/MrThomish/Faraman/releases/latest/download/faraman.sources
chmod 644 /etc/apt/sources.list.d/faraman.sources
apt update && apt install faraman
faraman setup
```

From then on, `apt upgrade` updates it with the rest of the system. The versions are signed.

There is also a package for AlmaLinux and Fedora, to download at each version. The interface can run [in a container](docs/container.md) too, for those who already use Docker or Podman. The [installation guide](docs/install.md) says what to prepare.

## How it works

```
  browser ──HTTPS──▶ interface ──mutual TLS──▶ agent beside Kea      ──▶ files
                               ──mutual TLS──▶ agent beside OpenVPN  ──▶ files
                               ──mutual TLS──▶ agent on Linux        ──▶ files, systemd, apt or dnf
                               ──mutual TLS──▶ agent beside chrony   ──▶ its local port
                               ──mutual TLS──▶ agent beside WireGuard ─▶ a socket that only answers
                               ──HTTPS, read-only token──▶ API of Proxmox VE
```

One program plays both roles. A service that has its own API needs no agent. The interface calls the agents, never the other way round, so a machine in an exposed zone needs no way in to the internal network.

## Who writes it

Claude, the AI model of [Anthropic](https://www.anthropic.com/claude), writes the code, the tests, the documentation and most of the texts on GitHub. The commits name it. The owner of this repository, [MrThomish](https://github.com/MrThomish), is a person, who decides what Faraman does and what it leaves out, tries it on a real installation, gives the go-ahead before a version is signed, and answers the reports of flaws.

**No person has reviewed the code:** neither the owner nor someone independent. Its security has not been audited either. What controls it instead is tests and automatic analysis at each change, reviews made by Claude itself, and trials with real services. They find faults, and can miss some: take it into account before you let Faraman read your services. A review by someone who knows Go or security is welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).

What you can check by yourself:

- [the rules](CLAUDE.md) that Claude follows here;
- [what was tried](docs/testing.md), on what, and what was not;
- [what protects your data](docs/architecture.md), and what does not;
- the [checks](https://github.com/MrThomish/Faraman/actions) that each change must pass before it enters `main`.

## Documentation

- [Installation](docs/install.md), and [the interface in a container](docs/container.md)
- [Architecture and security](docs/architecture.md)
- [The contract between modules and interface](docs/contract.md)
- [Adding a module](docs/modules.md)
- [Tests](docs/testing.md)
- [Accessibility](docs/accessibility.md)
- [Personal data](docs/privacy.md): what Faraman holds about people, and what the law asks of the person who installs it
- [Changelog](CHANGELOG.md), and [how versions are made](docs/releasing.md)
- [Roadmap](docs/roadmap.md)

To report a problem or propose a change, read [CONTRIBUTING.md](CONTRIBUTING.md). A flaw is reported in private, see [SECURITY.md](SECURITY.md).

## Supported systems

Faraman is hosted on Linux with systemd, on a 64-bit processor: Intel, AMD, or ARM as in a Raspberry Pi. ARM needs version 0.6.0 or later. Reading it only takes a browser, on any system.

| System | Intel or AMD | ARM | Kea tried | OpenVPN tried |
| --- | --- | --- | --- | --- |
| Debian 13 | **Recommended**: the guide and the test files are based on it. Checked, restart included | Checked in a container | 2.6.3 | 2.6.14 |
| Raspberry Pi OS, 64-bit, based on Debian 13 | Not made for them | Checked in a container, [not on a real Raspberry Pi](docs/testing.md#arm-processors) | 2.6.3 | 2.6.14 |
| AlmaLinux 10 | Checked with SELinux, restart included | Checked in a container, without SELinux | 3.0.3 | 2.7.10 |
| Ubuntu 26.04 LTS | Checked | Checked | 3.0.3 | 2.7.0 |
| Ubuntu 24.04 LTS | Checked | Checked | 2.4.1 | 2.6.19 |
| Debian 12 | Tried | Not tried | 2.2.0 | 2.6.14 |
| AlmaLinux 9 | Tried, without SELinux | Not tried | 2.6.5, from EPEL | 2.5.11 |
| Fedora 45 | Tried, without SELinux | Not tried | 3.2.1 | 2.7.10 |

There is a package for each of them, `.deb` or `.rpm`. "Checked" means that GitHub Actions regularly follows the installation guide on a new virtual machine, or in a container where the table says so, with the packages of that system and made-up clients. "Tried" means that the same was done once by hand, in a container, in December 2026. [Tests](docs/testing.md#systems) says exactly what is done, and when.

Hosting Faraman on macOS or Windows is not planned: create a Linux virtual machine there. Only the demonstration is checked on Windows.

## Supported versions

| Service | Tried |
| --- | --- |
| Kea DHCPv4, leases stored in a file | 2.2.0, 2.4.1, 2.6.3, 2.6.5, 3.0.3, 3.2.1 |
| OpenVPN server, status formats 1, 2 and 3 | 2.5.11, 2.6.14, 2.6.19, 2.7.0, 2.7.10 |
| chrony | 4.3, 4.5, 4.6.1, 4.8, 4.9 |
| WireGuard, by its `wireguard-tools` | 1.0.20210914, 1.0.20250521, 1.0.20260223 |
| AIDE, by the daily check of Debian and Ubuntu | 0.18.3, 0.18.6, 0.19.1, 0.19.2 |

| Service | Tried with a real server | Tested with made-up answers only |
| --- | --- | --- |
| Proxmox VE | 9.3.1, with virtual machines and containers, on one host and on a cluster of two | 9.0 to 9.2, high availability, written from the official source code |

The state of a Linux machine is read on every system of the list above, with apt from 2.6 to 3.2, dnf 4 and 5, and systemd from 252 to 262. An unknown format is shown as "not supported", never guessed.

The authors of Kea and OpenVPN no longer maintain [Kea 2.6](https://www.isc.org/blogs/kea-2-6-eol/) and [OpenVPN 2.5](https://community.openvpn.net/openvpn/wiki/SupportedVersions), nor what came before. Only the systems that supply these versions still correct them. Keep the package of your system, and its updates.

## Licence

Faraman, © 2026 its authors, is free software, under the [GNU Affero General Public License, version 3 only](LICENSE). It comes without any warranty. You can use, study, change and share it. If you change it and open it to other people, even without giving them the program, you must offer them your source code: put its address in place of ours on the help page, in `internal/web/templates/help.html`.

[THIRD-PARTY.md](THIRD-PARTY.md) names the work of others that it holds. `faraman license` shows all these texts.
