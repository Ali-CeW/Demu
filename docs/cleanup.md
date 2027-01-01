# What the clean-up levels remove

Every level includes those before it. Parts that a system does not have are skipped. The program shows the same lists
behind **What is removed?**. They come from [internal/osinst/clean.go](../internal/osinst/clean.go).

## Windows 10 and 11

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Apps | Xbox, Solitaire Collection, Bing News, Bing Weather, Bing Search, Clipchamp, Copilot, Cortana, LinkedIn, Skype, Microsoft Teams, Microsoft 365 (Office Hub), Power Automate, Dev Home, Microsoft Family, Mixed Reality Portal, 3D Viewer, Print 3D, Paint 3D, Get Help, Tips, Feedback Hub, Mobile Plans, Wallet |
| Basic | Settings | No advertising ID, suggestions and advertised apps, No news and widgets on the taskbar, No Copilot and no Recall, No web results in the search of the start menu, Only required usage data is sent to Microsoft |
| Standard | Apps | OneDrive, Outlook (new), Mail and Calendar, People, Maps, OneNote, Sticky Notes, Microsoft To Do, Phone Link, Movies & TV, Quick Assist |
| Aggressive | Apps | Camera, Sound Recorder, Media Player, Clock, Cross Device, Web Experience Pack |
| Aggressive | Parts of the system | WordPad, Steps Recorder, Internet Explorer, Math Recognizer, Windows Hello Face, Windows Fax and Scan, XPS Viewer, Extended wallpapers, SMB 1.0, PowerShell 2.0 |
| Aggressive | Services that are turned off | DiagTrack, dmwappushservice, RetailDemo, MapsBroker, XblAuthManager, XblGameSave, XboxNetApiSvc, XboxGipSvc, WMPNetworkSvc |
| Aggressive | Settings | Usage data is off, Apps do not run in the background, Updates are not shared with other computers, Edge does not start by itself, No hibernation, Empty start menu and taskbar, File name extensions are shown |
| Max | Apps | Microsoft Store, Microsoft Edge, Windows Terminal, winget, Photos, Calculator, Paint, Snipping Tool, HEIF, HEVC, VP9, AV1, WebP, RAW |
| Max | Parts of the system | Windows Media Player, PowerShell ISE, Handwriting, Speech recognition, Text to speech, Text recognition (OCR), XPS printer, Work Folders |
| Max | Services that are turned off | Fax, PhoneSvc, WalletService, wisvc |

Always stays: Windows Update, Microsoft Defender, Windows Firewall, Remote Desktop, Network drivers, PowerShell, .NET, WebView2, OpenSSH.

## Windows Server

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Apps | Feedback Hub, Copilot |
| Basic | Settings | Server Manager does not open by itself, No advertising ID, suggestions and advertised apps, No web results in the search of the start menu, Only required usage data is sent to Microsoft |
| Standard | Parts of the system | Azure Arc Setup, OneDrive |
| Aggressive | Parts of the system | WordPad, Steps Recorder, Internet Explorer, Math Recognizer, Windows Fax and Scan, XPS Viewer, Extended wallpapers, SMB 1.0, PowerShell 2.0 |
| Aggressive | Services that are turned off | DiagTrack, dmwappushservice, RetailDemo, MapsBroker |
| Aggressive | Settings | Usage data is off, Updates are not shared with other computers, Edge does not start by itself, No hibernation, Empty start menu and taskbar, File name extensions are shown |
| Max | Apps | Microsoft Edge, Windows Terminal, winget |
| Max | Parts of the system | Windows Media Player, PowerShell ISE, Handwriting, Speech recognition, Text to speech, Text recognition (OCR), XPS printer |
| Max | Services that are turned off | Fax, PhoneSvc, WalletService, wisvc |

Always stays: Windows Update, Microsoft Defender, Windows Firewall, Remote Desktop, Server Manager, Network drivers, PowerShell, .NET, OpenSSH.

## Debian

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Packages | popularity-contest, reportbug, python3-reportbug, apt-listchanges, debian-faq, doc-debian, installation-report |
| Standard | Packages | modemmanager, bluez, avahi-daemon, cups, cups-daemon, exim4-base, exim4-config, laptop-detect, task-english, dictionaries-common, wamerican, ispell, iamerican, ibritish, ienglish-common |
| Aggressive | Packages | rpcbind, nfs-common, telnet, inetutils-telnet, packagekit, fwupd, udisks2, plymouth, mailcap, bind9-host, bind9-dnsutils |
| Max | Packages | man-db, manpages, groff-base, wpasupplicant, wireless-regdb, iw, whois, traceroute |
| Max | Settings | No manuals and documentation for new packages, New packages come without recommended extras |

Always stays: Linux kernel, Hardware drivers, sudo, SSH, NetworkManager, curl, nano.

## Ubuntu Server

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Packages | popularity-contest, ubuntu-report, apport, apport-core-dump-handler, apport-symptoms, python3-apport, whoopsie, landscape-common, landscape-client |
| Basic | Settings | No advertising after signing in |
| Standard | Packages | snapd, lxd-agent-loader, lxd-installer, modemmanager, bluez, avahi-daemon, laptop-detect, ubuntu-pro-client-l10n |
| Aggressive | Packages | packagekit, packagekit-tools, fwupd, udisks2, byobu, ftp, tnftp, telnet, inetutils-telnet, sosreport, sos, pollinate, plymouth, plymouth-theme-ubuntu-text, upower |
| Aggressive | Settings | cloud-init is off after the first start |
| Max | Packages | man-db, manpages, command-not-found, python3-commandnotfound, multipath-tools, open-iscsi, open-vm-tools, bcache-tools, wireless-regdb, friendly-recovery, bpftrace, bpfcc-tools, trace-cmd |
| Max | Settings | No manuals and documentation for new packages, New packages come without recommended extras |

Always stays: Linux kernel, Hardware drivers, sudo, SSH, Netplan, curl, nano.

## AlmaLinux, Rocky Linux, CentOS Stream, Oracle Linux, RHEL

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Packages | subscription-manager, subscription-manager-rhsm-certificates, insights-client, rhc |
| Standard | Packages | cockpit, cockpit-ws, cockpit-system, cockpit-bridge, PackageKit, plymouth, abrt, libreport |
| Aggressive | Packages | kexec-tools, kdump-utils, makedumpfile, sos, NetworkManager-team, teamd, lsscsi |
| Max | Packages | man-db, man-pages, NetworkManager-wifi, wpa_supplicant, wireless-regdb, iwlwifi-dvm-firmware, iwlwifi-mvm-firmware, iwlwifi-mld-firmware, atheros-firmware, brcmfmac-firmware, mt7xxx-firmware, realtek-wifi-firmware |
| Max | Settings | No manuals and documentation for new packages, New packages come without recommended extras |

Always stays: Linux kernel, Hardware drivers, sudo, SSH, NetworkManager, firewalld, SELinux, dnf.

## Proxmox VE

| Level | Kind | Removed or changed |
| --- | --- | --- |
| Basic | Settings | Updates without a subscription (pve-no-subscription) instead of errors about the missing key |
| Standard | Services that are turned off | pve-ha-lrm, pve-ha-crm |

Always stays: Proxmox VE, Linux kernel, SSH, ZFS, LXC, QEMU.

On RHEL the subscription tools stay, because its updates need them.
