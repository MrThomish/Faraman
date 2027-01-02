# Tests

```sh
test -z "$(gofmt -l .)" && go vet ./...
go test -race ./...                              # modules, agents, accounts, pages
go build -o faraman ./cmd/faraman
sh scripts/deploy-test.sh ./faraman 1000         # complete installation, accounts and measures
cd e2e && npm ci && npx playwright test          # browser and accessibility
```

The checks of GitHub Actions run all of them, plus `staticcheck`, `gosec`, `govulncheck` and random inputs. `govulncheck` also runs once a month without any change.

## On GitHub

| When | What runs |
| --- | --- |
| Draft pull request | Nothing: it cannot be merged. To try one all the same, open Actions, then Checks, Systems or Proxmox VE, press "Run workflow" and choose its branch |
| Pull request ready for review, then each new commit | `ci.yml`, and `systems.yml` or `proxmox.yml` when what they test changes. A new commit stops the checks of the one before |
| Merge into `main` | `main.yml`. When the pull request was up to date with `main` and its checks passed, they have already read exactly these files, and do not run again. In any other case, and in case of doubt, `ci.yml` runs again. So it does after a change of `go.sum` or `ci.yml`, to fill the caches that all pull requests share |
| First day of the month, and before each version | `ci.yml` and `systems.yml`, whole |
| First day of the month | `proxmox.yml`, whole. A version does not wait for it |

The rules of the repository require eight checks before a merge into `main`, all from `ci.yml`: `code`, `windows`, `browser`, `arm`, and the `systems` of Ubuntu 24.04 and 26.04, both on an Intel or AMD processor and on an [ARM](#arm-processors) one. The other workflows must pass too when they run, but nothing blocks the merge by itself. After a version is published, `published.yml` installs it from GitHub, on both kinds of processors.

## Fixtures

`internal/module/*/testdata` holds files written by real servers, installed from the Debian archive in an isolated network with fictional clients:

- `leases-2.6.3.csv`, `leases-3.0.3.csv`: five new leases, a reservation, a renewal, a release and an address conflict.
- `status-2.6.14-*.log`, `status-2.7.10-*.log`: one client, in each status format. OpenVPN 2.7 writes the protocol before the address, which 2.6 does not.

`linux/testdata` holds what the programs of new systems answered, in containers started with systemd: `apt-*.txt` and `dnf-*.txt` with older packages installed on purpose, `failed-*.txt` with services made to fail. `linux_test.go` adds cut, damaged and unknown answers, and what `apt` and dnf say, or do not say, of a file that is closed to them. `aide-*.txt` are reports of AIDE: without a difference, with some, with a damaged configuration and without a reference. The test gives them to the very text of the service `faraman-aide@`, then reads its answer.

`chrony/testdata` holds what `chronyc` answered on a network made for the tests, with a made-up server, clients and faults: one file for each version from 4.5 to 4.9, then a pool, names that do not exist, a clock connected to the machine, a server that gives the time of its own clock, a list of clients turned off and a closed port, all with 4.6.1. The last one, `no-port.txt`, is the whole answer of the service `faraman-chrony@`.

`wireguard/testdata` holds the answers of the service `faraman-wireguard@`, with three versions of `wg` and tunnels made for the tests: one peer with a session, one never seen, one with a network behind it, and an interface without peer. These tunnels ran outside the kernel, with `wireguard-go`, which does not tell its port. All the keys were made for this, and none is private.

`proxmox/testdata/resources-9.json` was **not** recorded on a real server: it was written from the [source code](https://github.com/proxmox/pve-manager) of the API, versions 9.0.3 to 9.3.1. So were the answers about containers, clusters and minor versions in `proxmox_test.go`. They are to be replaced with recorded ones, without real names.

To support a new version, produce the same files with it and add its number to the tests.

## Real installation

In December 2026, Faraman was tried on one real installation, on Debian 13: first with a package built from `main` at commit 17d6dff, then with the package of version 0.3.0, whose SHA-256 checksum starts with `b47723c5`, then with that of 0.4.0, whose checksum starts with `0a0a1f1c`, installed with the guide and the assistant.

At the end of December, a draft of 0.5.0, whose checksum starts with `3c984df9`, was tried on the same installation, then on a new virtual machine for WireGuard. This draft was never published: the version that was holds many corrections since.

The published version 0.5.0, whose checksum starts with `edb86765`, replaced this draft on the same installation on 31 December 2026, the day it came out. It was tried on four machines: the interface on port 443, which also read Proxmox VE, and agents for Kea, OpenVPN, chrony and the state of Linux machines. No fault was found:

- The agents run as `faraman-agent`, and read their configuration and their certificates without any change.
- The installation restarted neither Kea, nor OpenVPN, nor chrony. After a restart of each machine, everything came back alone.
- In a browser, the four sources said "Data up to date".
- AIDE: every difference that came from Faraman was explained, and the files were those of the published package. New databases then showed no difference.

Ansible did the whole installation: the commands of the guide were not typed, nor the assistant used, with this version. Not tried there with it: many connections at the same time, the way back to 0.4.0, `apt` from GitHub, the number of lines that `auditd` writes, WireGuard. What was done in containers is under "[Before 0.5.0](#before-050)".

The table says what was looked at in detail, and with which version:

| | Tried for real | Automatic tests only |
| --- | --- | --- |
| Proxmox VE | Version 9.3.1, one host with virtual machines, read directly by the interface. Token with its own rights and the role `PVEAuditor`, certificate checked with the authority of the host. Machines, host, storage and network cards all matched the documentation of the installation | Containers, clusters and failures: tried [on servers made for this](#proxmox-ve). Versions 9.0 to 9.2: made-up answers only |
| Linux machines | With the draft of 0.5.0, three machines. On one of them, updates, services and disks were compared with `apt`, `systemctl` and `df`, while no update waited and no service had failed | An update that waits, a service that failed, the other systems |
| chrony | With the draft of 0.5.0, version 4.6.1 with `cmdport 0`, through the socket. What was shown matched `chronyc` | The other versions |
| WireGuard | With the draft of 0.5.0, a kernel 6.12, two interfaces and 1,001 peers, all made up, on a real virtual machine configured with the two assistants | A real device, a peer over IPv6, an interface that cannot be read |
| Kea and OpenVPN | Both agents, with each of these packages. With 0.3.0, leases and sessions are read, and the update neither changed nor restarted Kea and OpenVPN. The same with 0.4.0, whose installation neither changed nor restarted them either. After a restart of each machine, leases and sessions are read again without help | OpenVPN sessions after a restart of the VPN server alone, several servers on one machine |
| Accounts | Creating an account, groups with different rights, second factor with the QR code. With 0.4.0, the first administrator made by the assistant, a personal one made with a link, then the first one blocked | Resets, the first administrator let in again, open sessions, lost access by e-mail |
| Installation | The change from 0.1.0 to the Debian package, then the update to 0.3.0, for the interface and both agents. This update kept accounts, certificates and configuration. The assistant of 0.4.0, on the three machines, with port 443 given by hand afterwards. The update from 0.4.0 to the draft of 0.5.0, an interface of this draft with agents of 0.4.0, and the way back to 0.4.0 for the agent of Kea. Port 443 chosen in the assistant of the draft, on the new machine | Going back for the interface, the other systems and the `.rpm`, the container |
| AIDE | Rules equivalent to those of the guide, on the machines of the interface and of the agents: nothing is reported after a restart of the services. With the draft of 0.5.0, the rules exactly as the guide gives them, on the machine of WireGuard: nothing is reported about Faraman after a restart of the machine | None: the rules exactly as the guide gives them were tried by hand, in a container, with those of the two sockets: nothing is reported after their restart, and a change of their mode is |

The lines about Proxmox VE and accounts describe the trial of the first package. With 0.3.0, the overview showed both agents in this version with "Data up to date", and the same Proxmox VE was read without error.

## Before 0.5.0

On 31 December 2026, after a review of the whole repository, most parts of the program changed. They were then tried by hand, in containers started with systemd:

- On Debian 12 and 13, Ubuntu 24.04, AlmaLinux 9 and 10 and Fedora 45, with a real Kea, a real OpenVPN server and a real chrony: `scripts/systemd-test.sh` for the installation, the folder of OpenVPN created again, the update, the return and the removal. On Debian 13 and AlmaLinux 9, the installation by hand and the change to the package too. The kernel of this machine had no WireGuard: an imitation of `wg` answered in its place, and GitHub Actions does the same trials with the one of the kernel, on Ubuntu, Debian 13 and AlmaLinux 10.
- The updates that wait were compared with what `apt` and `dnf` say, with older packages installed on purpose. Updates, and those for security among them: 36 and 21 on Debian 13, 67 and 46 on Ubuntu 24.04, 33 and 27 on AlmaLinux 9, 31 and 27 on AlmaLinux 10, 45 and 20 on Fedora 45.
- OpenVPN with a password that is refused, without certificates of the clients, and with a network behind a client. Kea with reservations by address, by name and for the whole server, taken by another device or not.

- Attacks from a network of containers, the interface and the agent having the memory that their services allow, 256 and 128 MB. Four machines opened up to 6,000 connections each without finishing them, sent requests in advance without reading the answers, or forms without an end. The interface used up to 140 MB and still answered someone else, sometimes after 5 seconds. During the attack with forms, signing in only gave "try again later". Under the same attack, the agent answered the interface within a second. An agent and a Proxmox VE taken over were imitated too, with answers made to take as much memory as possible, and an account that opens 60 large pages at once and reads them slowly: up to 200 MB. Before the corrections, several of these attacks stopped the program.
- 60,000 DHCP leases: the agent used up to 107 MB, the interface 114, and the table came in 0.02 seconds a page.

The files that were then published were tried too, in the same kind of containers:

- On Debian 13, the update from the published package of 0.4.0, the way back, and the update again. Accounts and configuration stayed, and Kea and OpenVPN were read each time.
- On AlmaLinux 9 and 10 and Fedora 45, the `.rpm`: installation, update, return and removal.
- On Debian 12 and 13 and Ubuntu 24.04, `apt` with the real signature: it installed the package, and refused a changed index and a changed package.

Once published, this version was tried on a [real installation](#real-installation). Not tried with it: a real WireGuard device.

## Proxmox VE

On 31 December 2026, the module read a real Proxmox VE 9.3.1, installed for the test on machines of GitHub Actions, with the commands of the guide for the token. What it said was compared with what had been made:

- One host: containers that run or are stopped, virtual machines that run or are paused, a template, their network cards, storage.
- A token without rights, with a part of them, with a right to change something, expired, deleted, then replaced.
- The web service stopped then started, a host that does not answer then does again, and a restart of the host.
- A cluster of two hosts, with machines on both. When one was cut off, the page said so within 8 seconds, and the state of its machines became "No recent measure".
- The return of this host to the cluster. Its state and that of its machines were shown again 20 seconds after its start.
- Backups, which came after 0.5.0: a task for one container, then a task for a container and two virtual machines, one of which was locked, so that its backup failed. Each of the four had the right state and date. While a host of the cluster was off, those without a good backup became "Not known".

No fault was found. Not tried: backups made each week by the schedule of Proxmox VE or sent to Proxmox Backup Server, more tasks than Proxmox VE remembers, high availability, storage shared between hosts, network cards that carry several VLANs, another version.

`scripts/proxmox-test.sh` does all of this again. It installs Proxmox VE from [its own packages](https://pve.proxmox.com/wiki/Install_Proxmox_VE_on_Debian_13_Trixie) in one virtual machine, or in two for the cluster, then removes everything. It needs KVM, and 4 GiB of memory for each host. `proxmox.yml` runs both parts at the same time, in about 8 minutes:

```sh
CGO_ENABLED=0 go build -trimpath -o faraman ./cmd/faraman
sudo sh scripts/proxmox-test.sh ./faraman host          # then "cluster"
```

It takes the version that Proxmox distributes that day, so a new one is tried within a month. GitHub says that virtual machines inside its own are [possible but not guaranteed](https://docs.github.com/en/actions/concepts/runners/github-hosted-runners): a failure can come from there.

## State of Linux machines

In December 2026, the module was tried by hand on Debian 13, Ubuntu 24.04, AlmaLinux 10 and Fedora 45, in containers started with systemd, with the service of the agent and its real limits. Updates and their security share, services that failed, share of the disks compared with `df`, certificates in files and given by a service, lists that are missing: what was shown matched the system. `scripts/systemd-test.sh` checks the same on each system below.

| | Tried on a real system | Automatic tests with made-up files only |
| --- | --- | --- |
| Restart needed | A newer kernel, with a file added to the lists of `dpkg` beside a closed `/boot` | A newer kernel, on the five families of version numbers of Debian, Ubuntu, AlmaLinux, Fedora and Proxmox VE. The file `/run/reboot-required` |
| Disks | ext4, XFS, one mounted in a closed `/boot` | btrfs, network disks, other folders closed to the agent |
| Systems | The four above, Debian 12 and AlmaLinux 9 in containers, then Debian 13, AlmaLinux 10, Ubuntu 24.04 and 26.04 as whole machines with GitHub Actions | Those that are updated as an image, or unknown |

A hardened virtual machine then showed what these trials had missed: with a repository closed to the agent, "None" was shown for updates that nobody had counted. Each file and folder that `apt` 3.0 reads was then closed in turn on Debian 13, and the repositories and their lists on AlmaLinux 10 (dnf 4) and Fedora 45 (dnf 5). Each time, the agent said "Not known" and named the file.

Not tried: a host of Proxmox VE, btrfs and ZFS on a real disk.

On 2 January 2027, the reading of the network cards, which comes after 0.6.0, was tried by hand on Debian 13 in a container started with systemd, with the service of the agent and its real limits. The agent gave the address of the card that leads out of the container, and not that of a bridge made inside. `scripts/systemd-test.sh` then compared these addresses with those of the system, with GitHub Actions: on Ubuntu 24.04 and 26.04, in virtual machines with Debian 13 and AlmaLinux 10, and in containers with these two and Raspberry Pi OS. Not tried: Wi-Fi, cards grouped together, and a container of Proxmox VE.

### AIDE

On 31 December 2026, the reading of AIDE was tried by hand with the packages of Debian 12 (AIDE 0.18.3), Debian 13 (0.19.1) and Ubuntu 24.04 (0.18.6), in containers started with systemd. The daily check of the system ran three times: without a reference, then without a difference, then with four files that had been added, removed and changed. Each time, the agent gave this result. What the socket gives held no name of a file, and the user of the agent could not read the report by itself. `scripts/systemd-test.sh` does the same on Debian and Ubuntu, with a small folder to watch in place of the whole system: GitHub Actions ran it on Debian 13, Ubuntu 24.04 and Ubuntu 26.04 (0.19.2), on Intel or AMD and on ARM processors.

Not tried: a report on a whole system, a check that is running while the agent reads, and a real installation.

## chrony

In December 2026, the module was tried by hand with chrony 4.5 on Ubuntu 24.04, 4.6.1 on Debian 13, 4.8 on AlmaLinux 10 and 4.9 on Fedora 45, in containers started with systemd, with the service of the agent and the socket for the clients. Each followed a made-up server and served two clients. What was shown matched `chronyc`. Also tried: a source that does not answer, chrony stopped, the socket closed, and commands that would change the clock, sent as the user of the agent, which chrony refused. `scripts/systemd-test.sh` asks each system below for the time as a client does, then looks for this client in the answer of the agent. It does so with `cmdport 0` when the assistant configures the machine, and with the local port open when it follows the guide by hand.

In these containers chrony did not steer the clock, which is that of the host. Not tried: a real clock connected to the machine, a source that chrony calls wrong or too variable, clients that use NTS or IPv6.

## WireGuard

`scripts/systemd-test.sh` opens a tunnel between a made-up device and the WireGuard of the kernel, on each system below. The agent must then show the session, the real address, a peer never seen and the port. The script also checks that the private key and the preshared one are neither in what the socket and the agent give, nor in the page, its CSV file and the logs, and that the user of the agent cannot read WireGuard by itself.

In December 2026, an interface of version 0.4.0 was tried by hand with an agent of this version: it shows the peers, finds them and exports them, and says that the two versions differ.

In December 2026, a draft of 0.5.0 was tried by hand on a hardened virtual machine with Debian 13, `auditd` and AIDE. WireGuard answered within 1.3 seconds although the machine was emulated, its stop and its start were seen within 2 minutes, and the lines of `auditd` were counted for WireGuard and chrony. After a restart of the machine, everything came back alone, and AIDE named no file of Faraman. A service that is stopped is asked less and less often: on such a machine, WireGuard was asked again after 34, 62, 92, 124, then 121 seconds, and chrony after 34, 63, 94 and 185. The longest time of chrony, 5 minutes, was not waited for. The [rule for AIDE](install.md#if-aide-watches-the-machine) was tried there too: after a restart and a check of 50,153 files, nothing was said about Faraman.

Two interfaces of the kernel with 1,001 peers were then tried by hand, on an emulated machine and on a real virtual one. The check took 0.7 seconds, and the whole table was shown and saved as CSV. A peer over IPv6 was only seen on the emulated machine.

Not tried: a real device such as a phone, an interface that cannot be read.

## Page of a device

The rules that tie a lease, a virtual machine, a request to the time server and a Linux machine to the same device are in `internal/web/device_test.go`, with made-up data: the same name for two devices, two virtual machines with the same MAC address, an IP address that goes from one device to another, a lease that has ended, a source that cannot be read, and a reader who does not see every source. The browser tests go from a search to a device, then to its tables, in the demonstration.

Not tried: this page with the data of a real installation.

## Certificate of the pages

`scripts/deploy-test.sh` goes the whole way over HTTPS with the real program: the request, its signature with `openssl` by an authority that has another one above it, the trial, the certificate kept, then the original one brought back by the command line. At each step, `curl` trusts one authority only, as a browser would.

In December 2026, the same path was followed in Chromium 159, which knew the new authority and not the original one. After the import, the page came back through the new certificate, although the browser still held connections opened with the previous one. After a trial that was given up, the browser let people go on after its warning. After a certificate that was kept, then replaced with the original one, it refused without a button to go on, and the IP address of the machine still opened the pages.

Not tried: a real installation, an authority that is really used, such as that of Active Directory, step-ca or a public one, another browser than Chromium, an Apple device.

## Systems

The [list of systems](../README.md#supported-systems) comes from three kinds of tests. All follow [install.md](install.md) with a real Kea, a real OpenVPN server, a real WireGuard, a real chrony and, on Debian and Ubuntu, a real AIDE from the packages of the system, and made-up clients. The agent must then return the lease, both VPN sessions, the client of chrony and the state of the machine, with a service that was made to fail. An administrator also signs in and creates an account in the interface, to check that the service can write this file and nothing else, and that its log is kept apart.

| | Ubuntu 24.04 and 26.04 | Debian 13, AlmaLinux 10 | Debian 12, AlmaLinux 9, Fedora 45 |
| --- | --- | --- | --- |
| When | At each change | When the guide, the assistant, the service files, the reading of Linux machines, chrony or WireGuard, or these tests change, once a month, and before each version | By hand, in December 2026 |
| Where | The machine that GitHub Actions provides | A virtual machine made from the official image of the system | A container started with systemd |
| Where the package comes from | `apt`, from an imitation of the releases of GitHub | Debian: the same. AlmaLinux: a file | Debian: the same. The others: a file |
| Installation | 26.04: with the package. 24.04: by hand, then the change to the package | With the package | Fedora: with the package. The others: by hand, then the change to the package |
| Configuration | With the assistant after a package, by hand otherwise | With the assistant | The same as for Ubuntu |
| Update, return, removal | Yes | Yes | Yes |
| SELinux | Not used by this system | Enabled on AlmaLinux | Not covered |
| Restart | Only the folder of OpenVPN is created again | The whole machine | The container |
| Accounts | Yes | Yes, also after the restart | Yes |

The OpenVPN server of these tests writes its sessions every 2 seconds, where the service of the system does so every minute. The file, its rights and its format are the same.

`scripts/systemd-test.sh` does the installation and the checks. It installs services and replaces the configuration of Kea, so run it only on a machine made for tests:

```sh
sh scripts/build-release.sh
sudo TEST_MACHINE=yes sh scripts/systemd-test.sh install dist/*_amd64.deb
```

`dist/` holds the packages for both kinds of processors: on an ARM machine, write `arm64` in place of `amd64`.

`scripts/vm-test.sh` creates such a machine with KVM, runs the first script in it, restarts it, checks again, then updates and removes the package. Nothing is left afterwards.

With `apt`, the same script signs the packages with a key made for the test. The imitation holds those of both kinds of processors, as a version does, and `apt` must take the right one. The script checks that `apt` refuses a version without a signature, one signed with another key, and an index or a package changed afterwards. The imitation answers without encryption, from the machine itself. In December 2026, the exact commands of the guide were also run by hand on Debian 12 and 13, in containers without any network, where the addresses of GitHub led to an imitation over HTTPS. The real ones lead to the last published version: the workflow "Published version" tries them after each publication, on Debian 12 and 13, Ubuntu 24.04 and 26.04. It passed for 0.5.0, the first version with a signature.

The update from the published package of 0.4.0 to a draft of 0.5.0, then the way back, were tried by hand in December 2026, in containers with Debian 13: one for the interface, one for a real Kea, one for a real OpenVPN server, and a new one for chrony. The interface kept its accounts and its port, 443, which had been given by hand. Kea and OpenVPN were not restarted. An interface and an agent of the two versions understood each other in both directions. After the way back, the agent only started once the module for Linux machines was taken away from its configuration, as the guide says.

The [rules for AIDE](install.md#if-aide-watches-the-machine) were tried by hand in December 2026 with AIDE 0.19.1 on Debian 13, in a container started with systemd. The socket that gives the result of AIDE came later: for this one, AIDE only confirmed that the rule covers it. Sign-ins, a new file of the log and a restart of the interface or of an agent are no longer reported, while another mode on the log or an unknown file beside it still is.

With SELinux enabled, Faraman works without any setting. SELinux does not confine it further, since AlmaLinux has no rule for Faraman: the limits come from the service files.

## ARM processors

The table above is about Intel and AMD processors. For the 64-bit ones of ARM, GitHub lends [real ARM machines](https://docs.github.com/en/actions/reference/runners/github-hosted-runners), with Ubuntu:

| | Ubuntu 24.04 and 26.04 | Debian 13, Raspberry Pi OS, AlmaLinux 10 |
| --- | --- | --- |
| When | At each change | As the virtual machines of Debian and AlmaLinux |
| Where | The machine itself | A container started with systemd, with the kernel of the machine |
| What is done | The same as on Intel and AMD | The same as in the virtual machines. Only the container restarts, and SELinux is not covered |

At each change, the job `arm` also runs the tests of the code, `scripts/deploy-test.sh` and `scripts/image-test.sh` on such a machine. The browser tests are not done again: the pages are the same. Before a version is signed, its own program and image go through the two scripts there too.

These machines [offer no virtual machine](https://github.com/actions/runner-images/issues/14062), so `scripts/container-test.sh` starts a container in place of `scripts/vm-test.sh`. For Raspberry Pi OS, it holds the files of the last official image, "Lite", without what a Raspberry Pi does when it starts. This script gives the container all the rights over the machine: use one made for tests.

```sh
sh scripts/build-release.sh
install -D dist/faraman-dev-*-linux-arm64 next/faraman
sh scripts/build-packages.sh next/faraman 9.0.0 2026-12-28          # a later version, to try an update
sudo sh scripts/container-test.sh raspberry-pi-os dist/*_arm64.deb next/*_arm64.deb
```

In December 2026, the same steps were also followed by hand in an emulated ARM machine with the official image of Debian 13, its own kernel, and the limits of memory turned off as Raspberry Pi OS does: installation, restart of the whole machine, update, return and removal. All of them passed. systemd then keeps `MemoryMax=` in its settings but does not apply it, as the [guide](install.md#on-an-arm-processor) says.

The official image of Raspberry Pi OS was then started with its own kernel, 6.18, on an emulated Raspberry Pi 3: the package installs, the interface and the agent start with the filter of system calls and the reduced rights of their services, without the limits of memory, and both answer. The interface used 37 MB, the agent 15 MB. This showed that a machine without a battery for its clock was said to have started in 1970, now corrected.

Not tried: a real Raspberry Pi, Debian 12, AlmaLinux 9 and Fedora on ARM.

## Where the files come from

The workflow of a version checks each [attestation](releasing.md#the-attestation) with the command of the guide, before it creates the draft. Pull requests do not make any: they would stay for ever in a public log.

On 31 December 2026, the job that makes them was tried on GitHub with three made-up text files, which are still under [Attestations](https://github.com/MrThomish/Faraman/attestations). `gh` 2.107 and 2.68 accepted these files, without an account on GitHub. It refused a changed file, a file that was left out, and the right file with another branch, another workflow or another repository. Not tried yet: the job in a real version. The first one is 0.6.0.

## Container

`scripts/image-test.sh` follows [container.md](container.md) in a temporary folder: missing folders, assistant, start, sign-in, a new account, update and return, with an agent beside it on the machine. It also checks what the image holds, and what the service can do: its user, no capability, no writing but in the folder of the accounts, the authority out of sight. GitHub Actions runs it with Docker at each change.

```sh
sh scripts/build-release.sh
sudo sh scripts/image-test.sh dist/*-image-amd64.tar.gz dist/compose.yaml dist/faraman-dev-*-linux-amd64          # then "podman" to use Podman
```

It was run by hand in December 2026 with Podman 5.4.2 and podman-compose 1.3 on Debian 13, inside a container without control groups, so without the limit of memory. The first steps were also done there without root. A visitor from another network was seen with their own address by Docker, and with that of the network of Podman when it ran without root.

SELinux, the log driver `journald`, Docker without root and a restart of the machine were not tried.

## Browsers

GitHub Actions runs the browser tests in Chromium. In December 2026 they were also run by hand in Firefox and in WebKit, the engine of Safari, as supplied by Playwright. All of them passed, except saving a table as CSV in WebKit: this test version starts no download, even from a page made of a single link. Safari itself was not tried.

## Mail server

`scripts/deploy-test.sh` sends messages to an imitation of a mail server, over TLS. In December 2026 they were also sent by hand to a real Postfix 3.10 on Debian 13, over STARTTLS, with an account checked by Dovecot. No server of a mail provider was tried.

## Targets

| Measure | Target | Prototype, 1,000 leases |
| --- | --- | --- |
| Memory of the interface | under 100 MiB | 29 MiB, peak 80 MiB when someone signs in |
| Memory of an agent | under 30 MiB | 18 MiB (DHCP), 14 MiB (VPN), 16 MiB (Linux). Once an hour, apt or dnf adds 90 to 164 MB for a few seconds |
| Table of 1,000 leases | under 1 s | 0.1 s |

Measured by `scripts/deploy-test.sh` on a 4-core cloud machine, everything on the same host. The time is that of the server, without display by the browser.

The memory is that of the program, `VmRSS` in `/proc/PID/status`. `systemctl status` shows more, because systemd reads [`memory.current`](https://docs.kernel.org/admin-guide/cgroup-v2.html#memory-interface-files), which also counts the files that Linux keeps in memory for the service. On a real machine with WireGuard, an agent was at 70 MiB in this way: 9 for the program and 61 for files. The limit `MemoryMax=` applies to the whole, but Linux frees these files first, and only stops a program when this is not enough.
