# The contract `faraman/1`

An agent answers with the documents of its modules. The reference is `internal/contract/contract.go`, which also checks them.

```json
{ "contract": "faraman/1", "agent": "vpn", "version": "0.4.0", "documents": [] }
```

**`version`** is that of the program of the agent. The interface compares it with its own and says when they differ. It changes nothing in the way the documents are read.

Each module returns one document:

```json
{
  "contract": "faraman/1",
  "id": "vpn",
  "module": "openvpn",
  "title": { "en": "VPN (OpenVPN)", "fr": "VPN (OpenVPN)" },
  "service": { "name": "OpenVPN", "version": "2.6.14", "format": "status 2" },
  "read_at": "2026-12-28T12:00:30Z",
  "data_at": "2026-12-28T12:00:05Z",
  "status": "ok",
  "messages": [],
  "views": [
    {
      "id": "sessions",
      "title": { "en": "Sessions", "fr": "Sessions" },
      "kind": "table",
      "columns": [
        { "id": "device", "title": { "en": "Device", "fr": "Appareil" }, "type": "text", "search": true }
      ],
      "rows": [ [ "laptop" ] ]
    }
  ]
}
```

- **`module`** is the type of the module. The interface uses it for one thing: the documents of `linux`, which describe the machine of the agent, are shown among the [machines](architecture.md#choices) and not among the services. In the first view of the kind `facts` of such a document, the columns of the types `state` and `percent` become those of the list of the machines.
- **Texts** hold one entry per language. English is mandatory and is used when a language is missing.
- **`status`** is `ok`, `partial` (something is missing, or may be out of date), `unavailable` (could not be read) or `unsupported` (unknown format). A module gives a message with any status but `ok`. The interface does not refuse a document that has none.
- **`data_at`** is when the service last wrote the data, or gave it when an agent keeps an answer for a few minutes. It is left out when unknown.
- **`kind`** is `table`, or `facts` for a single row shown as labels and values.
- **Rows** are lists of strings, in the order of the columns. An empty string means that there is no value: the thing does not exist, or is not known. When the difference matters, a module says it with a state or a message. The first column names the row.
- **`note`**, in a view, is a sentence shown above its table. It can be left out.
- **`search`** makes a column part of the global search.
- **`device`**, in a view, ties its rows to the devices of the network. It can be left out. See [Devices](#devices).

| Type | Cell |
| --- | --- |
| `text` | Any text, and numbers that only name something, such as a port: the interface would write `51,820` |
| `ip` | IPv4 or IPv6 address |
| `mac` | Lower case, with colons |
| `time` | RFC 3339 |
| `duration` | Whole seconds |
| `bytes`, `number` | Whole number that counts or measures something |
| `percent` | Whole number from 0 to 100 |
| `state` | Key of `states`, which gives its label and its tone (`good`, `warning`, `bad`, `neutral`) |

## Devices

The interface gathers on one page what several services know of the same device. Only the address of a network card, its MAC address, identifies a device. The first column of the type `mac` gives it, even in a view that says nothing more. A view can add:

```json
"device": {
  "name": "name",
  "holds": { "address": "ip", "state": "state", "while": ["active"], "since": "start" },
  "brief": ["state", "expires"]
}
```

| Field | Content |
| --- | --- |
| `macs` | For each row, the list of the MAC addresses of its device, when no column gives them: a virtual machine can have several cards. An empty list means that they are not known |
| `name` | The column of the name of the device, of the type `text`. Two devices can have the same name, so it never ties a row to a device for certain |
| `holds` | For a service that gives the IP addresses. A device has the one of the column `address` while its `state` is one of `while`. Before the time of the column `since`, another device may have had it |
| `uses` | For a service that only sees IP addresses: the column of the `address`, and that of the time at which it was seen for the `last` time |
| `brief` | The columns to show next to those of other services, in this order. All of them are shown without it |

What the interface makes of it is in [architecture.md](architecture.md#one-page-for-a-device). An interface of version 0.6.0 or earlier ignores this field. An agent of these versions does not send it: its rows are tied by their column of the type `mac` only.

## Limits

The interface refuses the whole answer of an agent that goes past one of them, and keeps the last data. They hold about 60,000 DHCP leases.

| What | At most |
| --- | --- |
| Size of an answer | 16 MiB |
| Objects in an answer, written between braces | 50,000 |
| Values in an answer: cells, rows, lists and fields | 1,000,000 |
| Documents in an answer, views in a document, columns in a view | 64, 32 and 32 |
| Rows in a view | 200,000 |
| Messages in a document, states in a column, network cards of a row | 256, 64 and 64 |
| A cell, a message or a note | 16 KiB |
| A title, a label, or the name and the version of a service | 512 bytes |

Texts are in UTF-8.

## Changing the contract

An addition that an older interface can ignore safely keeps the version. Anything else changes it, and the interface then shows the other version as not supported.
