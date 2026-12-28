# Architecture and security

## Overview

| Package | Role |
| --- | --- |
| `cmd/planier` | Command line |
| `internal/contract` | Document exchanged between modules and interface, and its checks |
| `internal/module` | What a module is, and how it is isolated |
| `internal/module/kea`, `internal/module/openvpn`, `internal/module/proxmox` | The modules |
| `internal/modules` | List of the modules built in |
| `internal/agent` | Serves the documents of the modules |
| `internal/collector` | Reads the agents and the modules without agent, keeps the last answer |
| `internal/auth` | Accounts, second factor, sessions |
| `internal/pki` | Certificates between interface and agents |
| `internal/web` | Pages, texts and styles |
| `internal/demo` | Made-up services for the demonstration |

The interface depends on the contract only. It contains nothing about DHCP, VPN or virtualisation.

## Path of the data

1. Every 30 seconds, the collector asks each agent for `GET /v1/documents`.
2. The agent runs its modules at the same time, each with a time limit. A module that crashes or hangs gives an "unreachable" document; the others are not affected.
3. The collector checks every cell against the contract. It refuses a doubtful answer as a whole.
   A service that is read over the network has no agent: the collector runs its module itself, with the same limits and checks.
4. Pages are built from memory. If a reading fails, the last data stays visible and is marked as old.

## Choices

- **Go, one file.** The interface, its texts and styles are inside the program. The only dependencies are `golang.org/x/crypto` and `golang.org/x/term`, maintained by the Go team, and `golang.org/x/sys` that they use.
- **Pages made by the server.** They work without JavaScript, which keeps them light, robust and accessible. The only script tells the reader that a page is getting old, and remembers which services are unfolded in the menu.
- **Choices of display in cookies.** Theme, language, unfolded menu and layout of the overview stay in the browser of the reader, so the interface has nothing to write. A layout holds only the identifiers of services and tables. It is checked at each reading, and never gives access to anything: a block is looked up among what the reader can see.
- **No silent failure on a customised overview.** The summary counts every service, and names those in trouble whose block was removed.
- **No database.** Data is read again after a restart. Sessions are in memory, so a restart signs everyone out.
- **Files rather than control sockets.** The sockets of Kea and OpenVPN also accept commands that change the service.

## Personal data

What is held about people, for how long, and where the law comes in is in [privacy.md](privacy.md). Two choices follow from it:

- **The log is kept apart.** It is the only place where Planier leaves a trace of people over time. The systemd unit gives it a [journal namespace](https://manpages.debian.org/trixie/systemd/systemd-journald.service.8.en.html), so that it has its own time limit without changing the log of the machine.
- **Nothing is guessed about the installation.** The page "Your data" states what the program does. Who is responsible comes from the configuration, and the page says so when it was not given.

## Reading Kea

Kea appends a line to its lease file at each change, and the last line about an address wins. A cleanup, hourly by default, spreads leases over several files for a moment. The module reads them in the order Kea itself uses when it starts, and starts again if a file moved in the meantime.

Files do not say whether Kea is running. A quiet network and a stopped server look the same until leases expire.

## Reading OpenVPN

OpenVPN rewrites its status file in place. The module reads it until two readings are identical, and checks that the end marker is there. When the file is no longer updated, the document says so.

## Reading Proxmox VE

Three requests give everything but the settings of the guests: `/version`, `/access/permissions` and `/cluster/resources`. One more per guest reads its settings, for its network cards and its start with the host.

- **Only reading.** The API can also change everything. The module sends `GET` requests only, and refuses a token that holds any right other than the `.Audit` ones, which is what the role `PVEAuditor` gives.
- **No silent gap.** Proxmox VE leaves out what a token may not see, without an error. The module compares the rights of the token with those it needs, and says what is missing.
- **No guest agent.** It would give the IP addresses, but its requests are run inside the guests. The MAC address links a guest to its DHCP lease instead.
- **Measures.** They come from `pvestatd`, about every 10 seconds. When it stops, Proxmox VE gives the state "unknown", and the document says so.

## Security

| Threat | Answer |
| --- | --- |
| Someone reads an agent | Mutual TLS 1.3. The agent requires a certificate from the private authority, valid for a client and named `planier-interface`. |
| An agent is compromised | Its certificate identifies a server only: it cannot read other agents. Its answers are checked and escaped. |
| The interface is compromised | The attacker sees what it shows and can read the agents. Agents accept one request without parameter, so services cannot be changed this way. It also gets the token of Proxmox VE, which only reads. |
| The token of Proxmox VE is stolen | It can read the settings of the guests and of the hosts, not change them. It is kept in a file of its own, sent only to a server whose certificate is trusted, and can be revoked in Proxmox VE. |
| A secret of the configuration leaks | The module decodes only the fields it shows, and error messages never quote the file. Values of DHCP options are shown: do not store a secret there. |
| A password is guessed | Argon2id, mandatory second factor, single-use codes, growing delays by address and by account. |
| A session is stolen | Cookie `__Host-`, `Secure`, `HttpOnly`, `SameSite=Strict`; end after 2 hours without activity, or 24 hours at most. |
| Another site acts for the reader | Requests from other origins are refused, and the content security policy allows no outside resource. |
| Someone takes data away as a file | Each table saved as CSV is written in the log, with the account and the IP address. |
| A device gives itself a hostile name | Names are escaped in pages. In CSV files, formulas are neutralised. |

Known limits:

- The second factor secret is stored in clear in `users.json`, because the server needs it to check codes. The file must be readable by the interface only.
- Someone who fails repeatedly with the name of an account delays its owner by 15 minutes at most each time.
- An expired certificate is reported only once it has expired.
