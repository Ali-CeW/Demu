# Building

## Requirements

- 64-bit Windows 10 or later
- [Go](https://go.dev/dl) 1.26 or later. No C compiler is needed.
- [7-Zip](https://www.7-zip.org), only to unpack QEMU

## Build

```powershell
.\scripts\build.ps1                                     # build, get QEMU if it is missing
.\scripts\build.ps1 -Version 3.1.0                      # set the version
.\scripts\build.ps1 -QemuDir 'C:\Program Files\qemu'    # use an existing QEMU
.\scripts\build.ps1 -QemuInstaller .\qemu-w64-setup.exe # use a downloaded installer
.\scripts\build.ps1 -PlaceholderQemu                    # quick build without QEMU
```

If Windows blocks the script, run it with
`powershell -ExecutionPolicy Bypass -File scripts\build.ps1`.

The script does not need administrator rights and installs nothing. It creates:

| File | Content |
| --- | --- |
| `cmd/app/assets/qemu.zip` | The needed part of QEMU |
| `cmd/app/rsrc_windows_amd64.syso` | Icon, version and manifest, made from `res/winres.json` by [go-winres](https://github.com/tc-hib/go-winres) |
| `cmd/app/web/licences.txt` | Licence texts shown in the program |
| `dist/DiskSentinel-GUI.exe`, `dist/SHA256SUMS` | The result |

None of them belong in the repository.

Plain `go build ./cmd/app` and `go test ./...` need the first three files. To create them quickly, without QEMU, run
`.\scripts\build.ps1 -PlaceholderQemu -AssetsOnly`.

## QEMU

`cmd/app/assets/qemu.zip` is about 42 MB, so it is not stored in Git. It is made from the official QEMU for
Windows installer, which [qemu.org](https://www.qemu.org/download/#windows) links to. The script

1. downloads the installer from <https://qemu.weilnetz.de/w64/>,
2. compares it with the SHA-512 written in the script,
3. unpacks it with 7-Zip,
4. runs `tools/pack`, which takes `qemu-system-x86_64.exe`, the DLLs that it loads, four firmware files and
   the licences.

The result is the same byte for byte if the same Go version is used.

To update QEMU, change the file name and the SHA-512 in `scripts/build.ps1` and the version in
`THIRD_PARTY_NOTICES.md`, then repeat at least one Linux and one Proxmox installation.

## Time zones

`internal/osinst/region/zones_gen.go` is generated from the IANA time zone database and Unicode CLDR:

```powershell
go run ./tools/zones
```

The versions are set at the top of `tools/zones/main.go`.

## Tests

```powershell
$env:__COMPAT_LAYER = 'RunAsInvoker'   # only needed in a shell without administrator rights
go vet ./...
go test ./...
```

The first line is needed because the tests of `cmd/app` contain the manifest of the program, which asks for administrator
rights. With it, they run with your normal rights.

The tests do not change disks. To try a complete Linux installation, use an empty image file instead of a disk:

```powershell
fsutil file createnew disk.raw 17179869184
go run ./cmd/ostest -keyboard de -timezone Europe/Berlin -locale de_DE debian.iso C:\path\to\qemu disk.raw C:\path\to\work
```

Then start the image in a virtual machine with BIOS and with UEFI.

## Release

1. Update `CHANGELOG.md`.
2. Push a tag such as `v3.1.0`. The release workflow builds the program and creates a draft release with the
   program, its checksum and the licences.
3. Test the program from the draft, then publish it.

The program contains QEMU, so the GPL applies to every release: keep the links to the QEMU source code in
`THIRD_PARTY_NOTICES.md` correct, and keep the source available as long as you offer the release.
