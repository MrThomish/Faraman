# The interface in a container

For those who already use Docker or Podman on the machine of the interface. If you do not, the [package](install.md#1-install-the-program) is simpler: it needs nothing else, and systemd keeps the log for the time you choose.

The image holds the **interface only**. An agent reads files of the machine where Kea or OpenVPN runs, or the state of the machine itself, of chrony, of WireGuard or of AIDE, with rights given on that machine: it stays in a package. Proxmox VE needs no agent.

> `scripts/image-test.sh` follows this guide with Docker at each change. It was done once by hand with Podman 5.4 on Debian 13, in December 2026: whole as root, and the first steps without root. Never on a real installation, nor with SELinux.

The image contains two files: the program, which is the one of the packages, byte for byte, and the list of public certificate authorities. There is no shell and no system in it, so there is nothing else to update. There is one image for 64-bit Intel and AMD processors, and one for 64-bit ARM processors.

## Install

Open the [releases](https://github.com/MrThomish/Faraman/releases) in a browser. Download `faraman-0.6.0-image-amd64.tar.gz`, `compose.yaml` and `SHA256SUMS`, and copy them to a new folder on the machine, for example `/srv/faraman`. The image is not in a public registry: this file replaces the download by Docker.

On a machine with an ARM processor, such as a Raspberry Pi, download the file whose name holds `arm64` instead, and write `arm64` in place of `amd64` in the commands below. The versions before 0.6.0 have none. On Raspberry Pi OS, the limit of memory is [off by default](install.md#on-an-arm-processor).

Then, as root:

```sh
cd /srv/faraman
sha256sum --check --ignore-missing SHA256SUMS                      # must answer OK for both files
docker load -i faraman-0.6.0-image-amd64.tar.gz                    # must answer: Loaded image: faraman:0.6.0
install -d -m 700 -o 65532 -g 65532 config data authority          # the three folders, for the user of the container
docker compose run --rm console setup                              # with a screen reader: add -qr=false at the end
docker compose up -d                                               # starts Faraman, now and with the machine
```

The guide also says how to check [who signed these files](install.md#with-a-downloaded-package) and [where they come from](install.md#where-a-file-comes-from).

The assistant asks the questions described in the [installation guide](install.md#the-interface-first), except the role of the machine. It ends with what remains to do, with the exact commands for your machines: configure each agent [with the package](install.md#then-each-agent), and put the authority away.

Some answers differ in a container:

- **The port** is the one that people type. If it is not 8443, the assistant says what to change in `compose.yaml`.
- **`localhost` is refused** for a service: it would be the container itself. Give the address of the machine, even when Kea runs on this very one.
- **The certificate of Proxmox VE**, `/etc/pve/pve-root-ca.pem`, must be copied to the folder `authority` before the assistant starts. Type its name only.
- **The time zone** is not known: type yours, for example `Europe/Paris`.

## What is where

| On the machine | In the container | Content |
| --- | --- | --- |
| `config` | `/etc/faraman` | Configuration, certificates, and the key of the accounts. The service cannot change it |
| `data` | `/var/lib/faraman` | The accounts, and the certificate made in the interface: the only things that the service writes |
| `authority` | `/authority`, for the commands only | The private authority. The service does not see it. Move its content to a safe place, as the assistant says |

The user 65532 owns them. It has no name and no right on the machine: neither Linux nor [systemd](https://systemd.io/UIDS-GIDS/) gives this number to anyone. Save `config` and `data`, each in a different place: the first one holds the key that reads the second.

The container has no capability, a system that cannot be written, and 256 MiB of memory, as the service of the package. The assistant writes the paths of the container in `faraman.json`: leave them so.

## Commands

The service `console` of `compose.yaml` runs the commands of the other guides. Replace `faraman` with `docker compose run --rm console`, for example:

```sh
docker compose run --rm console user init -config /etc/faraman/faraman.json          # lets the first administrator in again
docker compose run --rm console serve -config /etc/faraman/faraman.json -check       # checks the configuration and the agents
docker compose run --rm console pki agent -dir /authority -name vpn -hosts 192.0.2.20 # certificate of a new agent
docker compose run --rm console certificate original -config /etc/faraman/faraman.json # brings the original certificate of the pages back
docker compose restart                                                               # after a change of config/faraman.json
docker compose logs                                                                  # the log, with the sign-ins
```

## Three things that Docker changes

**The log is limited by size, not by age.** It names the people who sign in. With the package, systemd deletes it after 180 days. The [log drivers of Docker](https://docs.docker.com/engine/logging/drivers/json-file/) only know sizes: `compose.yaml` keeps 15 MB, which can be weeks or years. It also disappears when the container is created again, for example by an update. Except for private use at home, choose one of these:

- Install the interface with the package.
- Or send the log to that of the machine: in `compose.yaml`, replace `driver: json-file` with `driver: journald` and remove the three lines of `options`. Then set `MaxRetentionSec=180day` in `/etc/systemd/journald.conf`, **which applies to the whole log of the machine**, and add `"log_days": 180` to the section `privacy` of `config/faraman.json`. Read it with `journalctl CONTAINER_NAME=faraman-faraman-1`.

**The port is open at once.** Docker [goes past the rules of ufw](https://docs.docker.com/engine/network/packet-filtering-firewalls/). To open it on one address of the machine only, write it in `compose.yaml`: `"192.0.2.5:8443:8443"`.

**Without root, everybody seems to come from the same address.** Docker and Podman started by an ordinary user usually hide the address of the visitors ([Docker](https://docs.docker.com/engine/security/rootless/troubleshoot/)); this was also seen with Podman 5.4. Faraman makes an address wait after several failed sign-ins: here, someone who fails on purpose makes everyone wait, up to a quarter of an hour. The log and the list of sessions cannot tell people apart either. Prefer Docker or Podman started by root if others use this Faraman.

## With Podman

The same file and the same steps, with these changes:

- `podman load`, and `podman compose`, which needs the package `podman-compose`. Name the profile in the commands: `podman compose --profile console run --rm console setup`.
- Without root, create the folders with `mkdir config data authority`, then give them to the user of the container with `podman unshare chown 65532:65532 config data authority`.
- `podman compose up -d` starts Faraman now, but Podman does not start it with the machine by itself: see [`podman-systemd.unit`](https://docs.podman.io/en/stable/markdown/podman-systemd.unit.5.html).

## Update and go back

Read the [changelog](https://github.com/MrThomish/Faraman/blob/main/CHANGELOG.md) first. Download the image of the new version and its `SHA256SUMS`, check and load it, then write its number in both `image:` lines of `compose.yaml` and start:

```sh
grep image-amd64 SHA256SUMS | sha256sum --check      # must answer OK: this checks the image alone
docker load -i faraman-0.6.1-image-amd64.tar.gz
sed -i 's/faraman:0.6.0/faraman:0.6.1/' compose.yaml
docker compose up -d
docker compose run --rm console version               # must answer: faraman 0.6.1
```

Everyone is signed out. If the changelog says that `compose.yaml` changed, take the new one and write your port in it again.

To go back, write the previous number and run `docker compose up -d` again. Its image is still there, until you delete it with `docker image rm faraman:0.6.0`.

## Remove

```sh
docker compose down                       # stops Faraman and deletes its log
docker image rm faraman:0.6.0
rm -r /srv/faraman                        # configuration, accounts and certificates: cannot be undone
```

If the folder `authority` still holds `ca.key`, move it elsewhere first: the agents still need it to renew their certificates.
