# Tests

```sh
go vet ./...
go test -race ./...                              # modules, agents, accounts, pages
go build -o planier ./cmd/planier
sh scripts/deploy-test.sh ./planier 1000         # complete installation, accounts and measures
cd e2e && npm ci && npx playwright test          # browser and accessibility
```

The checks of GitHub Actions run all of them, plus `staticcheck`, `gosec`, `govulncheck` and random inputs. `govulncheck` also runs once a month without any change.

## Fixtures

`internal/module/*/testdata` holds files written by real servers, installed from the Debian archive in an isolated network with fictional clients:

- `leases-2.6.3.csv`, `leases-3.0.3.csv`: five new leases, a reservation, a renewal, a release and an address conflict.
- `status-2.6.14-*.log`, `status-2.7.10-*.log`: one client, in each status format. OpenVPN 2.7 writes the protocol before the address, which 2.6 does not.

`proxmox/testdata/resources-9.json` was **not** recorded on a real server: it was written from the [source code](https://github.com/proxmox/pve-manager) of the API, versions 9.0.3 to 9.3.1. Replace it with a recorded answer, without real names, once one is available.

To support a new version, produce the same files with it and add its number to the tests.

## Systems

The [list of systems](../README.md#supported-systems) comes from two kinds of tests. Both follow [install.md](install.md) with the service files of `packaging/`, a real Kea and a real OpenVPN server from the packages of the system, and made-up clients. The agent must then return the lease and the VPN session. At each change, an administrator also signs in and creates an account in the interface, to check that the service can write this file and nothing else, and that its log is kept apart.

| | At each change | By hand, in December 2026 |
| --- | --- | --- |
| Systems | Ubuntu 24.04 and 26.04 | Debian 12 and 13, AlmaLinux 9 and 10, Fedora 45 |
| Where | A new virtual machine of GitHub Actions | One container per system, started with systemd |
| Restart | Only the folder of OpenVPN is created again, as when the machine starts | The whole container, then the same checks |
| Update of the accounts from 0.2.0, and return | No | Same systems and Ubuntu 24.04, interface only |

Neither covers SELinux or the restart of a real machine.

`scripts/systemd-test.sh` is the first one. It installs services and replaces the configuration of Kea, so run it only on a Debian or Ubuntu machine made for tests:

```sh
sudo TEST_MACHINE=yes sh scripts/systemd-test.sh ./planier
```

## Targets

| Measure | Target | Prototype, 1,000 leases |
| --- | --- | --- |
| Memory of the interface | under 100 MiB | 26 MiB, peak 76 MiB |
| Memory of an agent | under 30 MiB | 18 MiB (DHCP), 13 MiB (VPN) |
| Table of 1,000 leases | under 1 s | 0.1 s |

Measured by `scripts/deploy-test.sh` on a 4-core cloud machine, everything on the same host. The time is that of the server, without display by the browser.
