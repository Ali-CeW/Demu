# Contributing

Thank you for helping. Small changes can go straight into a pull request. For larger ones, please open an issue
first, so that we can agree on the way.

## Report a problem

Use the [issue forms](https://github.com/Ali-CeW/Demu/issues/new/choose). Remove serial numbers, names, addresses and
passwords from logs and screenshots. For security problems see [SECURITY.md](SECURITY.md).

Test reports are valuable too: which system and version you installed, on which computer, with BIOS or UEFI, and
whether it started.

## Translations

The language files are in `cmd/app/web/lang`, one per language, for example `de.json`. The key is the English text, the
value is the translation:

```json
{
  "the disk is no longer connected": "Die Festplatte ist nicht mehr verbunden",
  "cannot open disk {0}: {1}": "Festplatte {0} kann nicht geöffnet werden: {1}"
}
```

- Do not change the keys.
- Keep all placeholders such as `{0}`. You may change their order.
- Use short, simple words that a person without technical knowledge understands.
- Keep names such as Windows, Proxmox, GPT, UEFI and S.M.A.R.T.
- A missing entry is shown in English.

You can edit the file on GitHub, no programming is needed. `en.json` lists all
texts. To add a language, copy it, translate the values and add the language to the list in `cmd/app/web/js/i18n.js`.

## Code

See [docs/BUILD.md](docs/BUILD.md) for the setup and [docs/architecture.md](docs/architecture.md) for an overview.

- Run `gofmt`, `go vet ./...` and `go test ./...`. The automatic checks do the same. See
  [docs/BUILD.md](docs/BUILD.md#tests) if the tests ask for administrator rights.
- A new or changed text also goes into `cmd/app/web/lang/en.json`, with the same key and value.
- Comments and messages are short, plain English. Messages come from constant templates, because they are
  translated.
- Prefer the standard library. A new dependency needs a good reason and an entry in `THIRD_PARTY_NOTICES.md`.
- Do not commit ISO files, licence keys, QEMU or built programs.

### Changes that touch disks

- Never test on a disk with data that you need. Use image files, virtual disks or empty disks.
- All write actions go through `internal/ops`. Do not weaken or skip a check.
- The scripts for the installers were tuned on real installations. After a change, repeat a complete installation and
  start the result with BIOS and UEFI. Write in the pull request what you tested.

By contributing you agree that your work is released under the [MIT licence](LICENSE).
