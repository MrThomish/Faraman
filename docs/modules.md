# Adding a module

A module reads one type of service. The interface does not change. What describes the machine itself, whatever runs on it, belongs to the module `linux`, which the interface shows [in a place of its own](architecture.md#choices).

1. Create `internal/module/<name>/`, with a factory and a reader:

   ```go
   // New builds the module from its settings.
   func New(raw json.RawMessage) (module.Module, error)

   // Read never fails: problems go into Status and Messages.
   func (r *reader) Read(ctx context.Context) contract.Document
   ```

2. Add one line to `internal/modules/modules.go`. The module can then be used in an agent, or directly by the interface if the service is read over the network.
3. Add it to `kinds` in `internal/setup/setup.go`, with its questions and a name that suits all languages, so that the assistant proposes it. A test fails as long as it is missing.
4. Add tests, with files or answers from **each version** of the service that the module supports, plus cut, damaged and unknown ones.
5. Add the versions to the table of the README.

## Rows that are devices

When the rows of a view are about devices of the network, say it in `Device`, so that the interface can gather on [one page](architecture.md#one-page-for-a-device) what several services know of the same one. The fields are in [contract.md](contract.md#devices).

- Only give a MAC address that the service itself knows. Never look for it with the name or the IP address.
- In `Holds`, count as proved only the states in which the service guarantees the address to this device.
- In `Brief`, keep the four or five columns that say how the device is doing. The page leads to the whole table.

## Rules

- Only read. If a service offers a way to read that can also write, look for another one, or use an account that cannot write.
- Run a program of the system only if no file gives the same thing. Use `module.Command`, with arguments written in the code, and say in [architecture.md](architecture.md) why the program changes nothing.
- Never guess. Return `unsupported` for an unknown format, `partial` for incomplete data, an empty cell for an unknown value.
- Data about people needs a purpose: show it only if the state of the service cannot be understood without it. Then describe it in [privacy.md](privacy.md) and on the page "Your data" (`privacy.*` in `internal/web/i18n`). This also holds for any new field of an account.
- Give a number the type `number` only if it counts or measures something. A port or an identifier is a `text`: the interface groups the digits of a number, but sorts both in the same way.
- Do not call something good from old data. The interface sees to it when a reading fails. If the service itself stopped writing, only the module knows: say so in a message, and use the tone `neutral`.
- Send only what is displayed. Decode only the fields you need, and do not quote the source in messages.
- Use no real name, address or domain in examples: `192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32` and `example.org` exist for this, and `198.18.0.0/15` when these are too small. The files written by OpenVPN use `10.8.0.0/16`, as its own examples do.
- Add a module for a real use, not in advance.
