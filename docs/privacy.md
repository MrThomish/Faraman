# Personal data

Faraman shows data about people: who has an account, and whose device or VPN session appears in a service. A name, a user name, an IP address or a MAC address is personal data as soon as it can be linked to a person ([GDPR](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng), article 4 and recital 30).

This page is for the person who installs Faraman. It says what the program holds, what it does by itself, and what remains to be done. It was written from official texts, read between 28 and 31 December 2026. **No lawyer has reviewed it, and it is not a promise of compliance**: a program cannot be compliant alone, only the way it is used can.

## Who is responsible

- **You are**, if you install Faraman and decide who uses it. The law calls you the controller (GDPR, article 4). This also holds for the use of the data: having the right to see a network does not give the right to use what it shows for another purpose (article 5).
- **The authors of Faraman are not.** The program sends them nothing, so they never hold your data. Article 25 speaks to controllers, but recital 78 encourages authors to build programs that make compliance possible. That is the aim of what follows.
- **If you run Faraman for someone else**, for example a customer, you are most likely their processor. A written contract is needed (article 28).

## Is there something to do?

| Use | What to do |
| --- | --- |
| At home, for yourself and your household | Usually nothing: the GDPR leaves out purely personal or household activities (article 2 and recital 18). |
| At home, but for people outside the household, a paid activity or an association | The steps below. |
| A company, an association, a school, a public body | The steps below. |

## What Faraman holds

| Data | Where | How long | To erase it |
| --- | --- | --- | --- |
| Name of the account, role, groups, e-mail address if one is given, password hashed with Argon2id, key of the second factor. The address and the key are encrypted | `/var/lib/faraman/users.json`, readable by the interface only | Until the account is deleted | **Administration**, or `faraman user remove` |
| Date, name of the account and IP address of each sign-in, each table saved as CSV, each change of an account and of the certificate of the pages, and each wrong password or code given to confirm a change or to use an access link | Log of the interface | 180 days with the package or the files of `packaging/`; [in a container](container.md#three-things-that-docker-changes), limited by size only; otherwise as set for the machine, often without a time limit | By itself, at the end of this time |
| IP address of a refused sign-in or of a connection that fails | Log of the interface | The same | The same |
| Date and name of the account of each message sent, IP address of each request for a link. Never the e-mail address nor the link | Log of the interface, if a mail server is configured | The same | The same |
| Open sessions: name of the account, IP address, times | Memory of the interface | Until they end, 24 hours at most | **Administration**, or a restart |
| Failed sign-ins and requests for a link: IP address and the name that was typed | Memory of the interface | One hour | By itself |
| Names, IP and MAC addresses of devices, VPN accounts, public keys of WireGuard and the names you give them, times and volumes of connections, names of virtual machines. On a Linux machine, names of folders, services and certificates, which can hold that of a person. On a time server, if you asked for it, IP address of each device that takes its time from it, and when it last did. The page of a device gathers what several services say of it, and adds nothing | Memory of the interface, last reading only, and of the agents of WireGuard and chrony | Until the next reading that succeeds, usually within 5 minutes, or a restart. If a service can no longer be read, its last data stays until then | In the service itself: Faraman only reads. Then restart Faraman and the agent if this service is no longer read |
| Choices of display | Cookies in the browser of the reader | One year | In the browser |

Faraman contacts no third party but the mail server, if you configure one. This server sees the address of the person, their account name and the IP address from which they, or someone else in their name, asked for a link or changed their access. It keeps no history of the services, measures no audience and decides nothing about people. Its cookies only keep a session or a choice made by the reader. In France, [CNIL](https://www.cnil.fr/sites/cnil/files/atoms/files/lignes_directrices_de_la_cnil_sur_les_cookies_et_autres_traceurs.pdf) counts such cookies among those that need no consent (article 5), so there is no banner. The page "Your data" lists them.

## Before opening Faraman to others

1. **Say who is responsible.** Fill in the section `privacy` of `/etc/faraman/faraman.json`, commented out in the example file. It completes the page "Your data", which people can read without an account (GDPR, articles 12 to 14).

   | Setting | Content |
   | --- | --- |
   | `controller` | Name and address of the person or organisation responsible. Required in this section. |
   | `contact` | Where people write to use their rights: an e-mail address, a page or a postal address. Required in this section. |
   | `dpo` | Contact of the data protection officer, if you have one. |
   | `legal_basis` | `consent`, `contract`, `legal-obligation`, `public-task` or `legitimate-interests`. For the last one, the page names these interests: running the network and keeping it secure. Recital 49 accepts them, but a public authority cannot use this basis for its tasks (article 6). |
   | `log_days` | How many days the log is kept. This is only shown: the next step sets it. |
   | `authority` | The authority that receives complaints, for example `CNIL, www.cnil.fr`. |
   | `notice_url` | Address of your own privacy notice, for what this page cannot know: for example hosting by a provider, or access from another country. |

   Everyone who can open the sign-in page can read this: prefer a shared address to a personal one.

2. **Limit how long the log is kept.** The package does it, with `/etc/systemd/journald@faraman.conf`. Without the package, copy this file and the unit `faraman.service` from the folder `packaging/`. In a container, [choose how to do it](container.md#three-things-that-docker-changes). CNIL recommends [six months to one year](https://cnil.fr/fr/securite-tracer-les-operations) for such logs, and says [six months at most](https://www.cnil.fr/fr/les-outils-informatiques-au-travail) for the sign-ins of staff. Hence 180 days. systemd deletes when it writes, so if nobody uses Faraman, the last lines can stay longer.

3. **Give few accounts, one for each person, and only the rights they need.** The groups say which services an account sees. The e-mail address is optional, and only serves people who lost their password or their second factor: leave it out without a mail server. Delete the account when the person leaves.

4. **Tell the people whose devices appear**, who may not know Faraman: a line in the rules of the network, the welcome pack or the notice of the VPN, with a link to the page "Your data" (article 14).

5. **If you configure a mail server, choose one that you may use for this.** When it belongs to a provider, this provider handles data for you (article 28), possibly outside the European Union: name it in your record and in your own notice. The page "Your data" says by itself that a mail server is used, not which one.

6. **With staff, inform them first.** In France, no information about an employee may be collected by means that were not made known beforehand ([Labour Code, L1222-4](https://code.travail.gouv.fr/code-du-travail/l1222-4)), and the works council is consulted before means that allow the control of staff activity ([L2312-38](https://code.travail.gouv.fr/code-du-travail/l2312-38)). VPN sessions show when someone was connected: do not use them to count working hours. CNIL names this use of logs as a [misuse punished by law](https://cnil.fr/fr/securite-tracer-les-operations).

7. **Write it in your record of processing activities** (article 30), with the entry below.

8. **Treat CSV files and backups as the data itself.** Delete a file once it has served. Backups of `/var/lib/faraman` and `/etc/faraman` hold the accounts and their key, and the private key of the pages: keep them apart, encrypt them, and delete old ones.

If you want to use Faraman to watch people rather than services, stop here: this needs its own legal study, probably an impact assessment (article 35), and Faraman is not made for it.

## When someone uses their rights

You have one month to answer (GDPR, article 12). People who have an account can do most of it alone: the page "Account" shows what Faraman holds about them, gives it as a file, and lets them correct their e-mail address. An administrator deletes an account in **Administration**, which ends its sessions at once.

For the log, or without the interface, on the machine of the interface, as root, for the account `alice`:

```sh
faraman user list -config /etc/faraman/faraman.json                              # does the account exist?
journalctl --namespace=faraman --no-pager | grep -E '(^| )(user|on|by)=alice( |$)'    # its sign-ins, saved tables and changes
faraman user remove -config /etc/faraman/faraman.json -name alice                # deletes the account and ends its sessions
```

- **To see the data:** give the file of the page "Account" and the lines of the log. The file says that a hashed password and the key of a second factor exist, without giving them. For a device, search its name or address in Faraman, then open its page, which gathers what is tied to its MAC address. Look at the other results of the search too. To give the data as a file, save each table filtered on the device. The services themselves may hold more, such as their own logs.
- **To correct or erase the data of a device:** do it in the service.
- **To erase lines of the log:** a single line cannot be taken out. They disappear at the end of their time. Article 17 has exceptions, but whether one applies is for you to judge.

## If data leaks

A stolen password, a lost backup or an open agent can be a personal data breach. In the European Union, you have 72 hours after becoming aware of it to notify the authority, unless it is unlikely to put people at risk, and people must be told if the risk is high (articles 33 and 34).

```sh
journalctl --namespace=faraman --no-pager --since "7 days ago"        # who signed in, from where, who saved a table
faraman user remove -config /etc/faraman/faraman.json -name alice     # closes an account; blocking it in the interface keeps it
systemctl restart faraman                                             # ends every session
```

Copy the log elsewhere before anything else: it is your evidence. Faraman does not write which pages were read, so it cannot say what an intruder saw. Assume that it was everything that the account could see.

## Entry for the record of processing activities

To copy and complete. It follows article 30 of the GDPR.

| Item | Content |
| --- | --- |
| Name | Consultation of the state of network services (Faraman) |
| Controller, contact, data protection officer | *to complete* |
| Purposes | See the state of services in order to run and secure the network; protect this access |
| Legal basis | *to complete*, for example legitimate interests |
| People | Holders of an account; users of the network and of the VPN |
| Data | Account name, role, groups, e-mail address if given, hashed password, second factor key, sign-in dates, changes of accounts, IP addresses; names of devices, IP and MAC addresses, VPN accounts, times and volumes of connections; *for a time server, if you show its clients:* time of the last request of each device |
| Recipients | Holders of an account, each for the services of their groups; administrators of the machines; *hosting provider and mail provider, if any* |
| Transfers outside the European Union | None by Faraman; *to complete if a machine or a reader is outside* |
| Time limits | Account: until it is deleted. Log: 180 days. Data of the services: last reading only |
| Security | HTTPS, mutual TLS between machines, second factor, Argon2id, encrypted addresses and second factor keys, rights by group, growing delays, read-only access, log of sign-ins, saved tables and changes of accounts |

Until 17 January 2027, an organisation under 250 people is exempt only for occasional processing without risk, which running a network is not. From 18 January 2027, [Regulation (EU) 2026/2835](https://eur-lex.europa.eu/eli/reg/2026/2835/oj) widens this exemption to organisations under 1,000 people. It leaves out high-risk processing, those that must have a data protection officer because of what they do, and public bodies: read the new article 30(5) before you do without a record.

## In other countries

Most data protection laws share the same core: a stated purpose, no more data than needed, information, access, correction, deletion, a time limit and security. The page, the time limit and the commands above serve all of them. Who must comply, the time to answer and the notification of a leak differ. Check them where you are.

| Law | Private use at home | To know |
| --- | --- | --- |
| European Union, and Norway, Iceland and Liechtenstein: [GDPR](https://eur-lex.europa.eu/eli/reg/2016/679/oj/eng) | Left out, article 2 | Can also apply to an organisation elsewhere that serves or follows people in the Union, article 3 |
| United Kingdom: [UK GDPR](https://www.legislation.gov.uk/eur/2016/679/article/2) | Left out, article 2 | Cookies that adapt the display are exempt from consent [since February 2026](https://www.legislation.gov.uk/ukpga/2025/18/schedule/12), if people are informed and can refuse them |
| Switzerland: [Data Protection Act](https://www.fedlex.admin.ch/eli/cc/2022/491/en) | Left out, article 2 | |
| Brazil: [LGPD](https://planalto.gov.br/ccivil_03/_ato2015-2018/2018/lei/l13709compilado.htm) | Left out if not economic, article 4 | A record is required, article 37 |
| Canada: [PIPEDA](https://www.priv.gc.ca/en/privacy-topics/privacy-laws-in-canada/the-personal-information-protection-and-electronic-documents-act-pipeda/pipeda_brief/) | Left out | Covers commercial activities. Some provinces, such as Quebec, have their own law |
| California: [CCPA](https://oag.ca.gov/privacy/ccpa) | Not covered: it applies to businesses above [certain sizes](https://www.cppa.ca.gov/regulations/cpi_adjustment.html) | Covers the data of staff as well |
| China: [PIPL](https://digichina.stanford.edu/work/translation-personal-information-protection-law-of-the-peoples-republic-of-china-effective-nov-1-2021/), unofficial translation | Left out, article 72 | Data may have to stay in China, article 40 |

## For the authors of Faraman

- **GDPR.** No data reaches the project. This changes if someone sends real data in an issue, or if the project one day hosts Faraman for others.
- **Cyber Resilience Act.** Free software that is published without being sold is outside its scope. The [guidance of the European Commission](https://eur-lex.europa.eu/eli/C/2026/6013/oj) gives this very case, with or without voluntary donations (section 3.2, example 20). A paid version, or updates reserved to those who pay, would change this.
- **Product liability.** [Directive 2024/2853](https://eur-lex.europa.eu/eli/dir/2024/2853/oj) leaves out free software supplied outside a commercial activity (article 2).
- **Cryptology.** Faraman encrypts its connections and part of its accounts. French law asks for a [declaration](https://cyber.gouv.fr/controle-relatif-un-moyen-de-cryptologie) before such a program is supplied: ANSSI, the French cybersecurity agency, accepted that of Faraman on 30 December 2026. Someone who supplies a changed version, or supplies it in another country, checks what they have to do.

## Not checked

- Laws of countries that are not in the table, and special rules for schools, health, telecom operators or public security.
- The Swiss text was read in a copy, the Brazilian and Chinese ones in extracts.
- The time limit of the log was tried on Debian 13 with systemd 257 in a container, not yet on a real installation.
