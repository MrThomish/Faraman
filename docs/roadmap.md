# Roadmap

What is planned, and what is left out on purpose. The order can change; nothing here has a date.

## Where the project stands

| Part | State |
| --- | --- |
| Kea DHCPv4 and OpenVPN modules | Tried on one real installation, from version 0.1.0 to 0.5.0, restart of the machines included. See [testing.md](testing.md#real-installation) |
| Proxmox VE module | Tried in December 2026 with version 9.3.1: on one real installation, one host with virtual machines, then on servers made for the test, with containers, a cluster of two hosts and failures. Other versions and high availability are tested with made-up answers only. See [testing.md](testing.md#proxmox-ve) |
| Linux machines module | Tried on every supported system, in containers for some, checked on the supported ones by GitHub Actions, and tried on one real installation, where no update waited and no service had failed. See [testing.md](testing.md#state-of-linux-machines) |
| chrony module | Tried with five versions of chrony in containers, checked on the supported systems by GitHub Actions, and tried on one real installation, with version 4.6.1. See [testing.md](testing.md#chrony) |
| WireGuard module | Tried with three versions of its tools in containers, and with the WireGuard of the kernel on the supported systems by GitHub Actions. Tried on one real virtual machine, with made-up peers only. See [testing.md](testing.md#wireguard) |
| Accounts, groups and sessions in the interface | Creating an account, groups with different rights, and signing in with the second factor were tried on one real installation. So was blocking the first administrator. Resets, open sessions and lost access by e-mail are tested with made-up accounts only |
| Certificate of the pages, in the interface | Tested with made-up authorities, over HTTPS and in a browser. Not yet tried on a real installation, nor with an authority that is really used. See [testing.md](testing.md#certificate-of-the-pages) |
| Packages | Tested on the supported systems with made-up clients. Since 0.5.0, `apt` installs the published version from GitHub, checked after each publication on Debian 12 and 13, Ubuntu 24.04 and 26.04. The change from 0.1.0 to the Debian package, then the updates to 0.3.0, from 0.4.0 to a draft of 0.5.0, and from this draft to the published 0.5.0, were done on one real installation, for the interface and the agents. Going back was done there for one agent, from the draft. Neither `apt` from GitHub nor the `.rpm` was tried there |
| Assistant, `faraman setup` | Tested on the supported systems with made-up clients, and used on one real installation for the interface, Kea, OpenVPN and Proxmox VE, with version 0.4.0, then for an interface on port 443 and an agent of WireGuard, with the draft of 0.5.0 |
| 64-bit ARM processors | Tested on ARM machines of GitHub, with made-up clients: Ubuntu directly, Debian, AlmaLinux and Raspberry Pi OS in containers. They come with version 0.6.0, and were not tried on a real Raspberry Pi. See [testing.md](testing.md#arm-processors) |
| Interface in a container | Tested with Docker at each change, once by hand with Podman, not yet on a real installation nor with SELinux |
| QR code at account creation | Read back by a program at each change, and scanned with a phone on one real installation |
| Accessibility | Reviewed by its authors with the grid of RGAA 4.1.2, and checked by automatic tools at each change. No screen reader and no independent audit yet. See [accessibility.md](accessibility.md) |

The published version 0.5.0 was tried on this installation on 31 December 2026, and a draft of it before, in more detail: [testing.md](testing.md#real-installation) says what was done with each.

## Version 1

Version 1 shows, and does nothing else. It aims at pages that say the essential at a glance, a program that is easy to extend, and more services.

Its number is also [a promise](releasing.md#choosing-the-number): from then on, only a new first number can break an installation. So the work goes in this order: what all modules rest on, then the services, then the promise. With twelve modules, a change of the base means twelve modules to change.

### First, what every module rests on

- [ ] A page for one device: all that is known of a MAC or IP address in one place, its lease, its virtual machine and its VPN session.
- [ ] Blocks of the overview that say something. Today they count the lines of each table. Each module would choose one or two facts instead, such as the fullest subnet or the number of open sessions. This is an addition to the [contract](contract.md#changing-the-contract), which older agents do not need to know.
- [ ] Services in families, in the menu and on the overview: network, virtualisation, storage, applications. With four services, the overview of the demonstration already takes two screens.
- [ ] `faraman setup` on a machine that is already configured, to add a module to an agent or a source to the interface. Today it refuses such a machine, and the file is changed by hand.
- [ ] A module that reads a file written by a script, in the form of the [contract](contract.md). Anyone could then show a service that Faraman does not know, without changing its code and without giving it a password. Prometheus does the same with its [textfile collector](https://prometheus.github.io/client_python/exporting/textfile/).
- [ ] The layout of the overview kept with the account rather than in the browser, so that it follows the reader from one device to another.

### Then, more services

A service gets a module when the three conditions are met:

1. Many people use it.
2. It can be read without being able to change it: with an account, a token or a file that only reads, or through a small service that always asks the same questions, as for [WireGuard](architecture.md#reading-wireguard).
3. The module can be tried on the real program, in a container or on a machine of GitHub. Where it was not tried on a real installation, the documentation says so.

| Service | What it would show | Why reading it changes nothing | What was checked in January 2027 |
| --- | --- | --- | --- |
| Docker | Containers: state, health, image, ports | Access to Docker [is close to being root](https://docs.docker.com/engine/security/#docker-daemon-attack-surface), so the agent would not get it: a small service would only ask for the list. Commands and labels can hold passwords, and would not be read | With 29.10.2, `docker ps` only sends a ping and one `GET` |
| Linux, scheduled tasks | Timers of systemd: last run, its result, next run. This covers many backups and renewals of certificates | The same program as today, `systemctl show` | Documentation only |
| Proxmox Backup Server | Datastores, last backup and last check of each guest | The role [`DatastoreAudit`](https://pbs.proxmox.com/docs/user-management.html) cannot read what is in the backups | Documentation only |
| Traefik | Routes, services behind them, errors | Its [API](https://doc.traefik.io/traefik/reference/install-configuration/api-dashboard/) only answers questions | 3.8.3 refuses `POST`, `PUT`, `PATCH` and `DELETE` |
| Network UPS Tools | Power supplies: on mains or on battery, charge, time left | Without an account, the [server](https://networkupstools.org/docs/developer-guide.chunked/net-protocol.html) gives its values and refuses orders | 2.8.1, with a simulated power supply, refuses to change a value, to cut the power and to force a shutdown |
| Nextcloud | Version, space, number of accounts and of those in use | The token made for [monitoring](https://github.com/nextcloud/serverinfo#api) | With 35.0.4, this token opens neither the list of accounts nor the files, and creates no account |
| dnsmasq, and DHCPv6 of Kea | Leases | Files | Documentation only. OPNsense uses dnsmasq too, but runs on FreeBSD, where the agent does not |

### Last, the promise

- [ ] Read again the configuration files, the command line and the contract, and change what would be regretted. They are then frozen.
- [ ] Update from the last 0.x version without changing any file, and go back.
- [ ] Use the last 0.x version for a month on a real installation, without a fault that stops it or shows something false.
- [ ] Test the pages with screen readers.
- [ ] Have someone who has never seen Faraman follow the installation guide.
- [ ] Review the security of the whole program again, new modules included. A review by someone independent would be worth more. As long as there is none, the README says so.

## Next, whatever the version

- [x] Try the published version 0.5.0 on a real installation. Not covered there: many connections at the same time, the way back to 0.4.0, `apt` from GitHub, WireGuard.
- [x] Publish the first numbered version, 0.2.0, so that an installation can say what it runs. See [releasing.md](releasing.md).
- [x] Try the Proxmox VE module on a real server.
- [ ] Replace the written test answer of Proxmox VE with a recorded one, without real names.
- [x] Try containers, failures and a cluster of Proxmox VE with real servers.
- [x] Review the pages with the RGAA grid. Done by the authors with version 4.1.2, see [accessibility.md](accessibility.md#reviewed-with-the-rgaa-grid).
- [x] Add a module for the state of Linux machines: updates, restart, services, disks, certificates.
- [x] Add a module for chrony, the time server.
- [x] Add a module for WireGuard.
- [x] Try the modules for Linux machines, chrony and WireGuard on a real installation.
- [x] Add what an administration machine needs: the result of the daily check of [AIDE](install.md#aide), with the state of its machine, and the [backups of Proxmox VE](install.md#6-proxmox-ve). Runs of Ansible are left out: by default, it writes nothing that could be read afterwards.
- [ ] Try them on a real installation.
- [x] Show the machines together, apart from the services that they run.
- [x] Make the packages, the program and the image for 64-bit ARM processors too, for example for a Raspberry Pi. They come with version 0.6.0, tried on the [ARM machines](testing.md#arm-processors) of GitHub.
- [ ] Try them on a real Raspberry Pi.
- [x] Let administrators manage [the certificate of the pages](install.md#the-certificate-of-the-pages) in the interface: see it, have it signed by an authority of their choice, and go back to the original one, with a trial so that a bad one locks nobody out. The certificates of the agents, and the authority that signs them, stay out of the pages.
- [ ] Try it on a real installation, with an authority that is really used.
- [ ] Later, renew this certificate automatically from an authority that offers ACME, such as an internal one. [`golang.org/x/crypto/acme`](https://pkg.go.dev/golang.org/x/crypto/acme) does it without a new dependency.

## Since the repository is public

The repository was opened on 30 December 2026, after a reading of all that became visible: code, history, branches, pull requests and logs of GitHub Actions. Nothing from a real installation was found.

- [x] Choose a licence: the GNU Affero General Public License, version 3 only. Version 0.3.0 and the earlier ones were made without one.
- [x] Check that the name is free: similar projects, trademarks, package names.
- [x] Add `SECURITY.md`, `CONTRIBUTING.md` and a code of conduct, which ask people never to paste real names, addresses or logs, and turn on the private form for flaws.
- [x] Make the [declaration](https://cyber.gouv.fr/controle-relatif-un-moyen-de-cryptologie) that French law asks of who supplies a program that encrypts. Done on 30 December 2026. It covers the next versions as long as the cryptography does not change: make another one before it does.
- [x] Protect the repository. This list also serves to check that nothing was loosened:
  - `main`, with a [branch ruleset](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository): a pull request and the [eight checks](testing.md#on-github) of `ci.yml` are required, and the branch can be neither deleted nor rewritten. The list of those who can bypass it is empty: an application that acts in the name of the owner would pass too. No approval is required, because nobody can approve their own pull request and there is only one maintainer.
  - The tags `v*`, with a tag ruleset that forbids to move or delete them.
  - Published versions, which GitHub locks. Version 0.2.0 was published before that.
  - Workflows of pull requests that come from outside: they wait for an approval. Only the actions of GitHub, named by their whole hash, are accepted.
  - Private reports of flaws, detection of secrets, refusal of a push that holds one, and [code scanning](https://docs.github.com/en/code-security/code-scanning/enabling-code-scanning/configuring-default-setup-for-code-scanning) with its default setup.
- [x] Let `apt` install and update Faraman, with signed versions. Done with 0.5.0, published on 31 December 2026: the workflow "Published version" then followed the commands of the guide, with the files of GitHub. An update by `apt upgrade` was only tried with an imitation of GitHub: the first real one comes with 0.6.0.
- [x] Prove where the published files come from, with [artifact attestations](releasing.md#the-attestation). They come with version 0.6.0, and [were tried](testing.md#where-the-files-come-from) on GitHub with made-up files only.
- [ ] Read again the [European rules on the security of software](privacy.md#for-the-authors-of-faraman) if Faraman is ever sold, or offered with paid versions or paid updates.

## After version 1

A new module breaks nothing, so it does not wait for a new first number: a version 1.1 can bring some. Under the same three conditions:

- Tailscale and Headscale: the program on each machine [tells reading from changing](https://pkg.go.dev/tailscale.com/ipn/localapi#Handler). It names the devices of people, so [privacy.md](privacy.md) comes first.
- TrueNAS, with its role [`READONLY_ADMIN`](https://api.truenas.com/v25.10/). Since version 26 it only speaks [through a WebSocket](https://www.truenas.com/docs/scale/26/gettingstarted/deprecations/), which the standard library of Go does not have.
- Virtual machines of libvirt, through its [socket limited to reading](https://libvirt.org/daemons.html), and HAProxy, through a socket of [level `user`](https://docs.haproxy.org/3.2/configuration.html#5.1-level).
- To study, because no access limited to reading was found or checked yet: Pi-hole, whose [password for the command line](https://docs.pi-hole.net/ftldns/configfile/) can still change the lists, OPNsense, Caddy, Nginx Proxy Manager.

Other ideas:

- A generic module, set by configuration, for simple JSON APIs. Faraman could not know whether the key that it is given can also change the service, so the file written by a script comes first.
- A page "To watch": a DHCP range almost full, an old backup, a certificate about to expire. It is a first step towards supervision, which version 1 leaves out.
- History of the data. It would reveal the habits of the people on the network, so it needs its own study.
- SNMP and syslog sources.
- Updates with `dnf upgrade`. It needs a folder that a release of GitHub cannot hold, so a place to host it, and someone who uses it.
- The logo in authenticator applications. [2FAS](https://2fas.com/auth/your-branding/) and [Ente Auth](https://github.com/ente-io/ente/blob/main/mobile/apps/auth/docs/adding-icons.md) find it by the name "Faraman", in the catalogue that comes with the application: it must be proposed to each of them. It is not added to the QR code: [FreeOTP](https://github.com/freeotp/freeotp-android/blob/master/URI.md#image) reads the address of an image there, but the phone would then contact another site, and 2FAS ignores it.

## Left out

- Hosting Faraman on macOS or Windows. Any browser can already read it, Kea does [not run on Windows](https://kea.readthedocs.io/en/latest/arm/intro.html), and a Linux virtual machine does the job.
- Services that give no access limited to reading, when a small service that only answers cannot make up for it. A key of Jellyfin has all the rights of an administrator.
- Changing a service, sending alerts, and drawing measures over time. Other tools do this well, and version 1 prepares none of it. Whether a later version should is decided after it, and not as one more feature: today, someone who takes over Faraman can read, but changes no service.
