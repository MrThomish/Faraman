# Installation

> Prototype: at each change, `scripts/deploy-test.sh` and `scripts/systemd-test.sh` run this procedure on a single machine. Version 0.5.0 and earlier ones were also tried on [one real installation](testing.md#real-installation), on Debian 13, within the limits written there.

On GitHub, this guide follows the branch `main`, and can describe what the [last version](https://github.com/MrThomish/Faraman/releases/latest) does not have yet: it is what the [changelog](../CHANGELOG.md) lists above that version. Each package brings the guide of its own version, `/usr/share/doc/faraman/install.md`.

You need one machine for the interface, and an agent on each machine where Kea, OpenVPN, WireGuard or chrony runs, or whose own state you want to see. In short:

1. [Install the program](#1-install-the-program) on each machine: a few commands to copy.
2. [Configure it with the assistant](#2-configure-with-the-assistant), `faraman setup`: first the interface, then each agent.

The interface can also run [in a container](container.md), for those who already use Docker or Podman.

Everything after that is for those who prefer to do it by hand, or who change something later. If something does not work, see [Troubleshooting](#troubleshooting). Commands below are run as root unless stated otherwise.

## 1. Install the program

It is the same on every machine, for Linux on a 64-bit processor, Intel, AMD or ARM. Debian 13 is the recommended system; the others that were tried are in the [README](../README.md#supported-systems). For a Raspberry Pi, or another machine with an ARM processor, first read [On an ARM processor](#on-an-arm-processor).

### With apt

For Debian and Ubuntu.

```sh
apt install ca-certificates curl          # what the next command needs
curl -fsSLo /etc/apt/sources.list.d/faraman.sources https://github.com/MrThomish/Faraman/releases/latest/download/faraman.sources
chmod 644 /etc/apt/sources.list.d/faraman.sources    # apt reads it as another user, whatever the umask of root
apt update                                # reads the last version, and checks its signature
apt install faraman
faraman version                           # must answer: faraman, then the number of the last version
```

The file `faraman.sources` tells `apt` where the versions are, and holds the public key that checks them. From then on, `apt upgrade` updates Faraman too, and refuses any version that is not signed with this key. Its name is "Faraman packages", and its fingerprint:

```
E14D 2542 F89D 4A56 862A  6D60 3538 697B FA15 CD74
```

The machine must be able to open `github.com` and `release-assets.githubusercontent.com`, over HTTPS. If it cannot, use a downloaded package.

### With a downloaded package

For AlmaLinux and Fedora, and for a Debian or Ubuntu machine that cannot reach GitHub. Open the [releases](https://github.com/MrThomish/Faraman/releases) in a browser. Download `SHA256SUMS` and the package of your system, and copy both to `/tmp` on each machine. The number of the version may differ from the one written here, and an [ARM processor](#on-an-arm-processor) has files of its own.

On Debian and Ubuntu:

```sh
cd /tmp
sha256sum --check --ignore-missing SHA256SUMS     # must answer: faraman_0.6.0_amd64.deb: OK
apt install ./faraman_0.6.0_amd64.deb             # the ./ matters: it says that this is a file
faraman version                                   # must answer: faraman 0.6.0
```

`apt` may add the notice "Download is performed unsandboxed as root". The package is installed all the same: the user `_apt`, which `apt` uses to read files, could not open this one, so root read it instead. This happens when the file, or its folder, is closed to other users, as on a machine where root creates files with the umask 027.

On AlmaLinux and Fedora:

```sh
cd /tmp
sha256sum --check --ignore-missing SHA256SUMS     # must answer: faraman-0.6.0-1.x86_64.rpm: OK
dnf install ./faraman-0.6.0-1.x86_64.rpm          # the ./ matters: it says that this is a file
faraman version                                   # must answer: faraman 0.6.0
```

If the first answer is not `OK`, the file is damaged or is not the published one: do not install it. This check shows that the download is complete, not who made it. For that, download `SHA256SUMS.asc` and `faraman.asc` too, then:

```sh
gpg --import faraman.asc                          # the public key of the packages
gpg --verify SHA256SUMS.asc SHA256SUMS            # must answer: Good signature from "Faraman packages"
```

The fingerprint that it shows must be the one given in [With apt](#with-apt). It also warns that the key is not certified, which is normal: nobody told `gpg` to trust it. The `.rpm` itself holds no signature, so `dnf` may say that it skipped the "OpenPGP checks".

### Where a file comes from

This check is optional, and `apt` does not do it. The signature says that the owner of the key approved a file. From version 0.6.0 on, GitHub also attests that it was built on its own machines, by the workflow of this repository, from a commit that everyone can read. A file made elsewhere is refused, even with a stolen key.

It needs [GitHub CLI](https://cli.github.com/), the program `gh`, 2.68 or later. The one of Debian 13 and Ubuntu 26.04 is older. You can do it on any computer, Windows included, rather than on the machine to install. An account on GitHub is not needed. Download the file to check and `faraman-X.Y.Z.sigstore.json` from the same version, then, in their folder, with the number of this version in place of both `X.Y.Z`:

```sh
gh attestation verify faraman_X.Y.Z_amd64.deb --bundle faraman-X.Y.Z.sigstore.json --repo MrThomish/Faraman --signer-workflow MrThomish/Faraman/.github/workflows/release.yml --source-ref refs/heads/main
```

It must answer `Verification succeeded!`. If it answers `Error`, do not install the file. The same command checks any file of the version, and the installed program, `/usr/bin/faraman`.

### On an ARM processor

Such as that of a Raspberry Pi. **The versions before 0.6.0 have no file for ARM.**

The system must be a 64-bit one, which not every Raspberry Pi has. On Debian, Ubuntu and Raspberry Pi OS, this command must answer `arm64`:

```sh
dpkg --print-architecture
```

On AlmaLinux and Fedora, `uname -m` must answer `aarch64`. If it is another answer, for example `armhf`, install the 64-bit version of the system: Raspberry Pi gives the [list of the models](https://www.raspberrypi.com/software/operating-systems/) that can run it.

With `apt`, nothing else changes: the commands above install the right package. In the other commands of this guide, the names of the files change:

| Written in this guide | On an ARM processor |
| --- | --- |
| `faraman_0.6.0_amd64.deb` | `faraman_0.6.0_arm64.deb` |
| `faraman-0.6.0-1.x86_64.rpm` | `faraman-0.6.0-1.aarch64.rpm` |
| `faraman-0.6.0-linux-amd64` | `faraman-0.6.0-linux-arm64` |

**On Raspberry Pi OS, turn on the limits of memory.** The services of Faraman may only use a part of the memory, so that an attack on the interface cannot take the memory of the other services. Raspberry Pi OS leaves these limits [off by default](https://github.com/raspberrypi/linux/issues/6980), for every service. Faraman works without them, with [its own limits](architecture.md#security) only. To see whether they are on:

```sh
grep -w memory /sys/fs/cgroup/cgroup.controllers || echo "the limits are off"    # they are on if it shows a line that holds "memory"
```

To turn them on, add a setting at the end of the only line of this file, then restart the machine:

```sh
cp /boot/firmware/cmdline.txt /boot/firmware/cmdline.txt.before    # a copy, to go back
sed -i '1s/$/ cgroup_enable=memory/' /boot/firmware/cmdline.txt    # adds the setting
cat /boot/firmware/cmdline.txt                                     # must show one line, that ends with it
systemctl reboot                                                   # restarts the machine
```

### What the package creates

It starts nothing, and restarts nothing. But when [`needrestart`](https://manpages.debian.org/trixie/needrestart/needrestart.1.en.html) is installed, `apt` calls it after each installation or removal: it may then restart, or offer to restart, any service that waits for it since an earlier update, Kea and OpenVPN included. To only list them, write `NEEDRESTART_MODE=l` before the command, for example `NEEDRESTART_MODE=l apt install faraman`.

The package creates:

| What | Where |
| --- | --- |
| The program | `/usr/bin/faraman` |
| The users that run it, without a password | `faraman` for the interface, `faraman-agent` for an agent |
| The folder of the configuration, still empty | `/etc/faraman` |
| The folder of the accounts and of the certificate made in the interface, used by the interface only | `/var/lib/faraman` |
| Two services, disabled: the interface and the agent | `faraman` and `faraman-agent` |
| Sockets, disabled, for agents that read [chrony](#chrony), [WireGuard](#wireguard) or, on Debian and Ubuntu, the result of [AIDE](#aide) | `faraman-chrony.socket`, `faraman-wireguard.socket` and `faraman-aide.socket` |
| How long the log of sign-ins is kept: 180 days | `/etc/systemd/journald@faraman.conf` |
| Examples of configuration | `/usr/share/faraman` |

### Without a package

For another Linux system with systemd. Download `faraman-0.6.0-linux-amd64` and `SHA256SUMS`, and the archive "Source code", which holds the folder `packaging/`. In the folder where they are:

```sh
sha256sum --check --ignore-missing SHA256SUMS                      # must answer: faraman-0.6.0-linux-amd64: OK
install -m 755 faraman-0.6.0-linux-amd64 /usr/local/bin/faraman    # copies it and makes it executable
faraman version                                                    # must answer: faraman 0.6.0
```

Then create what the package would have created, from the folder of the source code:

```sh
useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin faraman          # runs the interface
useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin faraman-agent    # runs an agent
install -d -m 750 -o root -g faraman /etc/faraman
install -d -m 700 -o faraman -g faraman /var/lib/faraman
install -m 644 packaging/faraman*.service packaging/faraman*.socket /etc/systemd/system/
install -m 644 packaging/journald@faraman.conf /etc/systemd/
install -d /usr/share/faraman
install -m 644 packaging/*.json packaging/agent-*.conf /usr/share/faraman/
id -u _chrony > /dev/null 2>&1 || sed -i 's/^User=_chrony/User=chrony/' /etc/systemd/system/faraman-chrony@.service    # its user has this name outside Debian
systemctl daemon-reload
```

If `sudo faraman` answers "command not found", `sudo` leaves this folder out: write `/usr/local/bin/faraman` in full.

### Or build it

You need git, [Go](https://go.dev/dl/) 1.27, and the tools `dpkg-deb` and `rpmbuild`, which come with `apt install dpkg rpm` on Debian and Ubuntu. The first command copies the repository, the second one selects the version, and the last one writes the same files in `dist/`:

```sh
git clone https://github.com/MrThomish/Faraman.git && cd Faraman
git checkout v0.6.0
sh scripts/build-release.sh final
```

It makes the files for both kinds of processors, whatever that of your computer. With the version of Go given in the notes of the release, the programs have the same checksums as the published ones. To use exactly that one, write for example `GOTOOLCHAIN=go1.27.5` before `sh`. The packages hold these very programs. Their own checksum also depends on the version of `dpkg-deb` or `rpmbuild`.

## 2. Configure with the assistant

`faraman setup` asks a few questions in the terminal. Press Enter to accept the answer between brackets, and Ctrl+C to give up: nothing is written before you have seen a summary. It never replaces a file, so it refuses a machine that is already configured.

### The interface, first

On the machine of the interface, as root:

```sh
faraman setup               # with a screen reader: faraman setup -qr=false
```

Choose the interface, then answer:

| Question | To know before |
| --- | --- |
| Address of Faraman | The name or the IP address that people will type in their browser. The certificate is made for it. Then the [port](#the-port): 8443, or 443, which people do not have to type. |
| Services to read | For each machine: what to read on it, Kea, OpenVPN, WireGuard, chrony, the state of Linux itself or several of them, and its address. For Proxmox VE, which needs no agent, first create the [token](#6-proxmox-ve) and copy the certificate of its authority to this machine, both as in section 6. |
| Options | All are off, Enter skips them: [lost access by e-mail](#lost-access-by-e-mail-optional), who is responsible for the data, whom to contact. |
| First administrator | A password of at least 15 characters, then a QR code to scan with an authenticator application. |

The assistant creates the certificates, the configuration and the account, then starts Faraman. It ends with what remains to do, with the exact commands for your machines.

### Then each agent

For each machine, the first step made one file that ends with `.faraman`. It holds the certificate and the key of this agent: copy it only by a means that nobody else reads, such as `scp`. For example, from the machine of the interface:

```sh
scp /root/faraman-authority/dhcp.faraman root@192.0.2.10:/root/
```

If `root` cannot sign in over SSH there, copy the file with your own account and give its place to the next command. If the two machines do not reach each other, which is common on a divided network, run this from a third one that reaches both. With [`-3`](https://man.openbsd.org/scp#3), the file passes through it without being kept there:

```sh
scp -3 root@192.0.2.5:/root/faraman-authority/dhcp.faraman root@192.0.2.10:/root/     # from the interface to the agent
```

On the machine of the agent, once the package is installed:

```sh
faraman setup /root/dhcp.faraman
```

If the agent runs on the machine of the interface itself, give `127.0.0.1` as its address in the first step. There is nothing to copy: run `faraman setup /root/faraman-authority/dhcp.faraman` there.

The assistant finds the files of Kea or OpenVPN, gives the agent the right to read them and nothing else, checks, and starts it. For the state of Linux, it asks which certificates to watch: see [Linux machines](#linux-machines). For chrony, it asks whether to show the machines that take their time from it: see [chrony](#chrony). For WireGuard, it asks nothing: see [WireGuard](#wireguard) to give names to the peers. An OpenVPN server that has just started writes its first sessions after a minute: until then, its file is empty and shown as "unsupported".

Then open TCP port 9443 of this machine to the interface only.

### To finish

- **Put the authority away.** Move the folder `/root/faraman-authority` to a safe place, away from the machine of the interface. Its file `ca.key` can create access to all agents. You need it to add an agent, and to [renew the certificates](#renew-the-certificates) before their end, after 825 days.
- **Keep a copy** of `/etc/faraman` and of `/var/lib/faraman`, on the machine of the interface, **in two different places**. The second one holds the accounts, which cannot be read without the key that is in the first one. If you keep [a certificate made in the interface](#the-certificate-of-the-pages), its private key is in the second one too, and is not encrypted.
- **Create your own account.** See [Accounts, in the browser](#accounts-in-the-browser).
- **Tell your browser about the certificate**, or it warns you at each visit. Either:
  - use a certificate from an authority that it already trusts: see [The certificate of the pages](#the-certificate-of-the-pages);
  - or accept the warning, after comparing the SHA-256 fingerprint that the browser shows with that of `openssl x509 -in /etc/faraman/web.crt -noout -fingerprint -sha256`;
  - or import `/etc/faraman/ca.crt`. **This authority is not limited to Faraman**: whoever gets its `ca.key` can then imitate any site for this browser. Only import it once `ca.key` is in a safe place.

**Memory.** `systemctl status faraman-agent` can show 70 MB or more for a program that uses 10 to 20: systemd also counts the files that Linux keeps in memory for this service, to read them again faster. Linux gives this memory back when something needs it, and [before it stops anything](https://docs.kernel.org/admin-guide/cgroup-v2.html#memory-interface-files) for reaching the limit of the service. The usual limits were enough for [60,000 DHCP leases](testing.md#before-050), about the most that the interface [accepts from an agent](contract.md#limits).

### To add a machine later

The assistant does not change an existing configuration. To read one more thing on a machine that already has an agent, see [Linux machines](#linux-machines), [chrony](#chrony) and [WireGuard](#wireguard). For a new machine, with the folder of the authority at hand, create the certificate of the new agent as in section 3, configure its machine as in sections 4 and 5, and add it to `sources` in `/etc/faraman/faraman.json`. If the interface had no agent until then, it also needs its own certificate and the section `agent_tls` of the example. Then check and restart, as in section 7. A new source is seen by the administrators, and by the groups that see everything: give it to the others in **Administration**, **Groups**.

## 3. By hand: the certificates

Sections 3 to 7 do by hand what the assistant does.

Do this on a trusted machine, ideally one that is neither the interface nor an agent. `ca.key` can create access to all agents: keep it there and back it up.

```sh
faraman pki init      -dir pki
faraman pki interface -dir pki
faraman pki web       -dir pki -name web  -hosts faraman.example.org
faraman pki agent     -dir pki -name dhcp -hosts 192.0.2.10
faraman pki agent     -dir pki -name vpn  -hosts 192.0.2.20
```

`-hosts` must hold the name or address that is used to connect. Certificates last 825 days, the authority 10 years. The web certificate can come from another authority that your browsers already trust, now or [later, in the interface](#the-certificate-of-the-pages).

| Machine | Files to copy to `/etc/faraman` |
| --- | --- |
| Interface | `ca.crt`, `faraman-interface.crt`, `faraman-interface.key`, `web.crt`, `web.key` |
| Agent `dhcp` | `ca.crt`, `dhcp.crt`, `dhcp.key` |
| Agent `vpn` | `ca.crt`, `vpn.crt`, `vpn.key` |

## 4. By hand: on every machine

After copying the files, and again after each file that you add there, let Faraman read them, and nobody else:

```sh
chown root:faraman /etc/faraman/*
chmod 640 /etc/faraman/*
```

An agent on the machine of the interface has another user, and its service hides the files that only the interface needs, under the names used in this guide: `users.key`, `web.key`, `faraman-interface.key`, `pve-token` and `mail-password`. If you give one of them another name, hide it as well: run `systemctl edit faraman-agent`, and write `InaccessiblePaths=-/etc/faraman/NAME` under a line `[Service]`.

## 5. By hand: the agents

Copy the example that fits, then replace its addresses with yours:

| The agent reads | Example, in `/usr/share/faraman` |
| --- | --- |
| Kea | `agent-dhcp.json` |
| OpenVPN | `agent-vpn.json` |
| The state of a Linux machine | `agent-linux.json` |
| chrony | `agent-chrony.json` |
| WireGuard | `agent-wireguard.json` |

```sh
install -m 640 -o root -g faraman /usr/share/faraman/agent-dhcp.json /etc/faraman/agent.json    # here, beside Kea
nano /etc/faraman/agent.json
```

A machine has a single agent. If it reads several things, copy one example, and put the modules of the others in the same list `modules`.

The agent must be allowed to read the files of the service, and nothing else. For the state of a [Linux machine](#linux-machines), for [chrony](#chrony) and for [WireGuard](#wireguard), see below.

**Kea.** Its files belong to a group named `_kea` on Debian, and `kea` on AlmaLinux and Fedora. Check with `ls -ld /etc/kea /var/lib/kea`, then run `systemctl edit faraman-agent` and write the name you saw:

```ini
[Service]
SupplementaryGroups=_kea
```

**OpenVPN.** The server creates its status file with mode 0600, in a folder that only root can enter. Let systemd create both first, with the right group. OpenVPN then keeps them as they are, because it opens an existing file without changing its mode. In `/etc/tmpfiles.d/10-faraman-openvpn.conf`, for a server named `server`:

```
d /run/openvpn-server 0710 root faraman -
f /run/openvpn-server/status-server.log 0640 root faraman -
```

Keep the `10-` prefix. The packages of Debian, AlmaLinux and Fedora already set this folder in `openvpn.conf`, and systemd only keeps the first line for a path, in the order of file names. With a later name, the agent would lose its access at the next restart of the machine.

Apply it with `systemd-tmpfiles --create /etc/tmpfiles.d/10-faraman-openvpn.conf`. OpenVPN is neither changed nor restarted.

Check, as the user of the agent, then start. For Kea, replace `_kea` if its group has another name:

```sh
runuser -u faraman-agent -g faraman -G _kea -- faraman agent -config /etc/faraman/agent.json -check   # Kea
runuser -u faraman-agent -g faraman -- faraman agent -config /etc/faraman/agent.json -check           # OpenVPN, Linux machines, chrony, WireGuard
systemctl daemon-reload
systemctl enable --now faraman-agent
```

Open TCP port 9443 of the agent to the interface only.

### Linux machines

An agent can also show the state of the machine on which it runs: updates that wait, restart needed, services that failed, space on the disks, certificates about to expire. It also gives the MAC addresses of its network cards, so that Faraman shows on one page the machine, its lease and its virtual machine. It installs nothing, downloads nothing and restarts nothing: this remains yours to do. It has been tried on all the [supported systems](../README.md#supported-systems).

**On a machine that already has an agent**, for example beside Kea. The first command gives the service of the agent three more rights, which the file itself explains. The second one opens the configuration: add this line to the list `modules`, after a comma.

```sh
install -D -m 644 /usr/share/faraman/agent-linux.conf /etc/systemd/system/faraman-agent.service.d/linux.conf
nano /etc/faraman/agent.json
```

```
{ "id": "linux", "type": "linux", "settings": {} }
```

Then check, and restart the agent. Nothing changes on the machine of the interface.

```sh
runuser -u faraman-agent -g faraman -- faraman agent -config /etc/faraman/agent.json -check     # must say "linux: ok"
systemctl daemon-reload
systemctl restart faraman-agent
```

Beside Kea, this check says that its files cannot be read, unless you add `-G _kea` after `-g faraman`, as above. Whoever sees this source in Faraman then also sees the state of its machine, since rights are given by source.

**On a new machine**, run the first command as well, with the example `agent-linux.json`. The assistant does it by itself.

**Certificates.** The setting `certificates` is a list of files, of patterns, or of addresses to ask. Without it, the agent watches those of Faraman, `/etc/faraman/*.crt`:

```
"settings": { "certificates": ["/etc/faraman/*.crt", "/etc/ssl/certs/web.example.org.pem", "127.0.0.1:443"] }
```

Prefer an address when the agent cannot open the file, as with the folder of certbot, which only root can enter. Do not give it a group that also opens private keys, such as `ssl-cert` on Debian. An address also shows what the service really uses, which is still the old certificate if nobody restarted it. For Faraman itself, `127.0.0.1:8443` shows the certificate that its pages use, also when it was made in the interface. The agent asks each address every 10 minutes, and the service may write a line in its log each time.

**Lists of packages.** The updates that wait are those of the lists already on the machine. AlmaLinux and Fedora download them by themselves. Debian does not, unless you asked for it: after 7 days, Faraman says that the lists are old. To download them every day, without installing anything:

```sh
echo 'APT::Periodic::Update-Package-Lists "1";' > /etc/apt/apt.conf.d/10periodic
chmod 644 /etc/apt/apt.conf.d/10periodic      # apt reads it as another user, whatever the umask of root
```

The agent must be able to read the settings of `apt` or `dnf`, as any user can by default. Otherwise they leave out the repositories that they cannot read, so Faraman says "Not known" and names the file, rather than giving a wrong number. Files created by root with the umask 027 are in this case. Open the file, unless it holds a password:

```sh
chmod 644 /etc/apt/sources.list.d/example.sources
```

With `apt`, the password of a repository or of a proxy belongs in a file of [`/etc/apt/auth.conf.d/`](https://manpages.debian.org/trixie/apt/apt_auth.conf.5.en.html), which Faraman does not need to read. For another file that must stay closed, let only the agent read it: `chgrp faraman FILE && chmod 640 FILE`.

**A hardened machine.** Where only root can enter `/boot`, as the [guide of ANSSI](https://messervices.cyber.gouv.fr/documents-guides/linux_configuration-en-v2.pdf) advises (R29), Debian, Ubuntu and Proxmox VE still tell whether a newer kernel waits for a restart, because the agent finds the kernels in the lists of the packages. On AlmaLinux and Fedora, it is then "Not known". The space of `/boot/efi` is not known either. Neither is a reason to open `/boot`.

**What is held back.** Updates that `apt-mark hold` or `excludepkgs=` keep away are counted apart, and never shown as "None". One case escapes it: on AlmaLinux, the versions locked with `dnf versionlock` are counted as updates that wait, because dnf 4 does not name them in its answers.

**What it does not see:** a service that still uses the old version of a library after an update, a repository whose list was never downloaded, the updates of Flatpak, Snap or containers, the disks of the network, and the health of the disks themselves.

#### AIDE

[AIDE](https://aide.github.io/) compares the files of a machine with a reference, and reports those that changed. On Debian and Ubuntu, its package does it each night. The module for Linux machines can show the result: how many files were added, removed or changed since the reference, when the last check took place, and whether it went to its end. A check that no longer runs is then as visible as a difference. Faraman neither starts a check nor changes the reference. This has been tried with the packages of Debian 12 and 13, Ubuntu 24.04 and 26.04. On AlmaLinux and Fedora, AIDE is installed and started in another way, which Faraman does not read.

AIDE must already work on the machine, with its reference in `/var/lib/aide/aide.db`. [`aideinit`](https://manpages.debian.org/trixie/aide-common/aideinit.8.en.html) makes the first one.

The report names the files of the machine and gives their checksums, so the agent does not get it. As for chrony, systemd opens a socket to the group `faraman`: whoever connects gets the numbers and the dates, never the name of a file, and nothing else can be asked. AIDE is neither changed nor started. The assistant does all this if you answer yes to "Show the result of AIDE?". By hand, on a machine that already shows its state:

```sh
systemctl enable --now faraman-aide.socket
nano /etc/faraman/agent.json
```

Give the socket to the module, beside its other settings:

```
{ "id": "linux", "type": "linux", "settings": { "aide_socket": "/run/faraman-aide.sock" } }
```

Then check and restart the agent, as above. The agent keeps each answer for 15 minutes.

**What the numbers mean.** They are those of the last check. An update of the system changes many files, and the page says when packages last changed, to compare with the date of the reference. A difference that you accepted is counted until the check that follows a new reference. Only the report says which files these are: `less /var/log/aide/aide.log`, as root on the machine. If this machine also has to ignore what Faraman itself changes, see [If AIDE watches the machine](#if-aide-watches-the-machine).

To stop, take `aide_socket` away, restart the agent, then run `systemctl disable --now faraman-aide.socket`.

### chrony

An agent beside the time server chrony shows whether the clock of its machine is right, by how much it can be wrong, and the sources that chrony follows. If you want it, it also shows the machines that ask chrony for the time. It has been tried with chrony 4.3, 4.5, 4.6.1, 4.8 and 4.9, which come with Debian 12, Ubuntu 24.04, Debian 13, AlmaLinux 9 and 10, and Fedora 45.

**On a machine that already has an agent,** add this line to the list `modules` of `/etc/faraman/agent.json`, after a comma. The clock and the sources need no right, unless [the local port of chrony is closed](#when-the-local-port-is-closed-or-to-see-who-asks-for-the-time).

```
{ "id": "time", "type": "chrony", "settings": {} }
```

Then check, and restart the agent. Nothing changes on the machine of the interface.

```sh
runuser -u faraman-agent -g faraman -- faraman agent -config /etc/faraman/agent.json -check     # must say "time: ok"
systemctl restart faraman-agent
```

#### When the local port is closed, or to see who asks for the time

The agent asks chrony through a port that only this machine can reach, UDP 323. It is closed if `/etc/chrony/chrony.conf` holds `cmdport 0`, which is often advised to harden a machine: Faraman then says that chrony does not answer. And this port never gives the list of the machines that ask for the time.

chrony also has a socket of its own, but who can open that one can change the clock, so the agent does not get it. Instead, systemd opens another socket to the group `faraman`: whoever connects gets the state of the clock, the sources and the clients, and nothing else can be asked. chrony is neither changed nor restarted, and `cmdport 0` can stay. The assistant does all this by itself.

```sh
install -D -m 644 /usr/share/faraman/agent-socket.conf /etc/systemd/system/faraman-agent.service.d/socket.conf    # lets the agent open a socket
systemctl daemon-reload
systemctl enable --now faraman-chrony.socket
```

Then give the socket to the module, check and restart as above:

```
{ "id": "time", "type": "chrony", "settings": { "socket": "/run/faraman-chrony.sock" } }
```

**The machines that ask for the time** are only shown if you add the setting `clients`. Their list holds addresses and times: read [privacy.md](privacy.md) first.

```
{ "id": "time", "type": "chrony", "settings": { "socket": "/run/faraman-chrony.sock", "clients": true } }
```

chrony keeps this list in memory: it starts again from nothing when chrony restarts, and holds [up to 4,096 addresses](https://chrony-project.org/doc/4.8/chrony.conf.html) by default. With the setting `noclientlog`, there is none.

To go back to the local port, take both settings away, restart the agent, then run `systemctl disable --now faraman-chrony.socket`.

### WireGuard

An agent on the machine of a WireGuard server shows its peers: who has a session, since when, from which address, and how much was exchanged. It has been tried with the versions 1.0.20210914, 1.0.20250521 and 1.0.20260223 of `wireguard-tools`, which come with Debian 13 and Ubuntu 24.04, AlmaLinux 10 and Fedora 45.

Linux gives these figures only to programs that can also change the network, and with them the private key. So the agent does not ask by itself. systemd opens a socket to the group `faraman`: whoever connects gets the answers to a few fixed questions, none of them about a private or preshared key. WireGuard is neither changed nor restarted.

```sh
apt install wireguard-tools                                                                                       # AlmaLinux, Fedora: dnf install wireguard-tools
install -D -m 644 /usr/share/faraman/agent-socket.conf /etc/systemd/system/faraman-agent.service.d/socket.conf    # lets the agent open a socket
systemctl daemon-reload
systemctl enable --now faraman-wireguard.socket
```

**On a machine that already has an agent,** add this line to the list `modules` of `/etc/faraman/agent.json`, after a comma. On a new one, use the example `agent-wireguard.json`. The assistant does all this by itself.

```
{ "id": "wireguard", "type": "wireguard", "settings": {} }
```

Then check, and restart the agent. Nothing changes on the machine of the interface.

```sh
runuser -u faraman-agent -g faraman -- faraman agent -config /etc/faraman/agent.json -check     # must say "wireguard: ok"
systemctl restart faraman-agent
```

**Names.** WireGuard only knows its peers by their public key. Give a name to those you want, then restart the agent. `wg show` lists the public keys. Never write a private key here, because Faraman cannot tell one from the other:

```
"settings": { "names": { "public key of the laptop": "laptop-alice", "public key of the phone": "phone-bob" } }
```

**Keys in a CSV file.** A public key can start with `+`, about one in 64 does. In a table saved as CSV, it then has an apostrophe in front, `'+`: take it away before you use the key. Faraman adds it to any text that starts with a sign such as `=`, `+`, `-` or `@`, because a spreadsheet [could run it as a formula](https://owasp.org/www-community/attacks/CSV_Injection), and the devices choose some of these texts themselves.

**How recent it is.** The agent keeps each answer of this socket for 2 minutes, that of the socket of chrony for 5 minutes, and that of [AIDE](#aide) for 15 minutes. Faraman shows its age. An answer that shows a problem, such as a WireGuard that is stopped or a chrony that has just started, is asked again after 30 seconds, then less and less often.

**On a machine that has `auditd`,** systemd starts a service for each answer, and the log of `auditd` receives lines each time: about 5,600 a day for WireGuard (0.6 MB) and 1,130 for chrony (0.2 MB). They say that a service started and stopped, and that systemd loaded then removed the filters that keep it away from the network and the devices (`type=BPF`). This was measured on Debian 13.

**What it does not see:** a WireGuard that runs in a container, such as wg-easy, or outside the kernel, such as `wireguard-go`.

To stop, take the module away from `/etc/faraman/agent.json`, restart the agent, then run `systemctl disable --now faraman-wireguard.socket`.

## 6. Proxmox VE

Nothing is installed on Proxmox VE: the interface reads its API with a token that can only read. On one of the servers, as root:

```sh
pveum user add faraman@pve --comment "Faraman, read-only"
pveum acl modify / --users faraman@pve --roles PVEAuditor
pveum user token add faraman@pve web --privsep 1
pveum acl modify / --tokens 'faraman@pve!web' --roles PVEAuditor
pveum user token permissions faraman@pve web
```

The user has no password, so nobody can sign in with it. The token has its own rights, which can never exceed those of the user: both need the role. The third command shows the secret **once**. The last one must list only rights that end with `.Audit`: Faraman refuses a token that has any other. Do not give `NoAccess` to this token or this user on a single guest, host or storage: Proxmox VE then leaves it out without a word, and Faraman cannot tell you.

The assistant asks for the token ID, `faraman@pve!web` here, then for this secret, and for a copy of the certificate below. By hand, on the machine of the interface, write the token in `/etc/faraman/pve-token`, on one line, without leaving it in the history of the shell:

```sh
install -m 640 -o root -g faraman /dev/null /etc/faraman/pve-token
nano /etc/faraman/pve-token     # faraman@pve!web=THE-SECRET
```

Copy `/etc/pve/pve-root-ca.pem` of Proxmox VE, which is a public certificate, to `/etc/faraman/pve-root-ca.pem`, then run `chown root:faraman /etc/faraman/pve-root-ca.pem && chmod 640 /etc/faraman/pve-root-ca.pem`. For the assistant, put this copy anywhere on the machine of the interface, for example with `scp root@192.0.2.30:/etc/pve/pve-root-ca.pem /root/`, and give its place when it asks. Leave `ca_file` out if the web interface of Proxmox VE has a certificate that the system already trusts. The address in `url` must be one of those in the certificate, usually the IP address or the name of the server.

Open TCP port 8006 of Proxmox VE to the interface.

**Backups.** Faraman shows the last successful backup of each guest, from the tasks of `vzdump` that Proxmox VE remembers. The role `PVEAuditor` is enough. The list of the files on the storage would say more, for example whether a backup was deleted since, but Proxmox VE only gives it to [who may make backups](https://github.com/proxmox/pve-storage/blob/master/src/PVE/Storage.pm), so Faraman does not ask for it. Three things to know:

- Proxmox VE only keeps its latest tasks. A guest can be "None known" because its backup is older than all of them.
- After 8 days, a backup is "Too old". This fits a backup made each week, or more often.
- A backup made without `vzdump`, such as by an agent in the guest or by the storage itself, is not seen.

To remove this access: `pveum user delete faraman@pve`, which also deletes the token.

> From version 9.3, Proxmox VE renews its authority by itself. Copy the file again if Faraman says that the certificate is not trusted.

## 7. By hand: the interface

Copy `/usr/share/faraman/faraman.json` to `/etc/faraman/faraman.json` and adapt it. Its section `privacy` fills in the page "Your data", which tells people who is responsible for their data. Except for private use at home, read [Personal data](privacy.md) before you open Faraman to others.

The log of sign-ins is deleted after 180 days. To change this time, edit `/etc/systemd/journald@faraman.conf`.

### The first administrator

```sh
chown root:faraman /etc/faraman/faraman.json && chmod 640 /etc/faraman/faraman.json
faraman user init -config /etc/faraman/faraman.json            # creates the key and the account "admin"
```

The second command asks for a password of at least 15 characters, then shows a QR code and the same key in letters: add one of them to an authenticator application, then type the code it shows. With a screen reader, add `-qr=false` to show the key only. Another name than `admin` can be given with `-name`.

It also creates `/etc/faraman/users.key`, which encrypts the e-mail addresses and the second factors in `/var/lib/faraman/users.json`. The interface writes in the folder of this second file only. Back up both files, **in two different places**: together they give access, and the accounts cannot be read without the key.

### Start

```sh
runuser -u faraman -- faraman serve -config /etc/faraman/faraman.json -check
systemctl daemon-reload
systemctl enable --now faraman
```

To read the log of the interface, for example since yesterday: `journalctl --namespace=faraman --since yesterday`. Without `--namespace=faraman`, only starts and stops appear.

The interface answers on `https://…:8443`. Do not put it behind a reverse proxy for now: failed sign-ins and connections are counted by address, and all readers would share that of the proxy.

### The port

The setting `listen` of `/etc/faraman/faraman.json` holds it, for example `":443"`. With 443, people do not have to type a port. Check first that nothing else uses it: `ss -ltnp 'sport = :443'` must only show the titles of its columns.

Linux reserves the ports below 1024. To use one, the service needs [a right](https://manpages.debian.org/trixie/systemd/systemd.exec.5.en.html#CAPABILITIES), which opens these ports and gives nothing else. The assistant writes it when you choose such a port. By hand, or to change the port later, run `systemctl edit faraman` and write:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
```

Then `systemctl restart faraman`, and open the new port in your firewall instead of the old one. If you let people replace a [lost access by e-mail](#lost-access-by-e-mail-optional), change the port in the setting `url` of the section `mail` too.

### A browser that refuses

Faraman asks browsers to open it [over HTTPS only](https://www.rfc-editor.org/rfc/rfc6797), for a year. They remember it once they have opened it with a certificate that they trust. Two things follow, for the name of the machine and all its ports:

- **Another certificate, that the browser does not trust, is refused** [without a button to go on](https://www.rfc-editor.org/rfc/rfc6797#section-12.1). This happens for example when you replace the certificate of a known authority with the one of the assistant. Import `/etc/faraman/ca.crt`, see [To finish](#to-finish), or open Faraman with the IP address of its machine: this rule [does not apply to addresses](https://www.rfc-editor.org/rfc/rfc6797#section-8.1.1), and the browser lets you go on after its warning.
- **Another service of the same name, without HTTPS, is no longer opened** by these browsers, for example `http://server.example.org:3000`. If the machine has such services, give Faraman a name of its own, such as `faraman.example.org`.

### Accounts, in the browser

1. Sign in with `admin` and open **Administration**. Create an account for yourself, with the role of administrator. The page shows an access link, once: it works for 24 hours, and lets its reader choose a password and scan a QR code.
2. Open this link in a private window, choose, and sign in with your own account.
3. In **Administration**, block `admin`. It is meant for emergencies only, and is let in again by itself as long as no other administrator can sign in.
4. Create groups, which say what their members see, then an account for each person. Send the link of an account by a means that only this person reads.

An account that belongs to no group sees nothing. A source added to the configuration is seen by the administrators and by the groups that see everything; give it to the others in **Groups**.

**If no administrator can sign in**, for example after the loss of a phone, run the `faraman user init` command above again. It gives the first account a new password and a new second factor, unblocks it, and changes nothing else. Faraman cannot know that a phone was lost: `admin` stays blocked until this command, as long as another administrator exists.

`faraman user list -config /etc/faraman/faraman.json` shows the accounts in a terminal, with their rights and their state.

### The certificate of the pages

A browser warns people about Faraman as long as it does not know the authority that signed its certificate. If you have an authority that your browsers already trust, for example that of your organisation, an administrator can have a certificate signed by it, in **Administration**, **Certificate**:

1. **Prepare a request.** Check the names and addresses: they are what people type in their browser, without `https://` nor the port. Faraman makes a private key, which never leaves this machine, and a signing request. Nothing else changes yet.
2. **Have it signed.** Download the request, `faraman.csr`, and give it to your authority, which must return a certificate for a web server. With an authority made with `openssl`, version 3 or later:

   ```sh
   openssl req -in faraman.csr -noout -text        # shows the names, before you sign them
   openssl x509 -req -in faraman.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 365 -copy_extensions copy -out faraman.pem
   ```

3. **Import the signed certificate.** If your authority also gave intermediate certificates, put them all in the same PEM file. Faraman checks that the certificate was made for this request, that it is valid, and that it suits a web page.
4. **Keep it.** The new certificate serves at once, on trial for 10 minutes. If the page opens again without a warning, press **Keep this certificate**. Otherwise do nothing: the previous one comes back by itself. A restart of Faraman also brings it back.

Nobody is signed out. Faraman does not renew this certificate: the page says when it expires, and the same steps replace it. To come back to the certificate that `/etc/faraman/faraman.json` names, press **Go back to the original certificate**, which is on trial for 10 minutes too.

**If a browser refuses to open Faraman,** for example after you came back to the original certificate, see [A browser that refuses](#a-browser-that-refuses). If the pages cannot be opened in any way, bring the original certificate back from the machine, as root:

```sh
faraman certificate show -config /etc/faraman/faraman.json         # which certificate serves. Changes nothing
faraman certificate original -config /etc/faraman/faraman.json     # deletes the one made in the interface. No restart needed
```

**Without the interface.** You can also replace `/etc/faraman/web.crt` and `/etc/faraman/web.key` by hand, with the same owner and the same mode, then run `systemctl restart faraman`. Do so if your authority only accepts RSA keys: those of Faraman are ECDSA, on the curve P-256. These two files are the original certificate: they do not serve as long as one made in the interface is kept.

The certificate made in the interface and its key are in `/var/lib/faraman/certificate`, which only the interface reads. You do not need to back them up: a new request replaces them. If someone else may have read this folder, ask your authority to revoke the certificate, and prepare a new request.

### Lost access, by e-mail (optional)

With a mail server, people who gave an e-mail address can replace a forgotten password or a lost second factor by themselves. The link also asks for the factor they still have. They also receive a message when their password, their second factor or their e-mail address changes. Without a mail server, the page "Lost access" tells them to ask an administrator, who resets the account in **Administration**.

Use a mailbox made for this, not a personal one. Write its password in a file that only the interface reads:

```sh
install -m 640 -o root -g faraman /dev/null /etc/faraman/mail-password     # creates the empty file
nano /etc/faraman/mail-password                                            # type the password on one line
nano /etc/faraman/faraman.json                                             # fill in the section "mail"
```

| Setting | Content |
| --- | --- |
| `host` | Name of the mail server, as in its certificate. Required. |
| `from` | Address of the sender. Required. |
| `url` | Address that people type to open Faraman, starting with `https://`. The links start with it. Required. |
| `security` | `starttls` (by default) or `tls`. `none` is accepted for a server on the same machine only. |
| `port` | 587 with `starttls`, 465 with `tls`, 25 with `none` when it is left out. |
| `user`, `password_file` | Account on the mail server. Leave both out if it asks for none. |
| `ca_file` | Certificate of the authority, if the mail server has a private one. |

Then check, and restart:

```sh
runuser -u faraman -- faraman serve -config /etc/faraman/faraman.json -check     # connects and signs in, sends nothing
systemctl restart faraman
```

`mail: ok` means that the server accepts the account, not that it delivers messages. Try it: give your account an address in the page **Account**, sign out, open **Lost access** on the sign-in page and ask for a link. Your password still works as long as you do not use this link. If nothing arrives, read `journalctl --namespace=faraman --since today`: a message that the server refused is written there.

Faraman signs in to the mail server with a password, not with OAuth. Google only [accepts this](https://knowledge.workspace.google.com/admin/sync/transition-from-less-secure-apps-to-oauth) with an application password, and Microsoft [plans to remove it](https://techcommunity.microsoft.com/blog/exchange/exchange-online-to-retire-basic-auth-for-client-submission-smtp-auth/4114750) from Exchange Online. A mail relay of your own avoids both.

`support` is a sentence shown on the page "Lost access", with or without a mail server: whom to contact, and how.

### If AIDE watches the machine

[AIDE](https://aide.github.io/) reports the files that change on a machine. The rules that come with it on Debian do not know those of Faraman:

- **On the machine of the interface**, the log is kept apart from that of the machine, in a folder of its own: `/var/log/journal/`, then the identifier of the machine followed by `.faraman`. Each report names this folder, and `/run/systemd/journal.faraman`.
- **Beside chrony or WireGuard, or where the agent reads the result of AIDE**, systemd creates the socket that answers the agent, `/run/faraman-chrony.sock`, `/run/faraman-wireguard.sock` or `/run/faraman-aide.sock`, again each time that the machine starts. The report names it each time.
- **On every machine where Faraman runs**, systemd creates an empty folder again each time that the service starts: `/run/systemd/propagate/faraman.service` for the interface, `/run/systemd/propagate/faraman-agent.service` for an agent. The report names it after each restart.

On Debian 13, this adds the missing rules. The file is the same on every machine: rules about a folder or a socket that a machine does not have do nothing there.

```sh
cat > /etc/aide/aide.conf.d/31_aide_faraman <<'END'
# The log of the Faraman interface, which systemd keeps apart from that of the
# machine: the rules of 31_aide_systemd-journald, for the folder "….faraman".
 /@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.faraman$ d RecreatedDir
 /@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.faraman/system\\.journal$ f VarFile-g-acl-xattrs
!/@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.faraman/system\@[[:xdigit:]]{32}-[[:xdigit:]]{16}-[[:xdigit:]]{16}\\.journal$ f
 /@@{RUN}/systemd/journal\\.faraman$ d RecreatedDir
!/@@{RUN}/systemd/journal\\.faraman/(dev-log|io\\.systemd\\.journal|socket|stdout)$ s
!/@@{RUN}/systemd/journal\\.faraman/(flushed|rotated|seqnum|synced)$ f
!/@@{RUN}/systemd/journal\\.faraman/streams$ d
!/@@{RUN}/systemd/journal\\.faraman/streams/[[:digit:]]+:[[:digit:]]+$ f
# The folder that systemd creates at each start of the interface or of an agent.
!/@@{RUN}/systemd/propagate/faraman(-agent)?\\.service$ d
# The sockets that answer for AIDE, chrony and WireGuard, created at each start
# of the machine: only their owner and their mode count.
 /@@{RUN}/faraman-(aide|chrony|wireguard)\\.sock$ s OwnerMode
END
chmod 644 /etc/aide/aide.conf.d/31_aide_faraman      # the daily check does not run as root: it must be able to read this file
aide --config=/etc/aide/aide.conf --config-check     # says nothing when the rules are correct
```

AIDE no longer looks at the content of the log of the interface, but still reports a change of its owner or its mode, and any unknown file in its folder.

The next report lists the files that are no longer watched as removed, once. Read the whole report, because the next command accepts everything in it, not only what is about Faraman. It makes the state of the last daily check the new reference. Do not run it during this check, which is writing the first of these two files:

```sh
cp -p /var/lib/aide/aide.db.new /var/lib/aide/aide.db
```

Two things still appear, on purpose: the files of `/var/lib/faraman` when an account or the certificate of the pages changes, and the program and its services when you update Faraman.

These rules use names that Debian 13 defines. On another system, exclude the same files in the way of its own configuration.

## Settings and options

The examples in `/usr/share/faraman` explain most of the settings. These can be left out, and then have the value given here:

| File | Setting | Value when left out | What it does |
| --- | --- | --- | --- |
| `faraman.json` | `listen` | `:8443` | [Port](#the-port) of the interface, with an address in front to listen on this one only |
| | `timezone` | `UTC` | Time zone of the pages, such as `Europe/Paris` |
| | `refresh` | `30s` | Time between two readings of the agents, 5 seconds at least |
| | `users_key` | none | File of the key that encrypts the second factors and the e-mail addresses. Without it, the interface shows the accounts but cannot change them |
| | `support`, `mail`, `privacy` | none | See [Lost access, by e-mail](#lost-access-by-e-mail-optional) and [Personal data](privacy.md#before-opening-faraman-to-others) |
| `agent.json` | `listen` | `:9443` | Port of the agent, with an address in front to listen on this one only |
| | `client_name` | `faraman-interface` | Name that the certificate of the interface must hold. To change only if you make the certificates with your own authority |
| | `stale_after`, for OpenVPN | `3m` | Age after which its status file is shown as old. To raise if `status` gives a longer time in the configuration of the server |

Commands have options that the rest of this guide does not use:

| Command | Option | What it does |
| --- | --- | --- |
| `faraman setup` | `-authority FOLDER` | Another place than `/root/faraman-authority` for the private authority |
| `faraman user` | `-file FILE -key FILE` | Names the accounts and their key directly, when `faraman.json` cannot be read |
| `faraman user init`, `add` | `-qr=false` | Shows the key of the second factor in letters only |
| `faraman demo` | `-port 8081 -leases 500` | Another port, and more or fewer made-up leases, from 20 to 800 |

## Renew the certificates

Those made by Faraman last 825 days. **Nothing works between two machines once one of them has ended**, and only the module for [Linux machines](#linux-machines) warns you before, on the machines where an agent has it. When the certificate of the interface for the agents ends, all of them refuse it at once. This shows the end of those of a machine:

```sh
for c in /etc/faraman/*.crt; do echo "$c: $(openssl x509 -in "$c" -noout -enddate)"; done
```

Bring back the folder of the authority, which holds `ca.key`: `faraman-authority` if you used the assistant, `pki` in section 3. Faraman never replaces a file, so first move the former certificate and its key if they are there. Then run the command that fits, with the same name as the file in `/etc/faraman` and the same address as before. For the agent `dhcp`:

```sh
cd faraman-authority
mkdir -p former && mv dhcp.crt dhcp.key former/                      # says "No such file" after the assistant, which is normal
faraman pki agent -dir . -name dhcp -hosts 192.0.2.10                # for the others, see section 3: "pki interface" and "pki web"
scp dhcp.crt dhcp.key root@192.0.2.10:/etc/faraman/
```

On the machine that received them:

```sh
chown root:faraman /etc/faraman/* && chmod 640 /etc/faraman/*
systemctl restart faraman-agent                                      # on the machine of the interface: faraman
```

A certificate made in the interface is [renewed there](#the-certificate-of-the-pages): as long as you keep it, the one of `/etc/faraman/web.crt` does not serve.

The authority itself lasts 10 years, and does not change: the certificates can be renewed one after the other. Put its folder away again afterwards.

## Troubleshooting

Faraman says in words what it cannot read, and why. Then look at the machine it speaks of, as root:

| What you see | What to look at |
| --- | --- |
| A source "Cannot be read" | On the machine of the agent, `systemctl status faraman-agent --no-pager` and `journalctl -u faraman-agent --since today`. If the agent runs, look at the firewall between the two machines, and at the [end of the certificates](#renew-the-certificates) |
| An agent reads one thing but not another | The check of [section 5](#5-by-hand-the-agents), `faraman agent … -check`, with the user and the group given there: it names the file or the program at fault |
| OpenVPN: the file cannot be read | `ls -l /run/openvpn-server/` must say `root faraman` and `-rw-r-----`. Otherwise `systemd-tmpfiles --create /etc/tmpfiles.d/10-faraman-openvpn.conf` |
| chrony or WireGuard does not answer | `systemctl is-active faraman-chrony.socket` must say `active`, and `journalctl -u 'faraman-chrony@*' -n 20 --no-pager` holds what the program answered. For WireGuard, write `wireguard` instead of `chrony` |
| The result of AIDE is not known | The same two commands, with `aide` instead of `chrony`. "Check not completed" means that AIDE itself stopped: `systemctl status dailyaidecheck --no-pager`, and `tail /var/log/aide/aide.log` |
| The interface does not start, or a message was not sent | `journalctl --namespace=+faraman -u faraman --since today`, and the check of [Start](#start) |
| The code of the second factor is always wrong | The clock of the machine of the interface, or that of the phone: `timedatectl` must say "System clock synchronized: yes" |
| "Accounts can only be read here", without the key | Add `"users_key": "/etc/faraman/users.key"` to `/etc/faraman/faraman.json`, then run the command `faraman user init` of [section 7](#the-first-administrator) again: it creates the key and gives the first administrator a new password. Then `systemctl restart faraman` |
| "Accounts can only be read here", because of the file | `chown -R faraman:faraman /var/lib/faraman && chmod 700 /var/lib/faraman`, then `systemctl restart faraman`. The service must have the line `StateDirectory=faraman` |
| The browser refuses the page | [A browser that refuses](#a-browser-that-refuses) |

## Update and go back

Read the [changelog](../CHANGELOG.md) first: each version says what must be done when updating to it.

### With a package

Faraman restarts if it was running. Your configuration, your accounts and the time you chose for the log do not change.

If you installed it [with apt](#with-apt), it is updated with the rest of the system:

```sh
apt update
apt list --upgradable        # shows what would change
apt upgrade                  # updates everything. For Faraman alone: apt install faraman
faraman version              # the new version
```

If `apt` says "404 Not Found", a version was published between the first command and the third one: start again. The automatic updates of Debian and Ubuntu, `unattended-upgrades`, leave Faraman alone unless you add it to their configuration.

Otherwise, download and check the new package as in section 1, then install it over the previous one:

```sh
faraman version                              # the version in place
apt install ./faraman_0.6.1_amd64.deb        # AlmaLinux, Fedora: dnf install ./faraman-0.6.1-1.x86_64.rpm
faraman version                              # the new version
```

To change from a downloaded package to `apt`, run the commands of [With apt](#with-apt). Nothing else changes.

Restarting the interface signs everyone out. The help page then shows its new version, at the very bottom, and the overview shows the version of each agent. Until all of them are updated, it says which ones differ from the interface. Their data stays readable in the meantime, unless the changelog says otherwise.

To go back, first look in the changelog whether the previous version knows all the modules and settings in `/etc/faraman/agent.json`. If not, take the others away from this file: an agent does not start with a module or a setting that it does not know. Then download the previous package from the [releases](https://github.com/MrThomish/Faraman/releases), check it as in section 1, and install it:

```sh
apt install --allow-downgrades ./faraman_0.6.0_amd64.deb     # AlmaLinux, Fedora: dnf downgrade ./faraman-0.6.0-1.x86_64.rpm
apt-mark hold faraman                                        # with apt only: "apt upgrade" now leaves Faraman as it is
```

When you want the next version: `apt-mark unhold faraman`, then update as above.

To check later that the installed program is still the published one, compare the answer of `sha256sum /usr/bin/faraman` with the checksum in the notes of the release.

### Without a package

Download and check the new program as in section 1, without installing it. Then keep the previous one next to it:

```sh
faraman version                                                    # the version in place
cp -p /usr/local/bin/faraman /usr/local/bin/faraman.previous       # keeps it
install -m 755 faraman-0.6.0-linux-amd64 /usr/local/bin/faraman    # puts the new one in place
faraman version                                                    # the new version
systemctl restart faraman-agent                                    # on the machine of the interface: faraman
```

The changelog says when the files of `packaging/` must be copied again. To go back:

```sh
install -m 755 /usr/local/bin/faraman.previous /usr/local/bin/faraman
systemctl restart faraman-agent                                    # on the machine of the interface: faraman
```

Faraman keeps no data but the accounts and the certificate made in the interface. When a version changes the file of the accounts, its section below says how to go back.

### From a manual installation to the package

For an installation made without a package. Do this on each machine, in any order. Your configuration, your certificates, your accounts and the access you gave to the files of Kea or OpenVPN stay as they are.

First install the package as in section 1. It says that the program installed by hand is still the one in use, and changes nothing. Then put that one aside, and use the package:

```sh
install -d -m 700 /root/faraman-manual                                                     # to go back
mv /usr/local/bin/faraman* /etc/systemd/system/faraman{,-agent}.service /root/faraman-manual/  # puts the manual files aside
mv /etc/systemd/system/faraman-{chrony,wireguard}* /root/faraman-manual/                   # from version 0.5.0 only
hash -r                                                                                    # makes this terminal forget where the old program was
systemctl daemon-reload
systemctl reenable faraman-agent                                                           # on the machine of the interface: faraman
systemctl restart faraman-agent                                                            # on the machine of the interface: faraman
systemctl reenable --now faraman-chrony.socket                                             # only if the agent uses it, and the same for faraman-wireguard.socket
faraman version                                                                            # the version of the package
systemctl status faraman-agent --no-pager                                                  # must say "active (running)"
```

If you had changed a service file in `/etc/systemd/system/` itself, write your change again with `systemctl edit faraman-agent`. What was already written with `systemctl edit` still applies.

To go back, remove the package, then put the manual files in place again. The folder `/etc/faraman` stays:

```sh
apt remove faraman                                                                         # AlmaLinux, Fedora: dnf remove faraman
mv /root/faraman-manual/faraman*.{service,socket} /etc/systemd/system/
mv /root/faraman-manual/faraman* /usr/local/bin/
hash -r
systemctl daemon-reload
systemctl enable --now faraman-agent                                                       # on the machine of the interface: faraman
```

Once you are sure to stay: `rm -r /root/faraman-manual`

## Remove

With the package, this stops the services and deletes the program. The configuration and the accounts stay:

```sh
apt remove faraman                                 # AlmaLinux, Fedora: dnf remove faraman
rm -f /etc/apt/sources.list.d/faraman.sources      # apt no longer looks for its versions
```

Without the package:

```sh
systemctl disable --now faraman-agent              # on the machine of the interface: faraman
systemctl disable --now faraman-aide.socket        # if the agent used it
systemctl disable --now faraman-chrony.socket      # if the agent used it
systemctl disable --now faraman-wireguard.socket   # if the agent used it
rm /usr/local/bin/faraman* /etc/systemd/system/faraman*.service /etc/systemd/system/faraman*.socket
rm -r /usr/share/faraman
```

Then, in both cases, to delete the rest as well. This cannot be undone. If you created the authority on this machine, copy its folder elsewhere first:

```sh
apt purge faraman                                      # with the package, on Debian and Ubuntu only: before the rest, or a later installation would lack a file
systemctl stop 'systemd-journald*@faraman.*'           # keeps the log of sign-ins, and would write it again
rm -rf /etc/faraman /etc/systemd/system/faraman*.d     # configuration, certificates, rights of the services
rm -rf /var/lib/faraman                                # accounts and certificate made in the interface, on its machine
rm -rf /var/log/journal/*.faraman                      # the log of sign-ins
rm -f /etc/tmpfiles.d/10-faraman-openvpn.conf /etc/systemd/journald@faraman.conf* /etc/aide/aide.conf.d/31_aide_faraman
userdel faraman && userdel faraman-agent
systemctl daemon-reload
```

By itself, `apt purge faraman` deletes the accounts, their key, the certificate made in the interface and the log of sign-ins, but leaves your configuration and the certificates of `/etc/faraman`. It deletes nothing if Faraman was also installed by hand and still runs in this way.
