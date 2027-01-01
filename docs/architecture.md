# Architecture

## Overview

```text
WebView2 window  --HTTP on 127.0.0.1-->  cmd/app
                                           |-- internal/health      read disks
                                           |-- internal/ops         write to disks
                                           |     |-- internal/raw      partition table, zeroing
                                           |     |-- internal/pve      Proxmox in QEMU
                                           |     '-- internal/osinst   Linux in QEMU, Windows with DISM
                                           |-- internal/fetch       ISO downloads
                                           |-- internal/usb         which USB devices Windows sees
                                           '-- internal/niimbot, sysprint, labels
```

The program runs as administrator. Its local server accepts only its own window: it checks a random key, the
host name and the origin of every request.

## Actions that write to disks

`internal/ops` is the only way to a write action.

1. `Plan` reads the disk again and decides whether it is locked. It returns a fingerprint of the partition table
   and the word that the user has to type.
2. `Start` checks the request, runs `Plan` again and compares the fingerprint and the word.
3. The job runs in the background. The interface asks for its state with `Jobs`.

`raw.Begin` dismounts all volumes of the disk before anything is written. If one of them cannot be released, it
stops.

## Linux and Proxmox

The original installer runs in QEMU with the physical disk as its only disk. Windows keeps the disk offline
meanwhile. Kernel and initrd are taken from the ISO and started directly.

| System | Answers | How they reach the installer |
| --- | --- | --- |
| Debian | preseed | added to the initrd |
| Ubuntu | autoinstall | virtual drive labelled `CIDATA` |
| RHEL family | Kickstart | added to the initrd |
| Proxmox VE | answer file | added to a copy of the ISO |

The virtual machine has two serial ports. The first one carries the normal output, which is shown as the log. On the
second one our scripts write lines that `osinst.Linux.Install` understands:

| Line | Meaning |
| --- | --- |
| `OLFE: <text>` | New phase |
| `OLFE-OK` | The last step has finished |
| `OLFE-FAIL <text>` | Error |

An installation only counts as successful after `OLFE-OK`. Proxmox has no second port; there the program reads
the messages of the installer.

At the end, scripts make the disk independent of the virtual machine: boot loaders for BIOS and UEFI, an initramfs
with all drivers, a network setup that fits every card, and no serial console. The Proxmox installer has no such
script; `kernelLine` in `internal/pve` explains how the serial console is kept out there.

Windows 11 lowers the timer resolution of background processes. Kernels with a 1 ms timer may then stop at the start
with "IO-APIC + timer doesn't work", so `pve.FullSpeed` switches this off for QEMU.

## Windows

`windows.ps1` partitions the disk, applies the chosen edition with DISM, optionally removes apps, writes settings to
the offline registry, and adds `unattend.xml` and `first.ps1`. It reports to `windows.go` with one line per
message:

| Prefix | Meaning |
| --- | --- |
| `A` | Phase |
| `P` | Percent, -1 for unknown |
| `I` | Log line |
| `U` | Warning, shown after the installation |
| `J` | Result as JSON |
| `E` | Error |

`first.ps1` runs at the first start. It sets the fixed IP address and Remote Desktop and deletes the answer file.
Remote Desktop is also in `unattend.xml`, because Windows skips `SetupComplete.cmd` with an OEM product key.

## Keyboards, time zones and locales

`internal/osinst/region` has one entry per choice with the name that each system uses. `osinst.Choices()` gives the
lists to the interface, and `Validate` accepts only values from them. To add a keyboard, add one line to
`region.go`; the tests check it for every system.

## Messages and translation

All messages are English. A message with values is made from a constant template, for example
`fmt.Errorf("cannot open disk %d: %w", n, err)`. The language files use the same template as the key, with `{0}`, `{1}`
instead of the values: `"cannot open disk {0}: {1}"`. If you change a message, change its key in all language files.

## Clean-up levels

`internal/osinst/clean.go` holds the lists of everything that the levels remove. The Linux scripts are built from them and
the window "What is removed?" shows them. For Windows the work is done by `windows.ps1`, which matches the names of the
image; change both together. On Debian and Ubuntu, apt simulates every removal first: a package stays when something that the
system needs would go with it.
