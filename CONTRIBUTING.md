# Contributing

Issues and pull requests are welcome. Write an issue in English or in French. The code, its comments, the documentation, commits and pull requests are in English.

## Never paste real data

No name, address, domain, configuration, log or screenshot of a real installation, in an issue, a pull request, a commit or a branch name. Everything here is public and stays in the history. [modules.md](docs/modules.md#rules) lists the addresses made for examples. If you posted something by mistake, delete it and say so: it must also leave the history.

A flaw is not reported here either: see [SECURITY.md](SECURITY.md).

## Report a problem

First look at the [changelog](CHANGELOG.md), in case a later version corrects it. Then say what you did, what you expected and what you saw, with the version (`faraman version`), the system, and the version of the service that is read. A problem that also shows in `faraman demo` is the easiest to correct.

## Propose a change

Open an issue before a large change, to agree on it first. Some things will be refused, however well they are made:

- changing a service or sending alerts: other tools do it, see [the roadmap](docs/roadmap.md#left-out);
- keeping a history of the data, as long as [its own study](docs/roadmap.md#after-version-1) is not done: it reveals the habits of people;
- a module for a service that few people use, that cannot be read without being able to change it, or that cannot be tried on the real program: see [the three conditions](docs/roadmap.md#then-more-services);
- a dependency outside the standard library of Go and `golang.org/x`, unless it was agreed on first;
- anything that contacts another site.

[CLAUDE.md](CLAUDE.md) holds the rules of the project and the checks to run before a pull request. They hold for everyone, even though the file is named after [the AI that writes the code](README.md#who-writes-it). To read another service, follow [modules.md](docs/modules.md).

A pull request says what was tried, and on what. "Not tried on a real server" is a good answer; silence is not.

## Licence of what you send

Faraman is under the [GNU Affero General Public License, version 3 only](LICENSE). What you send is published under the same licence, as the [terms of GitHub](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service#6-contributions-under-repository-license) already say. You keep your rights on it. Only send what you have the right to give: your own work, or work whose licence allows it, with its origin.

## Behaviour

The [code of conduct](CODE_OF_CONDUCT.md) holds everywhere in this repository.
