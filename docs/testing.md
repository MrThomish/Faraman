# Tests

```sh
go vet ./...
go test -race ./...                              # modules, agents, accounts, pages
go build -o planier ./cmd/planier
sh scripts/deploy-test.sh ./planier 1000         # complete installation and measures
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

The [list of systems](../README.md#supported-systems) comes from a trial made by hand in December 2026, one container per system, started with systemd. Each one followed [install.md](install.md) with the packages of the system:

1. Start a real Kea and a real OpenVPN server, then `planier-agent` and `planier` with the files of `packaging/`.
2. Obtain a lease and open a VPN session from two other containers.
3. Check that the agent returns that lease and that session, and that the sign-in page answers.
4. Restart the container, and check the same again. The rule for OpenVPN in `/etc/tmpfiles.d` still applies.

This trial does not cover SELinux, a kernel other than that of the test machine, or a real machine that restarts. It is not repeated at each change. GitHub Actions runs `scripts/deploy-test.sh` on Ubuntu, which starts the program directly, without the service files.

## Targets

| Measure | Target | Prototype, 1,000 leases |
| --- | --- | --- |
| Memory of the interface | under 100 MiB | 25 MiB, peak 56 MiB |
| Memory of an agent | under 30 MiB | 18 MiB (DHCP), 13 MiB (VPN) |
| Table of 1,000 leases | under 1 s | 0.1 s |

Measured by `scripts/deploy-test.sh` on a 4-core cloud machine, everything on the same host. The time is that of the server, without display by the browser.
