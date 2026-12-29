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
| `faraman_X.Y.Z_amd64.deb` | The package for Debian and Ubuntu |
| `faraman-X.Y.Z-1.x86_64.rpm` | The package for AlmaLinux and Fedora |
| `faraman-X.Y.Z-linux-amd64` | The program alone, for other systems. The packages hold this very file |
| `faraman-X.Y.Z-image-amd64.tar.gz` and `compose.yaml` | The interface alone in a container image, with the same program, and the file that starts it |
| `SHA256SUMS` | Their SHA-256 checksums |
| Notes of the release | The changes, copied from `CHANGELOG.md`, the checksum of the program and the version of Go |

A checksum shows that a download is complete, and that an installed program is the published one. It is not a signature: someone able to replace the program on the release page could replace the checksum too. Two things limit that risk:

- **Anyone can build the same file again** from the source, with the same version of Go, and compare. See [install.md](install.md#or-build-it).
- **GitHub can lock published versions.** In the settings of the repository, section "Releases", "Enable release immutability" prevents any later change of the files and of the tag. It applies to versions published after it was enabled.

## Steps

1. **Prepare.** In a pull request, move the lines under `Unreleased` in `CHANGELOG.md` to a new section `## [X.Y.Z] - YYYY-MM-DD`, start it with what must be done when updating, and update the links at the end of the file. Merge it once the checks pass.
2. **Build.** On GitHub, open Actions, then Release, press "Run workflow" and keep the branch `main`. The workflow runs all the checks again, the virtual machines of Debian and AlmaLinux included, builds the program, the packages and the image, tries a complete installation with that very program and with that image, and creates a draft. Only the people who can write to the repository see it.
3. **Read the draft** in the [releases](https://github.com/MrThomish/Faraman/releases): number, notes, six files.
4. **Publish**, with the owner's agreement: edit the draft and press "Publish release". This also creates the tag `vX.Y.Z` on the commit that was built.

To give up before the last step, delete the draft: nothing else remains. If something was merged in the meantime, delete the draft and start again from step 1 or 2.

`sh scripts/build-release.sh` rehearses the build on any Linux computer with Go, `dpkg-deb` and `rpmbuild`. Its program calls itself `dev`, followed by its commit, and its packages take the number of the last version, followed by `+dev` and the commit. Each pull request is tested with them, and they can be downloaded for 30 days from its checks, under the names `faraman-packages` and `faraman-image`.

## The packages

`scripts/build-packages.sh` makes them with `dpkg-deb` and `rpmbuild`, the tools of Debian and of Red Hat, from the files of `packaging/`. No other tool comes between the program and the machines that install it. Builds on Debian 12 and 13 gave the same `.deb`, byte for byte. The `.rpm` depends on the version of `rpmbuild`.

The packages are not signed, and no package repository exists: `apt upgrade` and `dnf upgrade` do not know Faraman, and each version is downloaded by hand.

## The image

`scripts/build-image.sh` makes it with `docker build`, from `packaging/container/`, and saves it in one file. Without Docker, `build-release.sh` leaves it out and says so. Two builds hold the same program, but the files differ, because the image also holds the date and the current list of public authorities, taken from the official image of Alpine Linux.

It is a file of the release and not an image in a registry. It stays as private as the repository, and nobody needs a token of GitHub on their server: the container registry of GitHub [asks for one](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility) as long as the image is private. A registry makes sense once the repository is public.
