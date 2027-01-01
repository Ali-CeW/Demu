# Demu

A single Windows program for everyone who works with many disks: see at once whether a disk is
healthy, erase it safely, install an operating system on it without clicking through a setup, and
print a label for it.

[Website](https://ali-cew.github.io/Demu/) | [User guide](docs/guide.md) ([Türkçe](docs/guide.tr.md)) | [Label variables](docs/labels.md)

[![Watch the video (Turkish, 2 minutes)](docs/video/poster.jpg)](https://ali-cew.github.io/Demu/index.tr.html#video)

[Watch the video (Turkish, 2 minutes)](https://ali-cew.github.io/Demu/index.tr.html#video)

![The program in light mode](docs/screenshot-light.png)

<details><summary>Dark mode</summary>

![The program in dark mode](docs/screenshot-dark.png)

</details>

> [!WARNING]
> This program erases disks. Erased data cannot be brought back. Read [Safety](#safety) before you
> use it, and disconnect disks that you do not want to touch.

## Why I made it

I work in a data centre, at Olfe. Preparing a server there meant restarting it again and again, waiting each
time, and spending hours in a noisy room: first to check the health of the disks, then to go back and install the
system. I made Demu to shorten this work. Connect the disk to your own computer, check its health, erase it, install the
system and print the label, all in one place. Then put the disk into the server and start it.

Demu is developed by Ali Cem.

## What it does

- **Health:** reads the health data of SATA, NVMe and SAS disks, also through many USB docks, and turns it
  into a plain rating: healthy, worn or replace. If a disk or dock gives no health data, the program says so.
- **Erase:** deletes one partition or all of them, or writes zeros to the whole disk and checks the
  result by reading.
- **Format:** prepares a disk for Windows as NTFS or exFAT.
- **Install a system:** choose an ISO, a name and a password. The program installs Linux, Proxmox VE or
  Windows on the connected disk. Then put the disk into the target computer and start it.
- **Clean systems:** Windows, Windows Server and Linux can be installed without advertising, unneeded apps, services and
  packages, in four levels. Windows can also be turned into a clean ISO file.
- **Find missing disks:** shows live which USB storage devices Windows sees and which ones do not answer.
- **Labels:** designs disk labels with text, QR codes, barcodes and pictures, and prints them on NIIMBOT printers
  over Bluetooth, on every printer installed in Windows and on network label printers.

New here? The user guide explains every page, in [English](docs/guide.md) and [Turkish](docs/guide.tr.md).

## Download

1. Get `Demu.exe` from the [latest release](https://github.com/Ali-CeW/Demu/releases/latest).
   There is nothing to install.
2. Optional: compare its checksum with `SHA256SUMS`:
   `Get-FileHash .\Demu.exe`
3. Start it. Windows asks for administrator rights, because reading and writing disks needs them.

You need 64-bit Windows 10 or 11, or Windows Server 2016 or later, with the
[WebView2 runtime](https://developer.microsoft.com/microsoft-edge/webview2/) (part of Windows 11).
Installing Linux or Proxmox needs about 4 GB of free memory. It is much faster with the Windows
feature "Windows Hypervisor Platform" turned on.

The program is not signed yet, so Windows SmartScreen may show a warning.

## Install a system on a disk

1. Connect the disk, for example in a USB dock, and select it in the list.
2. Choose **Install a system**, then pick an ISO. You can download one from the built-in list or add your
   own file. The program also looks in `Downloads`, in a folder `iso` next to the program and in a
   folder `OlfeISO` at the top of every drive.
3. Fill in the form, confirm with the last 4 characters of the serial number and wait.
4. Put the disk into the target computer and start it.

### Supported systems

| System | Versions | Status |
| --- | --- | --- |
| Proxmox VE | 9 and later | **Tested** with 9.2 and 9.3: starts in BIOS and UEFI virtual machines |
| Debian | 12, 13 (netinst or DVD) | **Tested** with 13.7: starts in BIOS and UEFI virtual machines. 12 not tested |
| Ubuntu Server | 22.04 and later | **Tested** with 26.04.1: starts in BIOS and UEFI virtual machines. Others not tested |
| AlmaLinux | 9, 10 (minimal or DVD) | **Tested** with 10.2: starts in BIOS and UEFI virtual machines. 9 not tested |
| Rocky Linux, CentOS Stream, Oracle Linux, RHEL | 9, 10 | Supported by design, not tested |
| Windows Server | 2016, 2019, 2022, 2025 | **Tested** with 2022 (UEFI) and 2025 (BIOS and UEFI), also at the level Max: both start and accept Remote Desktop. 2016 and 2019 install without errors, but were not started |
| Windows | 10 (1607 and later), 11 | **Tested** with 10 Pro 22H2 at the level Max and 11 Enterprise 24H2: start in UEFI virtual machines |

Only 64-bit x86 systems are supported. The tests used US, Turkish, German, French and
Spanish keyboards and regions. The others follow the documentation of each system but have not been tried. If
something works or fails for you, please
[tell us](https://github.com/Ali-CeW/Demu/issues).

Good to know:

- Linux disks use GPT and can start with both BIOS and UEFI. For Windows you choose UEFI or legacy BIOS.
- The installed system is not tied to the computer it was made on: it carries all drivers of the
  distribution and works with any network card.
- Remote Desktop (Windows) and SSH (Linux) are turned on, so that you can connect over the network. You can turn them
  off in the installation window. Windows Home has no Remote Desktop, and on Proxmox SSH is always on.
- On Linux you get one user with `sudo`. The root account is locked. On Proxmox you
  get `root`.
- Installing Debian needs an internet connection.
- One system is installed at a time. Meanwhile you can connect, erase and format other disks.
- For Arabic, Greek, Hebrew, Russian and Ukrainian keyboards the US layout is installed as well, so that
  you can type passwords. Switch with Alt+Shift, on Windows also with Windows+Space.
- The Proxmox installer offers fewer keyboards; the program tells you if yours is missing.
- Every system can be cleaned while it is installed. Windows can also be turned into a new, clean ISO file (**Systems**,
  **Make a clean ISO**). Every level includes those before it:

  | Level | Windows 10, 11 | Windows Server | Linux |
  | --- | --- | --- | --- |
  | Original | Nothing is removed | Nothing | Nothing |
  | Basic | Advertising, games, news, Copilot, trial apps | Suggestions | Reports to the makers, advertising |
  | Standard | OneDrive and rarely used apps | Azure Arc, OneDrive | Snap, Bluetooth, modem, printing, web administration |
  | Aggressive | Everything but Store, Edge and basic tools | Old parts, usage data | Services a server rarely needs |
  | Max | Everything but the operating system | Edge and all extra apps | Manuals, Wi-Fi tools and all extras |

  The program lists every single item behind **What is removed?**, and so does [docs/cleanup.md](docs/cleanup.md). Updates,
  security, network and remote access work at every level. Without the Store, apps from the Store cannot be installed.
  A clean ISO asks for the disk, the user name and the password; it never erases a disk by itself. Microsoft does
  not allow passing on changed Windows files, so keep these ISO files for your own computers.
- The language of Windows is the one of the ISO. Region, keyboard and time zone can be chosen.

### ISO files and licence keys

This project does **not** contain or distribute ISO files or licence keys.

- The built-in list shows files of a mirror server, by default `mirror.olfe.tr`. Every download is checked
  with SHA-256. You can enter another mirror in the settings, see [docs/mirror.md](docs/mirror.md).
- The Windows Server files in the list are the free evaluation versions of Microsoft. They expire after
  180 days and are meant for testing.
- The list has no Windows 10 or 11. Download the ISO from
  [Microsoft](https://www.microsoft.com/software-download) and add it.
- You need a valid licence for every Windows that you install. The product key is optional during the
  installation and can be entered later.

Automatic device encryption of Windows is turned off in every case, because the disk moves to another computer. You
can turn BitLocker on later.

## Safety

The program is built so that the wrong disk is hard to hit:

- The Windows disk, the disk with a page file and the disk that the program runs from are locked. So are
  hidden disks, members of Storage Spaces, dynamic disks and cluster disks. If the role of a disk cannot be
  determined, it is locked too.
- Every action that erases data asks for the last 4 characters of the serial number, which you can
  compare with the sticker on the disk. Disks without a serial number ask for the word `ERASE`.
- A disk inside the computer, which is not connected by USB, needs an extra confirmation.
- If the content of the disk changes between looking and confirming, the action is refused.
- If two disks report the same identity, both are refused.
- Long preparations run first. Before erasing for a Proxmox installation, the disk is checked again.
- The window talks to the program through a local address that only accepts this window.

What you should know:

- **SSDs:** overwriting does not reach the reserve area of an SSD. To sell an SSD with confidential data, also
  use the erase tool of its manufacturer.
- **Windows passwords:** Windows needs the password in its answer file, where it is encoded but not encrypted.
  The file can only be read by administrators and is deleted at the first start. Keep the disk safe until
  then, or change the password afterwards. Linux and Proxmox only get a hash.
- **Network:** there is no telemetry. The program only contacts the mirror when you open the list or download an
  ISO. Linux installers can download packages from the servers of their distribution. Debian uses the mirror as its
  package server, see [docs/mirror.md](docs/mirror.md).

There is no warranty, see [LICENSE](LICENSE). Found a security problem? See [SECURITY.md](SECURITY.md).

## Labels

![The label designer](docs/screenshot-labels.png)

A label contains variables. Write `{model}`, `{serial}` or `{health}` into a text, a QR code or a barcode, and the program
replaces it with the value of the disk when it prints:

| You write | It prints |
| --- | --- |
| `{model}` | Samsung SSD 870 EVO 1TB |
| `S/N {serial}` | S/N S6PTNM0T512345K |
| `{capacity} {type}, {health}` | 1 TB SSD, 96% |
| `{status}` | Healthy |

All 18 variables with examples: [docs/labels.md](docs/labels.md) ([Türkçe](docs/labels.tr.md)).

- **NIIMBOT** printers over Bluetooth or a serial port. Not every model has been tried.
- **Every printer installed in Windows.**
- **Label and receipt printers that understand ZPL, TSPL, EPL, CPCL or ESC/POS**, over the network (port 9100), a
  serial port or a Windows printer queue.

## Languages

The program is available in English, Arabic, Bulgarian, Chinese (simplified and traditional), Czech, Danish,
Dutch, Finnish, French, German, Greek, Hebrew, Hindi, Hungarian, Indonesian, Italian, Japanese, Korean,
Norwegian, Persian, Polish, Portuguese, Romanian, Russian, Slovak, Spanish, Swedish, Thai, Turkish, Ukrainian and
Vietnamese. It follows the language of Windows, and you can change it in the settings.

Most translations were made with the help of AI and have not been checked by native speakers.
Corrections are very welcome and need no programming, see
[CONTRIBUTING.md](CONTRIBUTING.md#translations).

## Build it yourself

You need [Go](https://go.dev/dl) 1.26 or later and [7-Zip](https://www.7-zip.org) on Windows:

```powershell
git clone https://github.com/Ali-CeW/Demu
cd Demu
.\scripts\build.ps1
```

The result is `dist\Demu.exe`. The script downloads QEMU, which is too large for the repository,
and checks it. [docs/BUILD.md](docs/BUILD.md) explains the details.

## How it works

The program is written in Go. The user interface is a local web page in a WebView2 window.

| Folder | Content |
| --- | --- |
| `cmd/app` | The program: window, local server, settings, ISO library and the web interface in `web` |
| `internal/health` | Finds disks, reads S.M.A.R.T. data and rates it. Read only |
| `internal/ops` | All actions that write to a disk, with the safety checks |
| `internal/raw` | Direct disk access: partition table, erasing, checking |
| `internal/osinst` | Recognises ISO files, installs Linux (QEMU) and Windows (DISM), ISO list |
| `internal/osinst/region` | Keyboards, time zones and locales for every system |
| `internal/pve` | Proxmox VE installation |
| `internal/fetch` | Downloads in several parts, with checksum |
| `internal/niimbot`, `internal/sysprint`, `internal/printers`, `internal/labels` | Label printers and label templates |
| `tools`, `cmd/ostest`, `cmd/pvetest`, `cmd/fetch` | Tools for development |

Linux and Proxmox are installed by their own, original installers. They run in a hidden QEMU virtual machine
that has the real disk attached, and get their answers from a generated file (preseed, autoinstall,
Kickstart or Proxmox answer file). Windows is unpacked with DISM and set up with an answer file.
More in [docs/architecture.md](docs/architecture.md).

## Contributing

Bug reports, test results, translations and code are welcome: [CONTRIBUTING.md](CONTRIBUTING.md).

## Licence

[MIT](LICENSE). The released program contains QEMU, which is licensed under the GPL, and other components listed
in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Product names are trademarks of their owners, who have no
part in this project.
