# Changelog

The format follows [Keep a Changelog](https://keepachangelog.com), the versions follow
[Semantic Versioning](https://semver.org).

## [3.0.0] - unreleased

First open source release. The program is now called Demu; before, it was Olfe Disk Sentinel. Settings and label designs
are kept.

### Added

- "Remove safely" switches a USB disk off before you unplug it, and the computer can switch itself off when all jobs are
  finished. It stays on if something failed.
- Search, categories and the choice Normal or Debloat for all systems, on the page Systems and while installing. ISO files in
  subfolders are found as well.
- New interface with a light and a dark theme: disks, systems, labels, printer and settings each have their own page.
- 32 languages. The program follows the language of Windows; another one can be chosen in the settings.
- Label designer: text with values of the disk, QR codes, barcodes, pictures, lines, frames and a health bar, with
  undo, own sizes, ready-made starting points, import and export.
- NIIMBOT printers over Bluetooth Low Energy, in addition to paired serial ports.
- Other printers: everything installed in Windows, and label printers that understand ZPL, TSPL, EPL, CPCL or ESC/POS
  over the network or a serial port.
- While a system is being installed, other disks can be connected, erased and formatted.
- Keyboard, time zone and language and region can be chosen for every installation: 31 keyboards, all IANA time
  zones and more than 130 locales. A Windows version that does not know the time zone is set to UTC and the program
  says so.
- Remote access has its own section in the installation window: Remote Desktop on Windows and SSH on Linux. Both are on
  unless you turn them off.
- Every system can be cleaned while it is installed, in four levels: Basic, Standard, Aggressive and Max. Max leaves only
  the operating system. This works for Windows, Windows Server, Debian, Ubuntu and the Red Hat family; Proxmox has two
  levels. A window lists everything that a level removes.
- All label variables are explained with examples in [docs/labels.md](docs/labels.md), and there is a website in `docs`.
- "Disk not listed?" shows live which USB storage devices Windows sees and when a missing one was last there.
- Every page explains itself with the button "?", and there is a [user guide](docs/guide.md) in English and Turkish.
- "Make a clean ISO" turns a Windows ISO into ready-made, cleaned ISO files that start with BIOS and UEFI.
- The address of the ISO mirror can be changed.
- Downloads show their speed, the write speed of the drive and the time left. Running jobs show all their steps, the
  write speed of the disk, the amount written and the time.
- Build script, automatic checks and documentation.

### Changed

- The health engine is now part of the program. Before, it was a separate file that was unpacked at every start.
- All messages and comments are in English and can be translated.
- Disks without a serial number are confirmed with the word `ERASE`.
- Keyboard, time zone and region start with the values of this computer and the chosen language, instead of Turkish
  settings.

### Fixed

- Windows Setup shows the edition of a clean ISO file. Before, the line was empty and the setup did not go on.
- What a job leaves behind when the program is ended by force is removed at the next start.
- Windows no longer restarts in the middle of its first setup when a driver asks for it on a slow computer.
- Windows apps that Windows itself protects are listed as kept instead of stopping the clean-up.
- Several disks can be installed with Windows at the same time, also from the same ISO file.
- Clean Windows ISO files are made on a virtual disk. Mounting the image hung on some computers.
- Closing the program during an installation gives the disk back to Windows and removes all temporary files.
- Windows 11 slowed down the installer in the background, which could stop it at the start.
- When the Bluetooth adapter receives nothing at all, the program says so instead of blaming the printer.
- New NIIMBOT printers receive a label over USB about seven times faster.
- Downloads are read back from the drive. A part that a bad cable or USB hub lost is fetched again, and if that does not
  help, the program says that the connection of the drive is the cause.
- Downloads are checked while they arrive, run one after the other and show how far the check is. Seven files at once on a
  slow disk looked as if the program had stopped.
- NIIMBOT printers print faster over Bluetooth: the program asks Windows for a fast connection, no longer waits longer
  than necessary between rows, and connects as soon as the print window opens.
- AlmaLinux and its relatives no longer end up without a language (C.UTF-8) when English (United States) is chosen.
- Proxmox no longer keeps the serial console of the installer, so its start messages appear on the screen.
