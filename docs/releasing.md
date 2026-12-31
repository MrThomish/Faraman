# Releasing a version

A version is a number, a program for each kind of processor, their checksums and a list of changes. An installation can then say exactly what it runs.

## Choosing the number

Numbers follow [Semantic Versioning](https://semver.org/). They cover what an administrator relies on: the configuration files, the command line, and the [contract](contract.md) between agents and interface.

| Change | Example | What it means for an installation |
| --- | --- | --- |
| Fixes only | 0.2.0 → 0.2.1 | Replace the program |
| Something new, or something to adapt | 0.2.1 → 0.3.0 | Read the changelog first: it says what to do |
| Those three things are now promised to stay compatible | 1.0.0 | From then on, only a new first number can break an installation |

A published version never changes. A mistake is fixed in a new version.

**A number serves once.** Once a draft was signed, its number is taken, even if this draft is never published: what comes after it takes the next one. Otherwise two different programs have the same name, and the pages, `faraman version` and `apt` cannot tell them apart. This happened with 0.5.0, whose first draft was tried on a real installation. [Debian](https://www.debian.org/doc/debian-policy/ch-binary.html#uniqueness-of-version-numbers) has the same rule for the packages it accepts. A number that is missing from the releases does no harm.

A draft has no number of its own, such as `0.6.0~rc1`: the number is inside the program, so the files that are published would not be those that were tried.

`apt upgrade` installs a version together with everything else, and nobody reads the changelog at that moment. So a version must keep an installation working **before** its administrator does what the changelog asks. If this is impossible, wait for a version that can.

## What a version contains

| File | Content |
| --- | --- |
| `faraman_X.Y.Z_amd64.deb`, `faraman_X.Y.Z_arm64.deb` | The package for Debian and Ubuntu |
| `faraman-X.Y.Z-1.x86_64.rpm`, `faraman-X.Y.Z-1.aarch64.rpm` | The package for AlmaLinux and Fedora |
| `faraman-X.Y.Z-linux-amd64`, `faraman-X.Y.Z-linux-arm64` | The program alone, for other systems. The packages hold these very files |
| `faraman-X.Y.Z-image-amd64.tar.gz`, `faraman-X.Y.Z-image-arm64.tar.gz` and `compose.yaml` | The interface alone in a container image, with the same program, and the file that starts it |
| `faraman.sources` | What a user downloads once: the address of the versions for `apt`, and the public key |
| `Packages`, `Release`, `InRelease` | What `apt` reads then: the description of both packages, their checksums, and this checksum with its signature |
| `SHA256SUMS`, `SHA256SUMS.asc` | The SHA-256 checksums of the files above, except `InRelease`, and their signature |
| `faraman.asc` | The public key that checks both signatures |
| `faraman-X.Y.Z.sigstore.json` | The [attestation](#the-attestation) of all the files above: which workflow made them, and from which commit |
| Notes of the release | The changes, copied from `CHANGELOG.md`, the checksums of the programs and the version of Go |

Every file comes for two kinds of processors: `amd64`, which Red Hat calls `x86_64`, for the 64-bit ones of Intel and AMD, and `arm64`, or `aarch64`, for the 64-bit ones of ARM. Version 0.5.0 and the ones before it only had the first.

A checksum shows that a download is complete, and that an installed program is the published one. The signature shows that this checksum comes from the owner of the key, and `apt` installs nothing without it. Three other things limit the harm that a stolen key or a stolen account could do:

- **GitHub attests where the files come from.** A file made elsewhere has no attestation, even if it is signed with the right key. See [below](#the-attestation).
- **Anyone can build the same file again** from the source, with the same version of Go, and compare. See [install.md](install.md#or-build-it).
- **GitHub can lock published versions.** In the settings of the repository, section "Releases", "Enable release immutability" prevents any later change of the files and of the tag. It applies to versions published after it was enabled.

## Steps

1. **Prepare.** In a pull request, move the lines under `Unreleased` in `CHANGELOG.md` to a new section `## [X.Y.Z] - YYYY-MM-DD`, with the date of the day, start it with what must be done when updating, and update the links at the end of the file. Merge it once the checks pass.
2. **Build.** On GitHub, open Actions, then Release, press "Run workflow" and keep the branch `main`. The workflow runs all the checks again, the virtual machines and the containers of the systems included, and builds the programs, the packages and the images. It then tries a complete installation with these very programs and images, on a machine of each kind of processor.
3. **Sign.** The workflow then waits for the owner of the key, within 7 days: on its page, check that you started this run and that its commit is the last one of `main` that you know, then press "Review deployments", select `signing`, then "Approve and deploy". It signs, checks the signatures with the public key, has GitHub attest the files, checks this too, and creates a draft. Only the people who can write to the repository see it.
4. **Read the draft** in the [releases](https://github.com/MrThomish/Faraman/releases): number, notes, seventeen files, among them `InRelease`, `SHA256SUMS.asc` and `faraman-X.Y.Z.sigstore.json`.
5. **Publish**, with the owner's agreement: edit the draft and press "Publish release". This also creates the tag `vX.Y.Z` on the commit that was built. `apt` proposes the version at once. The workflow "Published version" then installs it from GitHub on Debian and Ubuntu, on both kinds of processors, as the guide says.
6. **Look at the pages.** What GitHub shows must match what was published: description and topics of the repository, `README.md`, guides, [roadmap](roadmap.md), changelog, releases, tab Security, forms, and open pull requests. Correct what no longer does. In `README.md`, give the new number to the commands of "Try it", and take the pictures again if the pages changed.

To give up before the last step, delete the draft, then the run in the tab Actions: it keeps the signed files for 7 days, for anyone who has an account on GitHub. If something was merged in the meantime, delete the draft and start again from step 1: give its section of `CHANGELOG.md` the next number and the date of the day, because [a number serves once](#choosing-the-number). When nothing was signed yet, keep the number and start again from step 2. The workflow refuses to make a second draft of the same number, but only sees it after the signature.

`sh scripts/build-release.sh` rehearses the build on any Linux computer with Go, `dpkg-deb` and `rpmbuild`. Its program calls itself `dev`, followed by its commit, and its packages take the number of the last version, followed by `+dev` and the commit. Each pull request is tested with them, and they can be downloaded for 7 days from its checks, under the names `faraman-packages` and `faraman-image`.

### The pictures of the README

They come from the demonstration, never from a real installation, and from the published program, so that they show what people download. With Node.js, in the folder of the repository, the program being in `/tmp`:

```sh
cd e2e && npm ci && npx playwright install chromium        # once: the browser that takes them
FARAMAN=/tmp/faraman-X.Y.Z-linux-amd64 node screenshots.js # writes docs/images/*.png
```

Look at each of them before you commit it. If one no longer shows the same thing, change the text that replaces it in `README.md` for those who do not see it.

## The packages

`scripts/build-packages.sh` makes them with `dpkg-deb` and `rpmbuild`, the tools of Debian and of Red Hat, from the files of `packaging/`. No other tool comes between the program and the machines that install it. They are made for the processor of the program, whatever that of the machine that makes them. Builds on Debian 12 and 13 gave the same `.deb`, byte for byte. The `.rpm` depends on the version of `rpmbuild`.

## The repository for apt

There is no server: each version is a small [repository for apt](https://manpages.debian.org/trixie/apt/sources.list.5.en.html) by itself. `scripts/build-index.sh` writes `Packages`, `Release` and `faraman.sources` next to the packages. `Packages` describes those of both kinds of processors, and `apt` takes the one of its machine. The address in `faraman.sources`, `/releases/latest/download`, is the one that GitHub [keeps for the files of the latest version](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases). So the version that GitHub shows as "Latest" is the one that everybody receives.

- **Never change** `Origin`, `Label`, `Suite` or `Codename` in `Release`: `apt` would stop and ask every user for a confirmation.
- **Never publish a version without** `InRelease`: `apt update` would report an error on every machine, until the next version.
- `scripts/systemd-test.sh` installs and updates the package with a real `apt`, from an imitation of these addresses. It also checks that `apt` refuses a version without a signature, one signed with another key, and an index or a package changed afterwards.

`dnf` has nothing similar: it needs a folder, which a release cannot hold. The `.rpm` is downloaded by hand.

## The attestation

The job `attest` of the workflow asks GitHub for an [artifact attestation](https://docs.github.com/en/actions/concepts/security/artifact-attestations): a signed statement that gives the checksum of each file, the workflow that made it, its branch and its commit. The key of the owner has no part in it, and there is no secret to keep: GitHub vouches for the workflow, and [Sigstore](https://docs.sigstore.dev/about/overview/) certifies a key that serves once.

- It covers every file of the draft, those of the job `sign` included. The program is attested alone and inside its packages, so the one that is installed can be checked too.
- It is in three places: with the version, in the tab Actions of the repository under [Attestations](https://github.com/MrThomish/Faraman/attestations), and in the public log of Sigstore. **Nobody can take it out of this log**, so it is only made after the owner has approved the version. It holds the name of the repository, the commit, the run, and the names and checksums of the files.
- It says where a file comes from. Someone who takes over the account on GitHub can still have a bad version built and attested, but the attestation then names the commit that it was built from. It says neither that the code is safe, nor that the version was published: the files of a draft that was given up keep theirs. For a published version, GitHub makes [another attestation](https://docs.github.com/en/code-security/concepts/supply-chain-security/immutable-releases) by itself, that `gh release verify-asset` reads.
- The workflow checks each file with the command that the [guide](install.md#where-a-file-comes-from) gives, which requires `release.yml` and the branch `main`. **Do not rename this file or this branch** without changing the guide: the command would refuse the next versions.

## The key

One key signs the versions. Its secret part exists in two places only: a secret of GitHub, which nothing can read before the owner approves a version, and a copy that the owner keeps elsewhere. Its public part is `packaging/faraman.asc`.

This was chosen to stay simple: nothing to install or to type for a version. Its limit is that whoever takes over the account of the owner on GitHub can also sign a version. Protect this account with a [passkey](https://docs.github.com/en/authentication/authenticating-with-a-passkey/about-passkeys): unlike a code, it cannot be given to a false site by mistake.

### Create it, once

Done on 29 December 2026: `packaging/faraman.asc` is in the repository, and its fingerprint in [install.md](install.md#with-apt). What follows is for a key that would replace it.

On a Linux machine of the owner, with the package `gnupg`, in one terminal:

```sh
export GNUPGHOME=$(mktemp -d -p /dev/shm)                 # a folder for this key alone, in memory
gpg --batch --passphrase "" --quick-generate-key "Faraman packages" ed25519 sign never
gpg --armor --export "Faraman packages" > faraman.asc     # writes the public key in this folder
gpg --fingerprint "Faraman packages"                      # shows its fingerprint
gpg --armor --export-secret-keys "Faraman packages"       # shows the secret key
```

The key has no password and no end date, so keep the text shown by the last command, from `-----BEGIN` to the end of the line `-----END`, in a password manager. Never send it to anybody, nor paste it in a conversation. Then delete it from this machine:

```sh
gpgconf --kill all
rm -r "$GNUPGHOME"
clear
```

Read the copy back before you rely on it. After the second command, paste it, then press Enter and Ctrl+D. The fingerprint must be the same. Delete it again afterwards, with the three commands above:

```sh
export GNUPGHOME=$(mktemp -d -p /dev/shm)
gpg --batch --import
gpg --fingerprint "Faraman packages"
```

In a pull request, put `faraman.asc` in `packaging/`, and its fingerprint in [install.md](install.md).

### Give it to GitHub

Done on 30 December 2026. GitHub protects such a key in public repositories only. To do it again, create the rules first, the secret last. In the settings of the repository, open **Environments**, press **New environment**, and name it `signing`:

1. **Required reviewers**: select it and add the owner. Leave "Prevent self-review" off, or the owner could not approve a version that they started.
2. Clear **Allow administrators to bypass configured protection rules**, then press **Save protection rules**.
3. **Deployment branches and tags**: choose the selected ones, and add a rule for the branch `main` only.
4. **Environment secrets**: press **Add environment secret**, name it `SIGNING_KEY`, and paste the secret key.

A workflow changed in another branch or in a pull request cannot read it.

### Change it

`apt` only accepts the key that each machine has received in `faraman.sources`. After another key, `apt update` fails everywhere until the administrator downloads this file again. So keep the key as long as it is neither lost nor stolen. If it was stolen, create another one, replace the secret, `packaging/faraman.asc` and the fingerprint, publish a version, and write in the changelog that `faraman.sources` must be downloaded again.

### Sign on another machine

The owner can take the signature back at any time, without any change for the users: in `.github/workflows/release.yml`, write `if: false` in the job `sign`, which the next jobs then do without, and delete the secret. Then, before publishing, download `Release` and `SHA256SUMS` from the draft, run these commands where the key is, and add the two files that they create to the draft. The attestation does not cover these two, which were not made on GitHub:

```sh
gpg --local-user "Faraman packages" --clearsign --output InRelease Release     # creates InRelease
gpg --local-user "Faraman packages" --armor --detach-sign SHA256SUMS           # creates SHA256SUMS.asc
```

## The image

`scripts/build-image.sh` makes it with `docker build`, from `packaging/container/`, and saves it in one file for each kind of processor. Nothing runs in the image while it is made, so one machine makes both. Without Docker, `build-release.sh` leaves it out and says so. Two builds hold the same program, but the files differ, because the image also holds the date and the current list of public authorities, taken from the official image of Alpine Linux.

It is a file of the release and not an image in a registry, so its checksum is signed with the others. A registry would let Docker download it by itself, but needs its own signature: it can come if people use the image.
