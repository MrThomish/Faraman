# Installation

> Prototype: at each change, `scripts/deploy-test.sh` and `scripts/systemd-test.sh` run this procedure on a single machine. The interface, the Kea and OpenVPN agents and the Proxmox VE module have also been tried on [one real installation](testing.md#real-installation), on Debian 13. The assistant has not.

You need one machine for the interface, and an agent on each machine where Kea or OpenVPN runs. In short:

1. [Install the program](#1-install-the-program) on each machine: one command.
2. [Configure it with the assistant](#2-configure-with-the-assistant), `planier setup`: first the interface, then each agent.

The interface can also run [in a container](container.md), for those who already use Docker or Podman.

Everything after that is for those who prefer to do it by hand, or who change something later. Commands below are run as root unless stated otherwise.

## 1. Install the program

It is the same on every machine, for Linux on a 64-bit Intel or AMD processor. Debian 13 is the recommended system; the others that were tried are in the [README](../README.md#supported-systems).

Open the [releases](https://github.com/MrThomish/Planier/releases) in a browser. As long as the repository is private, you must be signed in to GitHub with an account that can read it. Packages exist from version 0.3.0.

### With a package

For Debian, Ubuntu, AlmaLinux and Fedora. Download `SHA256SUMS` and the package of your system, and copy both to `/tmp` on each machine. The number of the version may differ from the one written here.

On Debian and Ubuntu:

```sh
cd /tmp
sha256sum --check --ignore-missing SHA256SUMS     # must answer: planier_0.3.0_amd64.deb: OK
apt install ./planier_0.3.0_amd64.deb             # the ./ matters: it says that this is a file
planier version                                   # must answer: planier 0.3.0
```

On AlmaLinux and Fedora:

```sh
cd /tmp
sha256sum --check --ignore-missing SHA256SUMS     # must answer: planier-0.3.0-1.x86_64.rpm: OK
dnf install ./planier-0.3.0-1.x86_64.rpm          # the ./ matters: it says that this is a file
planier version                                   # must answer: planier 0.3.0
```

If the first answer is not `OK`, the file is damaged or is not the published one: do not install it. The packages are not signed yet: this check shows that the download is complete, not who made it. This is why `dnf` may say that it skipped the "OpenPGP checks".

The package starts nothing. It creates:

| What | Where |
| --- | --- |
| The program | `/usr/bin/planier` |
| The user that runs it, without a password | `planier` |
| The folder of the configuration, still empty | `/etc/planier` |
| The folder of the accounts, used by the interface only | `/var/lib/planier` |
| Two services, disabled: the interface and the agent | `planier` and `planier-agent` |
| How long the log of sign-ins is kept: 180 days | `/etc/systemd/journald@planier.conf` |
| Examples of configuration | `/usr/share/planier` |

### Without a package

For another Linux system with systemd. Download `planier-0.3.0-linux-amd64` and `SHA256SUMS`, and the archive "Source code", which holds the folder `packaging/`. In the folder where they are:

```sh
sha256sum --check --ignore-missing SHA256SUMS                      # must answer: planier-0.3.0-linux-amd64: OK
install -m 755 planier-0.3.0-linux-amd64 /usr/local/bin/planier    # copies it and makes it executable
planier version                                                    # must answer: planier 0.3.0
```

Then create what the package would have created, from the folder of the source code:

```sh
useradd --system --home-dir /nonexistent --shell /usr/sbin/nologin planier
install -d -m 750 -o root -g planier /etc/planier
install -d -m 700 -o planier -g planier /var/lib/planier
install -m 644 packaging/planier.service packaging/planier-agent.service /etc/systemd/system/
install -m 644 packaging/journald@planier.conf /etc/systemd/
install -d /usr/share/planier
install -m 644 packaging/*.json /usr/share/planier/
systemctl daemon-reload
```

If `sudo planier` answers "command not found", `sudo` leaves this folder out: write `/usr/local/bin/planier` in full.

### Or build it

You need git, [Go](https://go.dev/dl/) 1.27, and the tools `dpkg-deb` and `rpmbuild`, which come with `apt install dpkg rpm` on Debian and Ubuntu. The first command copies the repository, the second one selects the version, and the last one writes the same files in `dist/`:

```sh
git clone https://github.com/MrThomish/Planier.git && cd Planier
git checkout v0.3.0
sh scripts/build-release.sh final
```

With the version of Go given in the notes of the release, the program has the same checksum as the published one. To use exactly that one, write for example `GOTOOLCHAIN=go1.27.5` before `sh`. The packages hold this very program. Their own checksum also depends on the version of `dpkg-deb` or `rpmbuild`.

## 2. Configure with the assistant

`planier setup` asks a few questions in the terminal. Press Enter to accept the answer between brackets, and Ctrl+C to give up: nothing is written before you have seen a summary. It never replaces a file, so it refuses a machine that is already configured.

### The interface, first

On the machine of the interface, as root:

```sh
planier setup               # with a screen reader: planier setup -qr=false
```

Choose the interface, then answer:

| Question | To know before |
| --- | --- |
| Address of Planier | The name or the IP address that people will type in their browser. The certificate is made for it. |
| Services to read | For each machine: what runs on it, Kea, OpenVPN or both, and its address. For Proxmox VE, which needs no agent, create the [token](#6-proxmox-ve) first. |
| Options | All are off, Enter skips them: [lost access by e-mail](#lost-access-by-e-mail-optional), who is responsible for the data, whom to contact. |
| First administrator | A password of at least 15 characters, then a QR code to scan with an authenticator application. |

The assistant creates the certificates, the configuration and the account, then starts Planier. It ends with what remains to do, with the exact commands for your machines.

### Then each agent

For each machine, the first step made one file that ends with `.planier`. It holds the certificate and the key of this agent: copy it only by a means that nobody else reads, such as `scp`. For example, from the machine of the interface:

```sh
scp /root/planier-authority/dhcp.planier root@192.0.2.10:/root/
```

If `root` cannot sign in over SSH there, copy the file with your own account and give its place to the next command. On the machine of the agent, once the package is installed:

```sh
planier setup /root/dhcp.planier
```

The assistant finds the files of Kea or OpenVPN, gives the agent the right to read them and nothing else, checks, and starts it. An OpenVPN server that has just started writes its first sessions after a minute: until then, its file is empty and shown as "unsupported".

Then open TCP port 9443 of this machine to the interface only.

### To finish

- **Put the authority away.** Move the folder `/root/planier-authority` to a safe place, away from the machine of the interface. Its file `ca.key` can create access to all agents. You need it to add an agent, or to renew the certificates after 825 days.
- **Create your own account.** See [Accounts, in the browser](#accounts-in-the-browser).
- **Tell your browser about the authority.** Import `/etc/planier/ca.crt`, or use a certificate from an authority that it already trusts: replace `/etc/planier/web.crt` and `/etc/planier/web.key`.

### To add a machine later

The assistant does not change an existing configuration. With the folder of the authority at hand, create the certificate of the new agent as in section 3, configure its machine as in sections 4 and 5, and add it to `sources` in `/etc/planier/planier.json`. If the interface had no agent until then, it also needs its own certificate and the section `agent_tls` of the example. Then check and restart, as in section 7.

## 3. By hand: the certificates

Sections 3 to 7 do by hand what the assistant does.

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

## 4. By hand: on every machine

After copying the files, let Planier read them, and nobody else:

```sh
chown root:planier /etc/planier/*
chmod 640 /etc/planier/*
```

## 5. By hand: the agents

Copy one of the two examples, then replace its addresses with yours:

```sh
cp /usr/share/planier/agent-dhcp.json /etc/planier/agent.json     # beside Kea
cp /usr/share/planier/agent-vpn.json /etc/planier/agent.json      # beside OpenVPN
nano /etc/planier/agent.json
```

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

## 6. Proxmox VE

Nothing is installed on Proxmox VE: the interface reads its API with a token that can only read. On one of the servers, as root:

```sh
pveum user add planier@pve --comment "Planier, read-only"
pveum acl modify / --users planier@pve --roles PVEAuditor
pveum user token add planier@pve web --privsep 1
pveum acl modify / --tokens 'planier@pve!web' --roles PVEAuditor
pveum user token permissions planier@pve web
```

The user has no password, so nobody can sign in with it. The token has its own rights, which can never exceed those of the user: both need the role. The third command shows the secret **once**. The last one must list only rights that end with `.Audit`: Planier refuses a token that has any other.

The assistant asks for this secret, and for a copy of the certificate below. By hand, on the machine of the interface, write the token in `/etc/planier/pve-token`, on one line, without leaving it in the history of the shell:

```sh
install -m 640 -o root -g planier /dev/null /etc/planier/pve-token
nano /etc/planier/pve-token     # planier@pve!web=THE-SECRET
```

Copy `/etc/pve/pve-root-ca.pem` of Proxmox VE, which is a public certificate, to `/etc/planier/pve-root-ca.pem`. Leave `ca_file` out if the web interface of Proxmox VE has a certificate that the system already trusts. The address in `url` must be one of those in the certificate, usually the IP address or the name of the server.

Open TCP port 8006 of Proxmox VE to the interface.

To remove this access: `pveum user delete planier@pve`, which also deletes the token.

> From version 9.3, Proxmox VE renews its authority by itself. Copy the file again if Planier says that the certificate is not trusted.

## 7. By hand: the interface

Copy `/usr/share/planier/planier.json` to `/etc/planier/planier.json` and adapt it. Its section `privacy` fills in the page "Your data", which tells people who is responsible for their data. Except for private use at home, read [Personal data](privacy.md) before you open Planier to others.

The log of sign-ins is deleted after 180 days. To change this time, edit `/etc/systemd/journald@planier.conf`.

### The first administrator

```sh
chown root:planier /etc/planier/planier.json && chmod 640 /etc/planier/planier.json
planier user init -config /etc/planier/planier.json            # creates the key and the account "admin"
```

The second command asks for a password of at least 15 characters, then shows a QR code and the same key in letters: add one of them to an authenticator application, then type the code it shows. With a screen reader, add `-qr=false` to show the key only. Another name than `admin` can be given with `-name`.

It also creates `/etc/planier/users.key`, which encrypts the e-mail addresses and the second factors in `/var/lib/planier/users.json`, the only file that the interface writes. Back up both files, **in two different places**: together they give access, and the accounts cannot be read without the key.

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

### If AIDE watches the machine

[AIDE](https://aide.github.io/) reports the files that change on a machine. The rules that come with it on Debian do not know those of Planier:

- **On the machine of the interface**, the log is kept apart from that of the machine, in a folder of its own: `/var/log/journal/`, then the identifier of the machine followed by `.planier`. Each report names this folder, and `/run/systemd/journal.planier`.
- **On every machine where Planier runs**, systemd creates an empty folder again each time that the service starts: `/run/systemd/propagate/planier.service` for the interface, `/run/systemd/propagate/planier-agent.service` for an agent. The report names it after each restart.

On Debian 13, this adds the missing rules. The file is the same on every machine: rules about a folder that a machine does not have do nothing there.

```sh
cat > /etc/aide/aide.conf.d/31_aide_planier <<'END'
# The log of the Planier interface, which systemd keeps apart from that of the
# machine: the rules of 31_aide_systemd-journald, for the folder "….planier".
 /@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.planier$ d RecreatedDir
 /@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.planier/system\\.journal$ f VarFile-g-acl-xattrs
!/@@{SYSTEMD_JOURNAL}/@@{XMACHINEID}\\.planier/system\@[[:xdigit:]]{32}-[[:xdigit:]]{16}-[[:xdigit:]]{16}\\.journal$ f
 /@@{RUN}/systemd/journal\\.planier$ d RecreatedDir
!/@@{RUN}/systemd/journal\\.planier/(dev-log|io\\.systemd\\.journal|socket|stdout)$ s
!/@@{RUN}/systemd/journal\\.planier/(flushed|rotated|seqnum|synced)$ f
!/@@{RUN}/systemd/journal\\.planier/streams$ d
!/@@{RUN}/systemd/journal\\.planier/streams/[[:digit:]]+:[[:digit:]]+$ f
# The folder that systemd creates at each start of the interface or of an agent.
!/@@{RUN}/systemd/propagate/planier(-agent)?\\.service$ d
END
aide --config=/etc/aide/aide.conf --config-check     # says nothing when the rules are correct
```

AIDE no longer looks at the content of the log of the interface, but still reports a change of its owner or its mode, and any unknown file in its folder.

The next report lists the files that are no longer watched as removed, once. Read the whole report, because the next command accepts everything in it, not only what is about Planier. It makes the state of the last daily check the new reference:

```sh
cp -p /var/lib/aide/aide.db.new /var/lib/aide/aide.db
```

Two things still appear, on purpose: `/var/lib/planier/users.json` when an account changes, and the program and its services when you update Planier.

These rules use names that Debian 13 defines. On another system, exclude the same files in the way of its own configuration.

## Update and go back

Read the [changelog](../CHANGELOG.md) first: each version says what must be done when updating to it.

### With a package

Download and check the new package as in section 1, then install it over the previous one. Planier restarts if it was running. Your configuration, your accounts and the time you chose for the log do not change.

```sh
planier version                              # the version in place
apt install ./planier_0.3.1_amd64.deb        # AlmaLinux, Fedora: dnf install ./planier-0.3.1-1.x86_64.rpm
planier version                              # the new version
```

Restarting the interface signs everyone out. The help page then shows its new version, and the overview shows the version of each agent. Until all of them are updated, it says which ones differ from the interface. Their data stays readable in the meantime, unless the changelog says otherwise.

To go back, install the previous package again. Keep its file for this:

```sh
apt install --allow-downgrades ./planier_0.3.0_amd64.deb     # AlmaLinux, Fedora: dnf downgrade ./planier-0.3.0-1.x86_64.rpm
```

To check later that the installed program is still the published one, compare the answer of `sha256sum /usr/bin/planier` with the checksum in the notes of the release.

### Without a package

Download and check the new program as in section 1, without installing it. Then keep the previous one next to it:

```sh
planier version                                                    # the version in place
cp -p /usr/local/bin/planier /usr/local/bin/planier.previous       # keeps it
install -m 755 planier-0.3.0-linux-amd64 /usr/local/bin/planier    # puts the new one in place
planier version                                                    # the new version
systemctl restart planier-agent                                    # on the machine of the interface: planier
```

The changelog says when the files of `packaging/` must be copied again. To go back:

```sh
install -m 755 /usr/local/bin/planier.previous /usr/local/bin/planier
systemctl restart planier-agent                                    # on the machine of the interface: planier
```

Planier keeps no data but the accounts. When a version changes their file, its section below says how to go back.

### From a manual installation to the package

For versions 0.1.0 and 0.2.0, or later ones installed without a package. Do this on each machine, in any order. Your configuration, your certificates, your accounts and the access you gave to the files of Kea or OpenVPN stay as they are.

First install the package as in section 1. It says that the program installed by hand is still the one in use, and changes nothing. Then put that one aside, and use the package:

```sh
install -d -m 700 /root/planier-manual                                                     # to go back
mv /usr/local/bin/planier* /etc/systemd/system/planier*.service /root/planier-manual/      # puts the manual files aside
hash -r                                                                                    # makes this terminal forget where the old program was
systemctl daemon-reload
systemctl reenable planier-agent                                                           # on the machine of the interface: planier
systemctl restart planier-agent                                                            # on the machine of the interface: planier
planier version                                                                            # the version of the package
systemctl status planier-agent --no-pager                                                  # must say "active (running)"
```

If you had changed a service file in `/etc/systemd/system/` itself, write your change again with `systemctl edit planier-agent`. What was already written with `systemctl edit` still applies.

On the machine of the interface, coming from 0.1.0 or 0.2.0, go on with the next section.

To go back, remove the package, then put the manual files in place again. The folder `/etc/planier` stays:

```sh
apt remove planier                                                                         # AlmaLinux, Fedora: dnf remove planier
mv /root/planier-manual/planier*.service /etc/systemd/system/
mv /root/planier-manual/planier* /usr/local/bin/
hash -r
systemctl daemon-reload
systemctl enable --now planier-agent                                                       # on the machine of the interface: planier
```

Once you are sure to stay: `rm -r /root/planier-manual`

### From 0.2.0 to 0.3.0: accounts

The new program reads the files of version 0.2.0 as they are. Everyone keeps their password, their second factor and what they see. Until the steps below are done, accounts can be seen in the interface but not changed, and nobody is an administrator.

First put the new program in place on the machine of the interface, preferably [with the package](#from-a-manual-installation-to-the-package). **Without the package**, also replace the files of the service, which let the interface write its accounts and keep its log apart. If you had changed `planier.service`, add the lines `StateDirectory=planier` and `StateDirectoryMode=0700` to yours instead.

```sh
# only without the package, from the folder of the source code:
install -d -m 700 -o planier -g planier /var/lib/planier
install -m 644 packaging/planier.service /etc/systemd/system/
install -m 644 packaging/journald@planier.conf /etc/systemd/
```

Then, with or without the package:

```sh
cp -p /etc/planier/planier.json /etc/planier/planier.json.previous                               # to go back
install -m 600 -o planier -g planier /etc/planier/users.json /var/lib/planier/users.json         # copies them there
nano /etc/planier/planier.json                                                                   # see below
```

In the editor, replace the line `"users_file"` with these two:

```
  "users_file": "/var/lib/planier/users.json",
  "users_key": "/etc/planier/users.key",
```

Save, then:

```sh
planier user init -config /etc/planier/planier.json                              # creates the key and the account "admin"
runuser -u planier -- planier serve -config /etc/planier/planier.json -check     # must say that 1 account can manage the others
systemctl daemon-reload
systemctl restart planier
```

Sign in with `admin` and give your usual account the role of administrator in **Administration**. Sign in with it, then block `admin`.

Version 0.2.0 refuses the new files. To go back to it, first put its configuration in place again, then the previous program, as described above for the package or without it. Changes of accounts made since the update are then lost:

```sh
cp -p /etc/planier/planier.json.previous /etc/planier/planier.json
```

Once you are sure to stay, delete the old accounts file. It holds the second factors in clear: `rm /etc/planier/users.json`

## Remove

With the package, this stops the services and deletes the program. The configuration and the accounts stay:

```sh
apt remove planier          # AlmaLinux, Fedora: dnf remove planier
```

Without the package:

```sh
systemctl disable --now planier-agent   # or planier
rm /usr/local/bin/planier* /etc/systemd/system/planier*.service
rm -r /usr/share/planier
```

Then, in both cases, to delete the rest as well. This cannot be undone. If you created the authority on this machine, copy its folder elsewhere first:

```sh
rm -rf /etc/planier /etc/systemd/system/planier*.d     # configuration, certificates, access to the files of Kea
rm -rf /var/lib/planier                                # the accounts, on the machine of the interface
rm -rf /var/log/journal/*.planier                      # the log of sign-ins
rm -f /etc/tmpfiles.d/10-planier-openvpn.conf /etc/systemd/journald@planier.conf*
userdel planier
```

On Debian and Ubuntu, `apt purge planier` deletes the accounts, their key and the log of sign-ins by itself, but leaves your configuration and your certificates.
