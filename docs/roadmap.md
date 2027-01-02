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

## Next

- [x] Try the published version 0.5.0 on a real installation. Not covered there: many connections at the same time, the way back to 0.4.0, `apt` from GitHub, WireGuard.
- [x] Publish the first numbered version, 0.2.0, so that an installation can say what it runs. See [releasing.md](releasing.md).
- [x] Try the Proxmox VE module on a real server.
- [ ] Replace the written test answer of Proxmox VE with a recorded one, without real names.
- [x] Try containers, failures and a cluster of Proxmox VE with real servers.
- [x] Review the pages with the RGAA grid. Done by the authors with version 4.1.2, see [accessibility.md](accessibility.md#reviewed-with-the-rgaa-grid).
- [ ] Test the pages with screen readers.
- [x] Add a module for the state of Linux machines: updates, restart, services, disks, certificates.
- [x] Add a module for chrony, the time server.
- [x] Add a module for WireGuard.
- [x] Try the modules for Linux machines, chrony and WireGuard on a real installation.
- [x] Add what an administration machine needs: the result of the daily check of [AIDE](install.md#aide), with the state of its machine, and the [backups of Proxmox VE](install.md#6-proxmox-ve). Runs of Ansible are left out: by default, it writes nothing that could be read afterwards.
- [ ] Try them on a real installation.
- [x] Show the machines together, apart from the services that they run.
- [x] Show on [one page](architecture.md#one-page-for-a-device) what several services know of the same device: its lease, its virtual machine, its state if it is a Linux machine and, without certainty, its VPN session.
- [ ] Try it on a real installation.
- [ ] Add a generic module, set by configuration, for simple JSON APIs.
- [x] Make the packages, the program and the image for 64-bit ARM processors too, for example for a Raspberry Pi. They come with version 0.6.0, tried on the [ARM machines](testing.md#arm-processors) of GitHub.
- [ ] Try them on a real Raspberry Pi.
- [ ] Keep the layout of the overview with the account rather than in the browser, so that it follows the reader from one device to another.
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
- [ ] Have someone who has never seen Faraman follow the installation guide.
- [ ] Read again the [European rules on the security of software](privacy.md#for-the-authors-of-faraman) if Faraman is ever sold, or offered with paid versions or paid updates.

## Later, if a use appears

- A page "To watch": a DHCP range almost full, an old backup, a certificate about to expire. It is read like the others, and sends nothing.
- More services, one at a time, each with an access that can only read:
  - TrueNAS, with its role `READONLY_ADMIN`;
  - Nextcloud, with the token made for monitoring;
  - Proxmox Backup Server, with the role `DatastoreAudit`;
  - Traefik, through its API;
  - dnsmasq, for its DHCP leases.
- History of the data. It would reveal the habits of the people on the network, so it needs its own study.
- SNMP and syslog sources.
- Updates with `dnf upgrade`. It needs a folder that a release of GitHub cannot hold, so a place to host it, and someone who uses it.
- The logo in authenticator applications. [2FAS](https://2fas.com/auth/your-branding/) and [Ente Auth](https://github.com/ente-io/ente/blob/main/mobile/apps/auth/docs/adding-icons.md) find it by the name "Faraman", in the catalogue that comes with the application: it must be proposed to each of them. It is not added to the QR code: [FreeOTP](https://github.com/freeotp/freeotp-android/blob/master/URI.md#image) reads the address of an image there, but the phone would then contact another site, and 2FAS ignores it.

## Left out

- Hosting Faraman on macOS or Windows. Any browser can already read it, Kea does [not run on Windows](https://kea.readthedocs.io/en/latest/arm/intro.html), and a Linux virtual machine does the job.
- Services that give no access limited to reading. A key of Jellyfin has all the rights of an administrator, and access to Docker [is close to being root](https://docs.docker.com/engine/security/#docker-daemon-attack-surface).
- Changing a service, sending alerts, and drawing measures over time. Other tools do this well.
