# Installation

> Prototype: `scripts/deploy-test.sh` runs this procedure on a single machine at each change. The interface and the Kea and OpenVPN agents have also been installed on one real infrastructure. Section 5, Proxmox VE, has not.

You need one machine for the interface and an agent on each machine whose service writes to local files. Commands below are run as root unless stated otherwise.

## 1. Build the program

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=0.1.0" -o planier ./cmd/planier
```

The result is one file without dependency. Copy it to `/usr/local/bin/planier` on each machine.

## 2. Create the certificates

Do this on a trusted machine, ideally one that is neither the interface nor an agent. `ca.key` can create access to all agents: keep it there and back it up.

```sh
planier pki init      -dir pki
planier pki interface -dir pki
planier pki web       -dir pki -name web  -hosts planier.example.org
planier pki agent     -dir pki -name dhcp -hosts 192.0.2.10
planier pki agent     -dir pki -name vpn  -hosts 192.0.2.20
```

`-hosts` must hold the name or address that is used to connect. Certificates last 825 days, the authority 10 years. The web certificate can come from another authority that your browsers already trust.

| Machine | Files to copy to `/etc/planier` |
| --- | --- |
| Interface | `ca.crt`, `planier-interface.crt`, `planier-interface.key`, `web.crt`, `web.key` |
| Agent `dhcp` | `ca.crt`, `dhcp.crt`, `dhcp.key` |
| Agent `vpn` | `ca.crt`, `vpn.crt`, `vpn.key` |

## 3. On every machine

```sh
useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin planier
install -d -m 750 -o root -g planier /etc/planier
# after copying the files:
chown root:planier /etc/planier/*
chmod 640 /etc/planier/*
```

## 4. Agents

Copy `packaging/agent-dhcp.json` or `packaging/agent-vpn.json` to `/etc/planier/agent.json` and adapt it. Copy `packaging/planier-agent.service` to `/etc/systemd/system/`.

The agent must be allowed to read the files of the service, and nothing else.

**Kea on Debian.** Its files belong to the group `_kea`. Check with `ls -ld /etc/kea /var/lib/kea`, then run `systemctl edit planier-agent`:

```ini
[Service]
SupplementaryGroups=_kea
```

**OpenVPN.** The server creates its status file with mode 0600, in a folder that only root can enter. Let systemd create both first, with the right group. OpenVPN then keeps them as they are, because it opens an existing file without changing its mode. In `/etc/tmpfiles.d/10-planier-openvpn.conf`, for a server named `server`:

```
d /run/openvpn-server 0710 root planier -
f /run/openvpn-server/status-server.log 0640 root planier -
```

Keep the `10-` prefix. The Debian package already sets this folder in `openvpn.conf`, and systemd only keeps the first line for a path, in the order of file names. With a later name, the agent would lose its access at the next restart of the machine.

Apply it with `systemd-tmpfiles --create /etc/tmpfiles.d/10-planier-openvpn.conf`. OpenVPN is neither changed nor restarted.

Check, as the user of the agent, then start:

```sh
runuser -u planier -g planier -G _kea -- planier agent -config /etc/planier/agent.json -check   # Kea
runuser -u planier -- planier agent -config /etc/planier/agent.json -check           # OpenVPN
systemctl daemon-reload
systemctl enable --now planier-agent
```

Open TCP port 9443 of the agent to the interface only.

## 5. Proxmox VE

Nothing is installed on Proxmox VE: the interface reads its API with a token that can only read. On one of the servers, as root:

```sh
pveum user add planier@pve --comment "Planier, read-only"
pveum acl modify / --users planier@pve --roles PVEAuditor
pveum user token add planier@pve web --privsep 1
pveum acl modify / --tokens 'planier@pve!web' --roles PVEAuditor
pveum user token permissions planier@pve web
```

The user has no password, so nobody can sign in with it. The token has its own rights, which can never exceed those of the user: both need the role. The third command shows the secret **once**. The last one must list only rights that end with `.Audit`: Planier refuses a token that has any other.

On the machine of the interface, write the token in `/etc/planier/pve-token`, on one line, without leaving it in the history of the shell:

```sh
install -m 640 -o root -g planier /dev/null /etc/planier/pve-token
nano /etc/planier/pve-token     # planier@pve!web=THE-SECRET
```

Copy `/etc/pve/pve-root-ca.pem` of Proxmox VE, which is a public certificate, to `/etc/planier/pve-root-ca.pem`. Leave `ca_file` out if the web interface of Proxmox VE has a certificate that the system already trusts. The address in `url` must be one of those in the certificate, usually the IP address or the name of the server.

Open TCP port 8006 of Proxmox VE to the interface.

To remove this access: `pveum user delete planier@pve`, which also deletes the token.

> From version 9.3, Proxmox VE renews its authority by itself. Copy the file again if Planier says that the certificate is not trusted.

## 6. Interface

Create the first account. The command asks for a password, then shows a QR code and the same key in letters: add one of them to an authenticator application, then type the code it shows. With a screen reader, add `-qr=false` to show the key only.

```sh
planier user add -file /etc/planier/users.json -name alice
chown root:planier /etc/planier/users.json
chmod 640 /etc/planier/users.json
```

Copy `packaging/planier.json` to `/etc/planier/planier.json` and adapt it. Copy `packaging/planier.service` to `/etc/systemd/system/`.

```sh
runuser -u planier -- planier serve -config /etc/planier/planier.json -check
systemctl daemon-reload
systemctl enable --now planier
```

The interface answers on `https://…:8443`. Do not put it behind a reverse proxy for now: failed sign-ins are counted by address, and all readers would share that of the proxy.

## Update and go back

Keep the previous program next to the new one:

```sh
cp -p /usr/local/bin/planier /usr/local/bin/planier.previous
install -m 755 planier /usr/local/bin/planier
systemctl restart planier-agent   # or planier
```

To go back, copy `planier.previous` over `planier` and restart. Planier stores no data, so nothing needs to be converted.

## Remove

```sh
systemctl disable --now planier-agent   # or planier
rm -r /etc/planier /usr/local/bin/planier /etc/systemd/system/planier*
rm -f /etc/tmpfiles.d/10-planier-openvpn.conf
userdel planier
```
