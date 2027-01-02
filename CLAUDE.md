# Faraman

A read-only web view of self-hosted services, in one Go program that is both the interface and the agents. Start with `README.md` and `docs/architecture.md`. What comes next is in `docs/roadmap.md`.

## Rules that never bend

- **Read only.** No feature may change a service, even indirectly. No alerts and no management. Faraman may write its own files only, today the accounts and the certificate of its pages.
- **No real data.** Nothing from a real installation enters the repository: no name, address, domain, export, screenshot or log. This also covers commits, branches, issues and pull requests: the repository is public. Use the documentation ranges listed in `docs/modules.md`.
- **Rights on every page.** A page reads the sources through `s.states(r)`, never through the collector, so that people see those of their groups only.
- **Never guess.** An unknown format is `unsupported`, incomplete data is `partial`, an unknown value is an empty cell.
- **Few dependencies.** Go standard library and `golang.org/x` only. Anything else needs the owner's agreement first.
- **No flaw in public before its correction.** One that can still be used is told to the owner, and is not described in a commit, an issue or a pull request.
- **No outside contact.** No telemetry and no resource loaded from another site.

## Working here

- Write code, comments, documentation, commits and pull requests in English. Interface texts exist in English and French, in `internal/web/i18n`; keep both complete.
- Add a module only if it meets the three conditions of `docs/roadmap.md`: a service that many people use, read without being able to change it, and tried on the real program. Follow `docs/modules.md`.
- An interface change must keep WCAG 2.2 AA: keyboard, screen reader, 320 px, both themes and every set of colours, no meaning carried by colour alone, and pages that work without JavaScript.
- A change of the exchanged document follows the last section of `docs/contract.md`.
- Data about people follows the rules of `docs/modules.md` and `docs/privacy.md`. A new field, cookie or log line about a person is described there and on the page "Your data" in the same pull request.
- Add a line under `Unreleased` in `CHANGELOG.md` for each change that a user or an administrator notices, and say what they must do when they update.
- **Keep every page true.** Update the documentation in the same pull request as the code, and read again what else says the same thing: `README.md`, the guides, the roadmap, the changelog, the forms of issues. After a version, check what GitHub shows, as [releasing.md](docs/releasing.md#steps) says. Do not claim more than was tested: say what was tried on a real server and what was not.

## Checks before a pull request

```sh
test -z "$(gofmt -l .)" && go vet ./... && go test ./...
CGO_ENABLED=0 go build -trimpath -o faraman ./cmd/faraman
sh scripts/deploy-test.sh ./faraman 1000
cd e2e && npm ci && npx playwright test
```

The browser tests start the program built just before, so build again after each change. `.github/workflows/ci.yml` also runs the race detector, static and security analysis, random inputs, the installation guide on Ubuntu, and the demonstration on Windows. `.github/workflows/systems.yml` follows the guide on Debian and AlmaLinux when it or the service files change. All of them must pass before a merge. `.github/workflows/proxmox.yml` reads a real Proxmox VE when its module changes: explain a failure before a merge, because it can come from GitHub.

Open a pull request as a draft, on which nothing runs, and press "Ready for review" once the checks above pass on your computer. Then group the corrections in one push. [Tests](docs/testing.md#on-github) says what runs, and when.

Versions are made as described in `docs/releasing.md`. Publishing one needs the owner's agreement.
