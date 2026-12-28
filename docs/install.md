# Installation

> Prototype: at each change, `scripts/deploy-test.sh` and `scripts/systemd-test.sh` run this procedure on a single machine. The interface and the Kea and OpenVPN agents have also been installed on one real infrastructure. Section 5, Proxmox VE, has not.

You need one machine for the interface and an agent on each machine whose service writes to local files. Commands below are run as root unless stated otherwise.

## 1. Get the program

It is one file without dependency, for Linux on a 64-bit Intel or AMD processor. The service files need systemd. Debian 13 is the recommended system; the others that were tried are in the [README](../README.md#supported-systems).

### Download a version

1. Open the [releases](https://github.com/MrThomish/Planier/releases) in a browser. As long as the repository is private, you must be signed in to GitHub with an account that can read it.
2. Download `planier-0.2.0-linux-amd64` and `SHA256SUMS`, with the number of the version you chose.
3. Copy both to each machine. In the folder where they are, check the file, install it, and ask for its version:

```sh
sha256sum --check SHA256SUMS                                       # must answer: planier-0.2.0-linux-amd64: OK
install -m 755 planier-0.2.0-linux-amd64 /usr/local/bin/planier    # copies it and makes it executable
planier version                                                    # must answer: planier 0.2.0
```

On AlmaLinux, `sudo planier` answers "command not found", because `sudo` leaves this folder out: write `/usr/local/bin/planier` in full.

If the first command does not answer `OK`, the file is damaged or is not the published one: do not install it.

The example files named below are in the folder `packaging/`. Take them from the archive "Source code" of the same release.

### Or build it

You need git and [Go](https://go.dev/dl/) 1.27. The first command copies the repository, the second one selects the version, and the last one writes the same two files in `dist/`:

```sh
git clone https://github.com/MrThomish/Planier.git && cd Planier
git checkout v0.2.0
sh scripts/build-release.sh final
```

With the version of Go given in the notes of the release, the checksum is the same as the published one. To use exactly that one, write for example `GOTOOLCHAIN=go1.27.5` before `sh`.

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

**Kea.** Its files belong to a group named `_kea` on Debian, and `kea` on AlmaLinux and Fedora. Check with `ls -ld /etc/kea /var/lib/kea`, then run `systemctl edit planier-agent` and write the name you saw:

```ini
[Service]
SupplementaryGroups=_kea
```

**OpenVPN.** The server creates its status file with mode 0600, in a folder that only root can enter. Let systemd create both first, with the right group. OpenVPN then keeps them as they are, because it opens an existing file without changing its mode. In `/etc/tmpfiles.d/10-planier-openvpn.conf`, for a server named `server`:

```
d /run/openvpn-server 0710 root planier -
f /run/openvpn-server/status-server.log 0640 root planier -
```

Keep the `10-` prefix. The packages of Debian, AlmaLinux and Fedora already set this folder in `openvpn.conf`, and systemd only keeps the first line for a path, in the order of file names. With a later name, the agent would lose its access at the next restart of the machine.

Apply it with `systemd-tmpfiles --create /etc/tmpfiles.d/10-planier-openvpn.conf`. OpenVPN is neither changed nor restarted.

Check, as the user of the agent, then start. For Kea, replace `_kea` if its group has another name:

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

Copy `packaging/planier.json` to `/etc/planier/planier.json` and adapt it. Its section `privacy` fills in the page "Your data", which tells people who is responsible for their data. Except for private use at home, read [Personal data](privacy.md) before you open Planier to others.

Copy `packaging/planier.service` to `/etc/systemd/system/`, and `packaging/journald@planier.conf` to `/etc/systemd/`. The second file deletes the log of sign-ins after 180 days.

### The first administrator

```sh
chown root:planier /etc/planier/planier.json && chmod 640 /etc/planier/planier.json
install -d -m 700 -o planier -g planier /var/lib/planier       # the only folder that the interface writes to
planier user init -config /etc/planier/planier.json            # creates the key and the account "admin"
```

The last command asks for a password of at least 15 characters, then shows a QR code and the same key in letters: add one of them to an authenticator application, then type the code it shows. With a screen reader, add `-qr=false` to show the key only. Another name than `admin` can be given with `-name`.

It also creates `/etc/planier/users.key`, which encrypts the e-mail addresses and the second factors in `/var/lib/planier/users.json`. Back up both files, **in two different places**: together they give access, and the accounts cannot be read without the key.

### Start

```sh
runuser -u planier -- planier serve -config /etc/planier/planier.json -check
systemctl daemon-reload
systemctl enable --now planier
```

To read the log of the interface, for example since yesterday: `journalctl --namespace=planier --since yesterday`. Without `--namespace=planier`, only starts and stops appear.

The interface answers on `https://…:8443`. Do not put it behind a reverse proxy for now: failed sign-ins are counted by address, and all readers would share that of the proxy.

### Accounts, in the browser

1. Sign in with `admin` and open **Administration**. Create an account for yourself, with the role of administrator. The page shows an access link, once: it works for 24 hours, and lets its reader choose a password and scan a QR code.
2. Open this link in a private window, choose, and sign in with your own account.
3. In **Administration**, block `admin`. It is meant for emergencies only, and is let in again by itself as long as no other administrator can sign in.
4. Create groups, which say what their members see, then an account for each person. Send the link of an account by a means that only this person reads.

An account that belongs to no group sees nothing. A source added to the configuration is seen by the administrators and by the groups that see everything; give it to the others in **Groups**.

**If no administrator can sign in**, for example after the loss of a phone, run the `planier user init` command above again. It gives the first account a new password and a new second factor, unblocks it, and changes nothing else. Planier cannot know that a phone was lost: `admin` stays blocked until this command, as long as another administrator exists.

`planier user list -config /etc/planier/planier.json` shows the accounts in a terminal, with their rights and their state.

### Lost access, by e-mail (optional)

With a mail server, people who gave an e-mail address can replace a forgotten password or a lost second factor by themselves. The link also asks for the factor they still have. They also receive a message each time their access changes. Without a mail server, the page "Lost access" tells them to ask an administrator, who resets the account in **Administration**.

Use a mailbox made for this, not a personal one. Write its password in a file that only the interface reads:

```sh
install -m 640 -o root -g planier /dev/null /etc/planier/mail-password     # creates the empty file
nano /etc/planier/mail-password                                            # type the password on one line
nano /etc/planier/planier.json                                             # fill in the section "mail"
```

| Setting | Content |
| --- | --- |
| `host` | Name of the mail server, as in its certificate. Required. |
| `from` | Address of the sender. Required. |
| `url` | Address that people type to open Planier, starting with `https://`. The links start with it. Required. |
| `security` | `starttls` (by default) or `tls`. `none` is accepted for a server on the same machine only. |
| `port` | 587 with `starttls`, 465 with `tls`, 25 with `none` when it is left out. |
| `user`, `password_file` | Account on the mail server. Leave both out if it asks for none. |
| `ca_file` | Certificate of the authority, if the mail server has a private one. |

Then check, and restart:

```sh
runuser -u planier -- planier serve -config /etc/planier/planier.json -check     # connects and signs in, sends nothing
systemctl restart planier
```

`mail: ok` means that the server accepts the account, not that it delivers messages. Try it: give your account an address in the page **Account**, sign out, open **Lost access** on the sign-in page and ask for a link. Your password still works as long as you do not use this link. If nothing arrives, read `journalctl --namespace=planier --since today`: a message that the server refused is written there.

Planier signs in to the mail server with a password, not with OAuth. Google only [accepts this](https://knowledge.workspace.google.com/admin/sync/transition-from-less-secure-apps-to-oauth) with an application password, and Microsoft [plans to remove it](https://techcommunity.microsoft.com/blog/exchange/exchange-online-to-retire-basic-auth-for-client-submission-smtp-auth/4114750) from Exchange Online. A mail relay of your own avoids both.

`support` is a sentence shown on the page "Lost access", with or without a mail server: whom to contact, and how.

## Update and go back

Read the [changelog](../CHANGELOG.md) first: each version says what must be done when updating to it. Download and check the new program as in section 1, without installing it. Then keep the previous one next to it:

```sh
planier version                                                    # the version in place
cp -p /usr/local/bin/planier /usr/local/bin/planier.previous       # keeps it
install -m 755 planier-0.2.0-linux-amd64 /usr/local/bin/planier    # puts the new one in place
planier version                                                    # the new version
systemctl restart planier-agent                                    # on the machine of the interface: planier
```

Restarting the interface signs everyone out. The help page then shows its new version.

To go back, put the previous program in place again and restart:

```sh
install -m 755 /usr/local/bin/planier.previous /usr/local/bin/planier
systemctl restart planier-agent                                    # on the machine of the interface: planier
```

Planier keeps no data but the accounts. When a version changes their file, its section below says how to go back.

To check later that an installed program is still the published one, compare the answer of `sha256sum /usr/local/bin/planier` with the checksum in the notes of the release.

### From 0.2.0 to the next version: accounts

The new program reads the files of version 0.2.0 as they are. Everyone keeps their password, their second factor and what they see. Until the steps below are done, accounts can be seen in the interface but not changed, and nobody is an administrator.

Put the new program in place as above, on the machine of the interface. Then, before restarting:

```sh
cp -p /etc/planier/planier.json /etc/planier/planier.json.previous                               # to go back
install -d -m 700 -o planier -g planier /var/lib/planier                                         # new folder for the accounts
install -m 600 -o planier -g planier /etc/planier/users.json /var/lib/planier/users.json         # copies them there
nano /etc/planier/planier.json                                                                   # see below
```

In the editor, replace the line `"users_file"` with these two:

```
  "users_file": "/var/lib/planier/users.json",
  "users_key": "/etc/planier/users.key",
```

Replace `/etc/systemd/system/planier.service` with the one in `packaging/`, which lets the interface write to this folder. If you had changed it, add the lines `StateDirectory=planier` and `StateDirectoryMode=0700` to yours instead. The new file also keeps the log apart: copy `packaging/journald@planier.conf` to `/etc/systemd/` with it, see [Personal data](privacy.md). Then:

```sh
planier user init -config /etc/planier/planier.json                              # creates the key and the account "admin"
runuser -u planier -- planier serve -config /etc/planier/planier.json -check     # must say that 1 account can manage the others
systemctl daemon-reload
systemctl restart planier
```

Sign in with `admin` and give your usual account the role of administrator in **Administration**. Sign in with it, then block `admin`.

Version 0.2.0 refuses the new files. To go back to it, put its configuration in place again with the previous program. Changes of accounts made since the update are then lost:

```sh
cp -p /etc/planier/planier.json.previous /etc/planier/planier.json
install -m 755 /usr/local/bin/planier.previous /usr/local/bin/planier
systemctl restart planier
```

Once you are sure to stay, delete the old accounts file. It holds the second factors in clear: `rm /etc/planier/users.json`

## Remove

```sh
systemctl disable --now planier-agent   # or planier
rm -r /etc/planier /usr/local/bin/planier /etc/systemd/system/planier*
rm -rf /var/lib/planier                 # the accounts, on the machine of the interface
rm -f /etc/tmpfiles.d/10-planier-openvpn.conf /etc/systemd/journald@planier.conf
rm -rf /var/log/journal/*.planier       # the log of sign-ins
userdel planier
```
