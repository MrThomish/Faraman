# Roadmap

What is planned, and what is left out on purpose. The order can change; nothing here has a date.

## Where the project stands

| Part | State |
| --- | --- |
| Kea DHCPv4 and OpenVPN modules | Tried on one real installation under the former name, Planier, with version 0.1.0, then with the package up to 0.3.0, and as Faraman 0.4.0 and 0.5.0, restart of the machines included |
| Proxmox VE module | Tried on one real server in December 2026: version 9.3.1, one host with virtual machines. Containers, clusters, other versions and failures are tested with made-up answers only. See [testing.md](testing.md#real-installation) |
| Linux machines module | Tried on four new systems in containers, checked on the supported ones by GitHub Actions, and tried on one real installation, where no update waited and no service had failed. See [testing.md](testing.md#state-of-linux-machines) |
| chrony module | Tried with four versions of chrony in containers, checked on the supported systems by GitHub Actions, and tried on one real installation, with version 4.6.1. See [testing.md](testing.md#chrony) |
| WireGuard module | Tried with three versions of its tools in containers, and with the WireGuard of the kernel on the supported systems by GitHub Actions. Tried on one real virtual machine, with made-up peers only. See [testing.md](testing.md#wireguard) |
| Accounts, groups and sessions in the interface | Creating an account, groups with different rights, and signing in with the second factor were tried on one real installation. So was blocking the first administrator. Resets, open sessions and lost access by e-mail are tested with made-up accounts only |
| Packages | Tested on the supported systems with made-up clients. On Debian and Ubuntu, `apt` was only tried with an imitation of the releases of GitHub. The change from 0.1.0 to the Debian package, then the updates to 0.3.0 and from 0.4.0 to 0.5.0, were done on one real installation, for the interface and the agents. Going back was done for one agent. The `.rpm` was not tried there |
| Assistant, `faraman setup` | Tested on the supported systems with made-up clients, and used on one real installation for the interface, Kea, OpenVPN and Proxmox VE, with version 0.4.0, then for an interface on port 443 and an agent of WireGuard, with version 0.5.0 |
| Interface in a container | Tested with Docker at each change, once by hand with Podman, not yet on a real installation nor with SELinux |
| QR code at account creation | Read back by a program at each change, and scanned with a phone on one real installation |
| Accessibility | Automatic checks only, see [accessibility.md](accessibility.md) |

## Next

- [x] Publish the first numbered version, 0.2.0, so that an installation can say what it runs. See [releasing.md](releasing.md).
- [x] Try the Proxmox VE module on a real server.
- [ ] Replace the written test answer of Proxmox VE with a recorded one, without real names. Try containers and a cluster on a real server if someone uses them.
- [ ] Test the pages with screen readers, and review them against the RGAA grid.
- [x] Add a module for the state of Linux machines: updates, restart, services, disks, certificates.
- [x] Add a module for chrony, the time server.
- [x] Add a module for WireGuard.
- [x] Try the modules for Linux machines, chrony and WireGuard on a real installation.
- [ ] Add what an administration machine needs: file integrity reports, Ansible runs, backups. Its content is still to be defined.
- [ ] Add a generic module, set by configuration, for simple JSON APIs.
- [ ] Publish a program for 64-bit ARM too, for example for a Raspberry Pi, as a second file of each version.
  - The code already compiles for ARM without any change, but it has never been run there.
  - It must be tested on a real ARM system before it is published. GitHub offers [ARM machines](https://docs.github.com/en/actions/reference/runners/github-hosted-runners) for this, free of charge for public repositories.
  - Until then, any computer with Go can build it: `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o faraman ./cmd/faraman`
- [ ] Keep the layout of the overview with the account rather than in the browser, so that it follows the reader from one device to another.
- [ ] Once the repository is public, let administrators manage the certificate of the web page in the interface. Today they [replace two files](install.md#to-finish) by hand.
  - See who signed it, for which names, and when it expires.
  - Have it signed by an authority of their choice. Faraman makes the key and a signing request to download, then checks the signed certificate and takes it. The private key never leaves the machine.
  - Go back to the certificate made during the installation. A bad certificate must not lock people out, so this also has to work without the pages.
  - Later, renew it automatically from an authority that offers ACME, such as an internal one. [`golang.org/x/crypto/acme`](https://pkg.go.dev/golang.org/x/crypto/acme) does it without a new dependency.
  - The certificates of the agents, and the authority that signs them, stay out of the pages: someone who takes over the interface could otherwise create false agents.

## Before the repository becomes public

- [x] Choose a licence: the GNU Affero General Public License, version 3 only. Version 0.3.0 and the earlier ones were made without one.
- [x] Check that the name is free: similar projects, trademarks, package names. The first one, Planier, was too close to an existing product: it became Faraman in version 0.4.0.
- [ ] Read again everything that becomes visible: code, whole history, branches, pull requests, issues, and logs of GitHub Actions. Done on 29 December 2026, nothing real was found. To do again for what was added since, just before opening.
- [ ] Turn on the private form that `SECURITY.md` names, in the settings of the repository. GitHub [only offers it](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configure-for-a-repository) to public ones.
- [x] Add `SECURITY.md`, `CONTRIBUTING.md` and a code of conduct, which ask people never to paste real names, addresses or logs.
- [ ] Ask ANSSI, the French cybersecurity agency, whether publishing Faraman needs a [declaration of a means of cryptology](https://cyber.gouv.fr/controle-relatif-un-moyen-de-cryptologie). Faraman encrypts its connections, and French law asks the supplier for one before supply, with some exceptions. Debian [made one](https://www.debian.org/legal/anssi.en.html).
- [ ] Read again the [European rules on the security of software](privacy.md#for-the-authors-of-faraman) if Faraman is ever sold, or offered with paid versions or paid updates.
- [ ] Protect the repository, the very day and before the key is given to GitHub. GitHub offers most of this to public repositories only:
  - `main`, with a [branch ruleset](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository): a pull request and the checks `code`, `windows`, `browser` and both `systems` are required, and the branch can be neither deleted nor rewritten. Leave the list of those who can bypass it empty: an application that acts in the name of the owner would pass too. Require no approval, because nobody can approve their own pull request and there is only one maintainer.
  - The tags `v*`, with a tag ruleset that forbids to move or delete them. Version 0.2.0 was published before versions were locked, so nothing else protects its tag.
  - Workflows of pull requests that come from a fork: [require approval for all external contributors](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository).
  - [Code scanning](https://docs.github.com/en/code-security/code-scanning/enabling-code-scanning/configuring-default-setup-for-code-scanning) with its default setup, and a look at the settings of secret scanning and push protection.
- [ ] Let `apt` install and update Faraman, with signed versions. The program part and the key are ready. They were tried separately, with an imitation of GitHub and another key, because `apt` cannot read a private repository and only the owner has the secret part. What remains, in this order:
  1. The very day: make the repository public, [give the key to GitHub](releasing.md#give-it-to-github), then make and publish a version as in [releasing.md](releasing.md#steps). From the opening to this version, the commands of the guide do not work yet.
  2. Look at the workflow "Published version", which installs this version from GitHub with the commands of the guide.
  3. Remove from `install.md`, `releasing.md` and `release.yml` what they say about a private repository.
- [ ] Show the logo when a link to the repository is shared. The very day, in the settings of the repository, part "Social preview", upload `.github/social-preview.png`. GitHub [only shows it](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/customizing-your-repositorys-social-media-preview) for public ones.
- [ ] Sign the published programs with [artifact attestations](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations). GitHub reserves them to public repositories, except for its Enterprise Cloud plan.
- [ ] Have someone who has never seen Faraman follow the installation guide.

## Later, if a use appears

- A page for one device: all that is known of a MAC or IP address in one place, its lease, its virtual machine and its VPN session.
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
- The logo in authenticator applications. [2FAS](https://2fas.com/auth/your-branding/) and [Ente Auth](https://github.com/ente-io/ente/blob/main/mobile/apps/auth/docs/adding-icons.md) find it by the name "Faraman", in the catalogue that comes with the application: it must be proposed to each of them, once the repository is public. It is not added to the QR code: [FreeOTP](https://github.com/freeotp/freeotp-android/blob/master/URI.md#image) reads the address of an image there, but the phone would then contact another site, and 2FAS ignores it.

## Left out

- Hosting Faraman on macOS or Windows. Any browser can already read it, Kea does [not run on Windows](https://kea.readthedocs.io/en/latest/arm/intro.html), and a Linux virtual machine does the job.
- Services that give no access limited to reading. A key of Jellyfin has all the rights of an administrator, and access to Docker [is close to being root](https://docs.docker.com/engine/security/#docker-daemon-attack-surface).
- Changing a service, sending alerts, and drawing measures over time. Other tools do this well.
