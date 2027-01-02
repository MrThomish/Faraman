# Architecture and security

## Overview

| Package | Role |
| --- | --- |
| `cmd/faraman` | Command line |
| `internal/contract` | Document exchanged between modules and interface, and its checks |
| `internal/module` | What a module is, and how it is isolated |
| `internal/module/chrony`, `internal/module/kea`, `internal/module/linux`, `internal/module/openvpn`, `internal/module/proxmox`, `internal/module/wireguard` | The modules, which share `internal/module/view` |
| `internal/modules` | List of the modules built in |
| `internal/agent` | Serves the documents of the modules |
| `internal/limit` | Bounds what strangers, agents and services can take of the memory |
| `internal/collector` | Reads the agents and the modules without agent, keeps the last answer |
| `internal/auth` | Accounts, groups, second factor, sessions |
| `internal/pki` | Certificates between interface and agents |
| `internal/config`, `internal/jsonc` | Configuration files, and the form of JSON with comments that they use |
| `internal/mail` | Messages about lost access, sent to a mail server |
| `internal/qr` | QR code of the second factor |
| `internal/webcert` | Certificate of the pages: request, checks, trial |
| `internal/setup` | Assistant that configures a machine, `faraman setup` |
| `internal/web` | Pages, texts and styles |
| `internal/demo` | Made-up services for the demonstration |

The interface depends on the contract only. It contains nothing about DHCP, VPN or virtualisation.

## Path of the data

1. Every 30 seconds, the collector asks each agent for `GET /v1/documents`. When the interface has just started and an agent does not listen yet, it asks again after 1, 2, 4, 8, then 16 seconds.
2. The agent runs its modules at the same time, each with a time limit. A module that crashes or hangs gives an "unreachable" document; the others are not affected.
3. The collector checks every cell against the contract. It refuses a doubtful answer as a whole.
   A service that is read over the network has no agent: the collector runs its module itself, with the same limits and checks.
4. Pages are built from memory. If a reading fails, the last data stays visible and is marked as old. What was good in it is then shown as neutral, because nobody knows whether it still is. A problem stays one.

The agent also gives the version of its program. The overview shows it apart from the state of the data, because they are two different things: an agent of another version can give data that is complete and up to date. A difference is said in words, and is not counted among the sources that need attention. The interface and the agents can be updated in any order as long as they speak the same version of the [contract](contract.md).

## Choices

- **Go, one file.** The interface, its texts and styles are inside the program. The only dependencies are `golang.org/x/crypto`, `golang.org/x/sys` and `golang.org/x/term`, maintained by the Go team.
- **Pages made by the server.** They work without JavaScript, which keeps them light, robust and accessible. Two small scripts add comfort: one tells the reader that a page is getting old and remembers which services are unfolded in the menu, the other lets the blocks of the overview be dragged. Dragging sends the same form as the menu of the block, and the server alone decides the result.
- **Choices of display in cookies.** Colours, theme, language, unfolded menu and layout of the overview stay in the browser of the reader, so they are not part of the accounts. A layout holds only the identifiers of services and tables, and the word for the list of the machines. It is checked at each reading, and never gives access to anything: a block is looked up among what the reader can see.
- **No silent failure on a customised overview.** The summary counts every service, and names those in trouble whose block was removed.
- **Services and machines, each in their place.** An agent often reads a service and the machine on which it runs. The services are in the menu, by source; the machines are together on one page and in one block of the overview, whether they also run a service or not. So nothing is there twice, and nobody has to know which source holds a machine. Only the display knows of it: the configuration, the addresses of the pages and the rights go by source. For this, the interface recognises the documents of one module by its name, `linux`, and treats all the others alike. The virtual machines of Proxmox VE stay in their own table. When one of them is also one of these machines, the page of the [device](#one-page-for-a-device) shows both.
- **No database.** Data is read again after a restart. Sessions are in memory, so a restart signs everyone out. The accounts are one file, replaced as a whole at each change.
- **One folder to write.** The interface only writes the accounts and the certificate of its own pages, in the only folder where systemd lets it. The configuration and the key of the accounts stay out of its reach.
- **An assistant, not a second way to install.** `faraman setup` writes the files that the guide describes, and nothing that a person could not write. It asks in plain lines, prepares everything in memory, writes after a summary, and never replaces a file. The interface asks for the certificates of all agents at once, so that each agent needs one file and no question about security. The authority stays in a folder of root that the service cannot open.
- **A port below 1024 without root.** Linux reserves these ports. When port 443 is chosen, systemd gives the service of the interface the right to open them, `CAP_NET_BIND_SERVICE`, and no other: it still runs as an ordinary user. The right is in a file of its own, `faraman.service.d/setup.conf`, which does not exist for another port.
- **The interface alone in the image.** It only needs the network and three folders. An agent needs the files of a service and the groups of its machine, which a container would have to be given one by one: it would be longer to install, and no better kept apart than by systemd. The image starts from nothing and adds the program and the public authorities, so it has no system to update.
- **Two users.** The interface runs as `faraman`, and an agent as `faraman-agent`, in the group `faraman` that opens the configuration to both. On a machine that has the two, someone who takes over the agent reaches neither the accounts nor the keys and passwords of the interface: systemd hides these files from the agent, and the other user keeps it out of the memory and the open files of the interface.
- **Files rather than control sockets.** The sockets of Kea and OpenVPN also accept commands that change the service. For WireGuard, chrony and the state of a Linux machine, files do not say everything: see [below](#reading-wireguard).

## One page for a device

A lease, a virtual machine, a request to the time server and a Linux machine can all be the same device. Its page gathers the rows that several services hold about it, and shows nothing that is not already in their tables. It is opened from the first cell of a row whose MAC address is known.

- **The MAC address identifies the device**, and nothing else does. Kea gives it for each lease, Proxmox VE for each card of a virtual machine, and the kernel for those of a Linux machine. The other cards of the same virtual machine or Linux machine belong to the same device.
- **An IP address is a link only while a lease proves it.** chrony only sees IP addresses, and the same one can go from one device to another. A row of chrony is shown when a lease that is active now, in data just read, gives this address to the device, and when no other source gives it to another one. If the last request came before the start of the lease, the page says that another device may have made it.
- **The same name proves nothing.** Neither OpenVPN nor WireGuard knows a MAC address. Their sessions are shown when their name is that of the device, in a frame of their own that says so. `laptop` and `laptop.home.example` count as the same name, `laptop-2` does not.
- **Two rows of the same service are both shown.** A virtual machine restored beside the original one can have the same MAC address.
- **One page for each MAC address.** Phones and some computers use a different one on each Wi-Fi network, and can [change it over time](https://support.apple.com/en-us/102509). Nothing ties these addresses together.
- **The rights do not change.** The page is made from the sources that its reader can see. It says when one of them could not be read, since something may then be missing.
- **The MAC address is a parameter of the page,** not a part of its path, like the words of a search: what the interface can write about a request holds its path without its parameters.

## Accounts and rights

- **Rights by group.** A group holds sources; an account sees those of its groups. An administrator sees everything and manages the accounts. What an account may not see does not exist for it: the menu, the search, the pages, the exports and the overview never name it, and its address answers "not found". The filter is in one place, `Server.states`, and a test refuses a page that goes round it.
- **Hidden by default.** A new account sees nothing. A new source is seen by the administrators, and by the groups to which an administrator gave all sources, those to come included.
- **Read at each request.** A change of rights, a block or a removal applies to the open sessions at once.
- **An account for emergencies.** The first administrator comes from the command line. It cannot be removed, only blocked, and the block has no effect while no other administrator can sign in. This is computed at each sign-in, not written, so nothing can be forgotten.
- **Nobody knows the password of someone else.** An administrator gives a link instead, which works once, for 24 hours at most. Only its hash is kept. After a reset of the password alone, the link also asks for the second factor, and the other way round.
- **Asked again before a change.** Changing an account needs the password and a new code, then nothing more for 10 minutes. The session gets a new token at that moment. This follows the advice of OWASP on [sessions](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) and [second factors](https://cheatsheetseries.owasp.org/cheatsheets/Multifactor_Authentication_Cheat_Sheet.html).
- **Passwords.** 12 characters at least, 15 for an administrator, with three kinds of characters under 20. Long sentences are welcome. The lengths follow the [ANSSI guide](https://messervices.cyber.gouv.fr/guides/recommandations-relatives-lauthentification-multifacteur-et-aux-mots-de-passe). The name of the account, sequences and repetitions do not count.
- **Encryption.** E-mail addresses and second factors are encrypted with AES-256-GCM, each value being tied to its account. The key is in a file of its own that the interface can read but not change.
- **Lost access, by e-mail.** This is an option, for those who have a mail server. A link replaces one factor and always asks for the other: reading the mailbox of someone does not open Faraman. Both this rule and a notice after each change follow [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html), section 4.2. Who lost both asks an administrator.
- **Asking changes nothing.** The current password and second factor work until the link is used, within one hour. The page gives the same answer for any name, before it looks for the account, and the address in links comes from the configuration, not from the request. This follows OWASP on [forgotten passwords](https://cheatsheetseries.owasp.org/cheatsheets/Forgot_Password_Cheat_Sheet.html).
- **A trace of each change.** The system log says who changed which account, from which address. It never holds an e-mail address, a link, or what was typed in a sign-in that failed.

## The certificate of the pages

An administrator can have it signed by the authority of their choice, as the [installation guide](install.md#the-certificate-of-the-pages) explains.

- **On trial first.** Faraman cannot know whether the browsers of its readers trust an authority. A wrong certificate would lock everyone out, and the page that corrects it with them. So a new one serves for 10 minutes, then the previous one comes back, unless someone who reached the pages through the new one keeps it. Faraman remembers which certificate each connection was given, because browsers keep connections open: an old one proves nothing. The trial is only in memory, so a restart ends it too.
- **Browsers are not told to insist too early.** Faraman asks browsers to accept no other certificate than a good one for a year, with the header `Strict-Transport-Security`. A browser that knows the authority of a certificate on trial would then refuse the previous one, [without letting people go on](https://www.rfc-editor.org/rfc/rfc6797#section-12.1). The header is therefore left out during a trial, and on the connections that began during one.
- **No restart.** The certificate is chosen at each connection. A browser can resume a session of before without being shown a certificate: Faraman only accepts it if the same certificate still serves, and never during a trial.
- **The key stays here.** It is made on the machine, on the curve P-256 like those of `internal/pki`, and nothing in the pages gives it. A file that holds a private key is refused, and never shown again in the form.
- **Not the agents.** Their certificates and the authority that signs them stay out of the pages: someone who takes over the interface could otherwise create false agents.
- **A way back without the pages.** `faraman certificate original` deletes the certificate made in the interface, and the running program sees it at the next connection. Root runs this command in a folder that belongs to the service, so it follows no link that leads elsewhere.

## Personal data

What is held about people, for how long, and where the law comes in is in [privacy.md](privacy.md). Three choices follow from it:

- **The log is kept apart.** It is the only place where Faraman leaves a trace of people over time. The systemd unit gives it a [journal namespace](https://manpages.debian.org/trixie/systemd/systemd-journald.service.8.en.html), so that it has its own time limit without changing the log of the machine.
- **Nothing is guessed about the installation.** The page "Your data" states what the program does. Who is responsible comes from the configuration, and the page says so when it was not given.
- **People see and correct their own data.** The page "Account" shows all that the accounts file and the memory hold about its reader, and gives it as a file. The e-mail address is optional. Deleting an account removes all of it at once. Ended sessions leave the memory within a minute, failed tries after an hour.

## Reading Kea

Kea appends a line to its lease file at each change, and the last line about an address wins. A cleanup, hourly by default, spreads leases over several files for a moment. The module reads them in the order Kea itself uses when it starts, and starts again if a file moved in the meantime.

Files do not say whether Kea is running. A quiet network and a stopped server look the same until leases expire.

## Reading OpenVPN

OpenVPN rewrites its status file in place. The module reads it until two readings are identical, and checks that the end marker is there. When the file is no longer updated, the document says so.

## Reading WireGuard

WireGuard writes no file about its sessions, and the kernel answers [the same right](https://github.com/torvalds/linux/blob/v6.12/drivers/net/wireguard/netlink.c), `CAP_NET_ADMIN`, for reading and for changing. Its answer holds the private key. An agent with this right could change the addresses, the routes and the firewall of the machine, so it does not get it:

- **A service that only answers.** systemd listens on a socket reserved to the group `faraman`, and starts for each connection the service `faraman-wireguard@`, which comes with the package. It runs `wg show` with fixed arguments, as a user that exists only during the answer, with this single right. Nothing sent to the socket is read.
- **One command for each answer.** A shell runs the questions one after the other, from a text written in the service. With one command for each, systemd prepares the limits of the service as many times: on a machine slowed down to a tenth of a processor, the answer of chrony took 2.8 seconds instead of 0.4.
- **An answer serves for a few minutes.** systemd starts a service for each connection, and the Linux audit system writes it down each time. The agent keeps the last answer, 2 minutes for WireGuard, 5 for chrony and 15 for AIDE. For the first two, it says how old this answer is, in `data_at`. That of AIDE holds the date of the check. An answer that shows a problem serves for 20 seconds, then twice as long each time that the problem is still there, up to the usual time: a service that has just started is soon seen right, and one that stays stopped does not fill the log.
- **Two barriers against the network.** `RestrictAddressFamilies` leaves netlink only to the service of WireGuard, but the [manual of systemd](https://manpages.debian.org/trixie/systemd/systemd.exec.5.en.html) says that it only covers one way to open a socket, and not `io_uring`. `IPAddressDeny=any` stays for this reason, although it doubles the lines of the audit log.
- **No question about a private key.** [`wg show all dump`](https://git.zx2c4.com/wireguard-tools/about/src/man/wg.8) would give everything at once, with the private and the preshared keys. The service asks for each other thing apart, so that no key has to be taken out of an answer afterwards. A test refuses any other question.
- **Session, not connection.** WireGuard has no connected state. Without a new handshake, a key is refused [after 180 seconds](https://www.wireguard.com/papers/wireguard.pdf): the module calls a session open until then.
- **An interface that cannot be read is named.** The service first asks for the list of the interfaces. If one of them is missing from the other answers, the document is `partial` and says which.
- **Two ways to write the endpoints.** The versions of `wg` up to 1.0.20210914 name an interface once, the later ones before each peer. Both are read.
- **Stopped is not empty.** Without any interface, WireGuard is said not to run. An empty table would mean that nobody has an access.
- **Names.** WireGuard has none. The administrator can give them in the configuration of the agent. The file `/etc/wireguard/*.conf`, where some write them as comments, is not read: it holds the private key.

## Reading chrony

chrony writes no file that says whether the clock is right. Its program `chronyc` can ask it in two ways, and only one of them is harmless:

| Way | Who can use it | What it allows |
| --- | --- | --- |
| The local port, UDP 323 | Any program of the machine | A few questions. A command that would change something is refused, as [its manual](https://chrony-project.org/doc/4.8/chronyc.html) says and as we checked |
| The Unix socket, in `/run/chrony` | root and the user of chrony | Everything, for example stepping the clock |

By default, the agent uses the first one, with `-h 127.0.0.1,::1` so that `chronyc` never tries the second. It asks for `tracking`, `sources` and `sourcename`, whose form chrony [calls stable](https://chrony-project.org/doc/4.8/chrony.conf.html) from one version to another, and reads the output made for programs.

- **Another way, when the port is not enough.** `cmdport 0` closes it, on machines that are hardened. Open, it still refuses to list the clients. The setting `opencommands` would open this list, but it exists only since chrony 4.7, which Debian 13 and Ubuntu 24.04 do not have, asks to change the configuration of chrony, and opens the list to every program of the machine. So systemd listens on a socket reserved to the group `faraman`, and starts for each connection a service that asks `chronyc` for the clock, the sources, their names and the clients, as the user of chrony, without network nor any other right. Nothing sent to this socket is read. If this service were taken over, it could change the clock: this is why its commands are fixed, and why the agent is not given the user of chrony. It is written as [that of WireGuard](#reading-wireguard).
- **The clients are an option of their own.** The service always gives them, to the agent of the same machine only. Without the setting `clients`, the agent drops this part at once.
- **Names, only when they are sure.** Through the socket, the names come from a second list of the same sources, in the same order. If the two lists differ, no name is shown.
- **A list cut short is refused.** `chronyc` prints no end mark. A second question, whose answer has another number of fields, serves as one.
- **Synchronised, or not any more.** chrony calls itself synchronised long after its last source stopped answering, because its clock stays right for a while. The module says so when no source is selected.
- **The largest possible error** follows the formula of the manual: offset, plus root dispersion, plus half of the root delay.
- **Names.** The sources are shown with the name written in the configuration, asked from chrony and not from the DNS. The addresses of the clients are not turned into names either: the search finds the same address in the DHCP leases.

## Reading a Linux machine

Files give the name of the system, the kernels, the disks and the certificates. For the rest, the agent runs programs of the system. It gives them fixed arguments, that nothing received from the network can change:

| Program | What for | Why it changes nothing |
| --- | --- | --- |
| `systemctl show` | Start of the machine, services that failed | It only prints properties |
| `apt-get --simulate dist-upgrade` | Updates that wait. Asked a second time with the repositories of security alone, because a package can hold a correction that another repository gives in a later version | A [simulation](https://manpages.debian.org/trixie/apt/apt-get.8.en.html), open to any user, which takes no lock |
| `dnf --cacheonly` with `repolist`, `repoquery` and `updateinfo list` or `advisory list`, `rpm --query` | The same on AlmaLinux and Fedora | Queries, in the lists that the machine has already downloaded |

The agent runs as an ordinary user, whom systemd, apt and dnf let read and refuse the rest. This does not depend on the care of the module: the user `faraman-agent` has no right to install or restart anything, and the service cannot gain any (`NoNewPrivileges`).

- **Three more rights for the service.** `packaging/agent-linux.conf` opens local sockets, without which `systemctl` cannot reach systemd, shows `/home` in reading only, so that a disk mounted there can be measured, and raises the limit of memory, because apt and dnf need up to 164 MB for a moment. An agent that does not read the state of its machine does not get them.
- **An unknown state has no table.** An empty table would say that nothing failed or that no update waits. When systemd or the package manager does not answer, the table is left out, and the document says why.
- **All or nothing for the updates.** The number of lines read must match the one that apt announces. An unknown line makes the whole count unknown.
- **Counted once an hour,** and when a package or a list changes, because it takes a second or two of processor time. The date of the lists says how far this count goes.
- **A setting that cannot be read.** `apt` then leaves a repository out with a mere warning, dnf 4 without a word, and both give a count that looks right. The module reads the warnings of `apt`, tries by itself to open the settings and the lists of dnf, and shows no count but the name of the file. It takes no right for this: the administrator decides.
- **Restart.** Debian and Ubuntu create the file `/run/reboot-required` when a package needs one. On every system, the running kernel is compared with those in `/boot` that have the same flavour. Where only root can enter `/boot`, the lists of files that `dpkg` keeps for each package name them too. The modules of the kernels, in `/usr/lib/modules`, would say it on every system, but the service of the agent hides this folder. In a container, where the kernel is that of the host, nothing is said.
- **Certificates.** The agent reads the files it was given, and never sends a private key that would be beside the certificate. It can also ask a service for its certificate, then closes the connection without sending anything. It reads such a certificate without trusting it, since an expired one must be shown too.
- **The result of AIDE, not its report.** The report names files of the machine and gives their checksums, and only the user of AIDE and the group `adm` can read it, who also read the other logs. So systemd listens on a socket reserved to the group `faraman`, as [for WireGuard](#reading-wireguard). The service `faraman-aide@` runs as the user of AIDE, without any other right and without the network. Its fixed text gives the date of the report, how AIDE ended, its totals, and the date of the reference: no name of a file passes. It neither starts a check nor writes anything.
- **What AIDE says of itself is not enough.** The daily check of Debian ends without an error even when files changed, so systemd cannot say it. And without a reference, its report still holds "AIDE detected no changes". The module reads the [exit code](https://manpages.debian.org/trixie/aide/aide.1.en.html) of AIDE that the report gives, wants the last line of this report, and compares the code with the totals. Whatever does not agree is not shown.
- **Network cards.** The agent reads the MAC addresses in [`/sys/class/net`](https://www.kernel.org/doc/Documentation/ABI/testing/sysfs-class-net), which any user can read. They only serve to find the [other rows of the same device](#one-page-for-a-device). The agent gives those of the cards that a driver runs, also in a virtual machine, of the bridges and groups above them, and, in a container, of the card that leads to its host. Those that Docker, WireGuard and others make inside the machine are left out.
- **Disks.** The network ones are left out: a server that is off would block the reading. One that the agent cannot reach is listed without its space, and named in a message, except under `/boot`: closing it is a usual protection, not a fault.

## Reading Proxmox VE

Three requests give everything but the settings of the guests: `/version`, `/access/permissions` and `/cluster/resources`. One more per guest reads its settings, for its network cards and its start with the host. One more per host lists its backup tasks, and one more per task reads its log, once, when it saved several guests.

- **Only reading.** The API can also change everything. The module sends `GET` requests only, and refuses a token that holds any right other than the `.Audit` ones, which is what the role `PVEAuditor` gives. One of them, `VM.GuestAgent.Audit`, lets the token ask the guest agent of a machine for its state: Faraman never does.
- **No silent gap.** Proxmox VE leaves out what a token may not see, without an error. The module checks that the token can read everything under `/nodes`, `/storage` and `/vms`, and says what is missing. One case escapes it: an exception with the role `NoAccess` on a single guest, host or storage. Proxmox VE lists it nowhere, and what it hides is then missing without a message.
- **Backups, from the tasks.** The [list of the files](https://github.com/proxmox/pve-storage/blob/master/src/PVE/Storage.pm) on a storage only names the backups to who has the right to make some (`check_volume_access`), so the token does not get it. The tasks only ask for `Sys.Audit`. Proxmox VE names the guest of a task when it saved a single one. Otherwise only its log does: the module looks there for the lines that [`vzdump`](https://github.com/proxmox/pve-manager/blob/master/PVE/VZDump.pm) writes at the start and at the end of each guest, and drops the rest. Without a successful backup, it says "None known" only if it read everything that Proxmox VE remembers, and "Not known" otherwise, for example when a host is offline.
- **No guest agent.** It would give the IP addresses, but its requests are run inside the guests. The MAC address links a guest to its DHCP lease instead.
- **Running time.** For a virtual machine, Proxmox VE gives the [age of the QEMU process](https://github.com/proxmox/qemu-server/blob/master/src/PVE/QemuServer.pm), in `vmstatus`. A restart from inside the machine, or the button "Reset", keeps this process. A stop and start, the button "Reboot" and a live migration make a new one. A container has no such gap: Proxmox VE starts it again even when the restart was asked from inside. The real age of the system of a virtual machine is known to that system only.
- **Measures.** They come from `pvestatd`, about every 10 seconds. When it stops, Proxmox VE gives the state "unknown", and the document says so.
- **A host that is offline in a cluster.** Proxmox VE says so at once, but [repeats the last measures](https://github.com/proxmox/pve-cluster/blob/master/src/pmxcfs/status.c) of its machines and storage for 5 minutes (`rrd_entry_is_old`). Faraman shows them as "no recent measure" straight away. It does not ask for the settings of these machines either: Proxmox VE would wait for the missing host, and the cards of the other ones would not arrive in time.

## Security

| Threat | Answer |
| --- | --- |
| Someone reads an agent | Mutual TLS 1.3. The agent requires a certificate from the private authority, valid for a client and named `faraman-interface`. |
| An agent is compromised | Its certificate identifies a server only: it cannot read other agents. Its answers are checked and escaped. On the machine of the interface, it runs as another user, from whom the keys and the accounts are hidden. |
| The interface is compromised | The attacker sees what it shows, can read the agents, and can change the accounts of Faraman and the certificate of its pages, not those of the agents. Agents accept one request without parameter, so services cannot be changed this way. It also gets the token of Proxmox VE, which only reads. |
| The token of Proxmox VE is stolen | It can read the settings of the guests and of the hosts, not change them. It is kept in a file of its own, sent only to a server whose certificate is trusted, and can be revoked in Proxmox VE. |
| A secret of the configuration leaks | The module decodes only the fields it shows, and error messages never quote the file. Values of DHCP options are shown: do not store a secret there. |
| A password is guessed | Argon2id, mandatory second factor, single-use codes, growing delays by address and by account. An IPv6 address counts with its whole network, `/64`, because one machine can usually take any address of it ([RFC 8981](https://www.rfc-editor.org/rfc/rfc8981)). |
| Someone without an account floods the interface or an agent | 400 connections at most for the interface, 50 for an agent: whoever has the most loses the oldest of theirs, so that the others still get in. Passwords are checked one at a time, and the queue is short: past it, the answer is to try again later. HTTP/2 is not offered, because one connection could then ask for a hundred pages and read none. Forms of more than 16 KiB are refused, 64 KiB for the certificate that an administrator sends. |
| An agent or a Proxmox VE gives endless answers | [Limits](contract.md#limits) on the answer of an agent, checked before it is decoded, one answer at a time. The same for the API of Proxmox VE. An answer that is too large is refused as a whole, and the last data stays. |
| An account asks for many large pages | 12 at a time for an account, 24 in all, then the page says to try again. A page shows 2,000 rows at most and is sent as it is written, as the CSV files are. |
| A session is stolen | Cookie `__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`; end after 2 hours without activity, or 24 hours at most. It does not suffice to change an account or the certificate of the pages, and an administrator can end it. |
| The accounts file leaks, for example in a backup | Passwords are hashed, second factors and e-mail addresses are encrypted. The key is not in the same folder. |
| The folder of the certificate made in the interface leaks | Its private key is there, readable by the service only. Who has it can imitate the pages until the authority revokes the certificate or it expires: a new request makes another key. |
| A wrong certificate locks everyone out | It is on trial for 10 minutes, then the previous one comes back. A command brings the original one back. |
| An access link is stolen | It works once, for 24 hours at most, and its owner notices that it no longer works. It opens no session. After a reset of one factor, the other is still required. |
| Someone reads the mailbox of an account | A link sent by e-mail also asks for the other factor. Each change is announced to the address in place before it. |
| Someone floods a mailbox with links | 3 requests an hour for a name, 10 for an IP address or an IPv6 network. Existing or not, a name gets the same answer. Refused requests are not remembered, so that they cannot make Faraman forget the others. |
| The mail server is listened to or imitated | TLS is mandatory and the certificate is checked, unless the server is on the same machine. The password of the mailbox is in a file of its own and is never sent without TLS. |
| Someone sees more than their rights | One filter for all pages, applied at each request. Rights that make no sense in the accounts file stop the program rather than being guessed. |
| Another site acts for the reader | Requests from other origins are refused, and the content security policy allows no outside resource. |
| Someone takes data away as a file | Each table saved as CSV is written in the log, with the account and the IP address. |
| Someone uses the agent to run a program | The agent accepts one request without parameter. The programs and their arguments are written in the code, except the names of packages given back to `rpm`, which come from dnf, and the addresses of the sources given back to `chronyc`, whose form is checked. No shell is used. The three services that answer for the agent do use one, with a text that nothing completes: what is sent to their sockets is not read. |
| A device gives itself a hostile name | Names are escaped in pages. In CSV files, formulas are neutralised. |

Known limits:

- Who can read both the accounts file and its key, as the interface does, can compute the codes of everyone.
- The minimum length of a password is checked when it is chosen. An account that becomes administrator later keeps a password that may be shorter than 15 characters.
- Faraman cannot know that a phone was lost. The first administrator is let in again when the others are blocked, removed or reset, not when they cannot find their phone: `faraman user init` is the way back.
- The link of a new account is not sent by e-mail: it would open the account alone. An administrator hands it over by another means.
- Messages are not kept: those that wait when the interface stops, or that the mail server refuses, are lost. The log says so for refused ones.
- Someone who fails repeatedly with the name of an account delays its owner by 15 minutes at most each time.
- Behind a reverse proxy, Faraman sees one address only, and the limits by address apply to everybody together: do not put it behind one for now.
- Many machines together, each with a few connections, can still make the interface slow or keep people out while it lasts. A firewall in front of it, or a VPN, is the answer to that.
- Raspberry Pi OS does not apply the limits of memory of the service files unless a setting [turns them on](install.md#on-an-arm-processor). Those of the program itself, given above, hold everywhere.
- An expired certificate between the interface and an agent is reported only once it has expired. The page "Certificate" gives the date of that of the pages, but sends no warning and does not renew it.
- Faraman does not check whether its authority has revoked the certificate of the pages.
