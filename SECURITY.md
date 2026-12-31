# Security

Faraman reads the data of a whole infrastructure, so a flaw in it matters. Thank you for reporting one.

## Report a flaw

**Not in a public issue.** Use the private form of GitHub: [Report a vulnerability](https://github.com/MrThomish/Faraman/security/advisories/new). Only the maintainer and you can read it. If the form does not open, create an issue that only says that you want to report a flaw, without any detail, and you will be told where to write.

Say which version you use (`faraman version`), what someone could do with the flaw, and how to see it. The demonstration, `faraman demo`, is often enough to show it.

**Never send real data:** no name, address, domain, configuration, log or screenshot of a real installation, even in the private form. Replace them with made-up ones.

## What to expect

One person maintains Faraman, in their spare time. An AI writes the code, and no person has reviewed it: see [Who writes it](README.md#who-writes-it).

- An answer within 7 days, to say if the flaw is confirmed.
- A new version as soon as it is corrected. The [changelog](CHANGELOG.md) says what the flaw allowed and who must update.
- Your name in the notes of this version, if you want it.

Please give 90 days before you publish the details, or until the corrected version if it comes first. There is no reward in money.

## Versions that are corrected

The last published one only. A published version never changes: a correction always comes in a new one.

## What counts

What [architecture.md](docs/architecture.md) says that Faraman prevents, and that you can do anyway. For example: reading a source without the right to, signing in without the second factor, changing a service through Faraman, or stopping the interface without an account.

What a person who already is `root` on the machine can do does not count, nor does a flaw of Kea, OpenVPN or Proxmox VE themselves: report it to them.
