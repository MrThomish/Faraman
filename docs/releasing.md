# Releasing a version

A version is a number, a program, its checksum and a list of changes. An installation can then say exactly what it runs.

## Choosing the number

Numbers follow [Semantic Versioning](https://semver.org/). They cover what an administrator relies on: the configuration files, the command line, and the [contract](contract.md) between agents and interface.

| Change | Example | What it means for an installation |
| --- | --- | --- |
| Fixes only | 0.2.0 → 0.2.1 | Replace the program |
| Something new, or something to adapt | 0.2.1 → 0.3.0 | Read the changelog first: it says what to do |
| Those three things are now promised to stay compatible | 1.0.0 | From then on, only a new first number can break an installation |

A published version never changes. A mistake is fixed in a new version.

## What a version contains

| File | Content |
| --- | --- |
| `planier-X.Y.Z-linux-amd64` | The program |
| `SHA256SUMS` | Its SHA-256 checksum |
| Notes of the release | The changes, copied from `CHANGELOG.md`, the checksum and the version of Go |

The checksum shows that a download is complete, and that an installed program is the published one. It is not a signature: someone able to replace the program on the release page could replace the checksum too. Two things limit that risk:

- **Anyone can build the same file again** from the source, with the same version of Go, and compare. See [install.md](install.md#or-build-it).
- **GitHub can lock published versions.** In the settings of the repository, section "Releases", "Enable release immutability" prevents any later change of the files and of the tag. It applies to versions published after it was enabled.

## Steps

1. **Prepare.** In a pull request, move the lines under `Unreleased` in `CHANGELOG.md` to a new section `## [X.Y.Z] - YYYY-MM-DD`, start it with what must be done when updating, and update the links at the end of the file. Merge it once the checks pass.
2. **Build.** On GitHub, open Actions, then Release, press "Run workflow" and keep the branch `main`. The workflow runs all the checks again, the virtual machines of Debian and AlmaLinux included, builds the program, tries a complete installation with that very file, and creates a draft. Only the people who can write to the repository see it.
3. **Read the draft** in the [releases](https://github.com/MrThomish/Planier/releases): number, notes, two files.
4. **Publish**, with the owner's agreement: edit the draft and press "Publish release". This also creates the tag `vX.Y.Z` on the commit that was built.

To give up before the last step, delete the draft: nothing else remains. If something was merged in the meantime, delete the draft and start again from step 1 or 2.

`sh scripts/build-release.sh` rehearses the build on any computer with Go. Its program calls itself `dev`, followed by its commit, and each pull request is tested with it.
