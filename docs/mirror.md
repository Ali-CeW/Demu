# ISO mirror

The list of systems to download comes from a mirror server. The default is `https://mirror.olfe.tr`. You can enter
another address in the settings. It must start with `https://`.

## What a mirror must offer

**Files** below the base address, in the folders listed at the top of `internal/osinst/catalog.go`, for example:

```text
https://mirror.example.org/linux/debian/13/netinst/debian-13.7.0-amd64-netinst.iso
```

**A list** of each folder as JSON:

```text
GET https://mirror.example.org/api/list/?path=/linux/debian/13/netinst
```

```json
{
  "entries": [
    {
      "name": "debian-13.7.0-amd64-netinst.iso",
      "type": "file",
      "size": 790626304,
      "sha256": "64 hexadecimal digits"
    }
  ]
}
```

- The program shows the newest file of each folder that matches the expected name.
- All files of `/windows/windows-10` and `/windows/windows-11` are shown whose names start with `Windows_10_` or
  `Windows_11_`. A name like `Windows_10_Pro_22H2_TR_Debloat_4_Max.iso` puts a file into the category Debloat.
- Files without a SHA-256 are not shown, because they could not be checked.
- Missing folders are skipped.
- Redirects must stay on `https://`.
- Downloads are faster if the server supports range requests.

## Debian packages

The Debian installer downloads packages, and the installed system keeps using the same server for updates.

| Mirror setting | Debian package server |
| --- | --- |
| Default | `mirror.olfe.tr` |
| Any other address | `deb.debian.org` |

Packages are signed by Debian, so a mirror cannot change them. To change the server later, edit
`/etc/apt/sources.list` on the installed system.
