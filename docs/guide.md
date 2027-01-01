# User guide

[Türkçe](guide.tr.md)

Every page of the program has a **?** button with a short version of this guide.

- [Start](#start)
- [Check a disk](#check-a-disk)
- [A disk is missing in the list](#a-disk-is-missing-in-the-list)
- [Erase and format](#erase-and-format)
- [Install a system](#install-a-system)
- [Clean-up levels](#clean-up-levels)
- [Make a clean Windows ISO](#make-a-clean-windows-iso)
- [Install from a USB drive with Ventoy](#install-from-a-usb-drive-with-ventoy)
- [Design and print labels](#design-and-print-labels)
- [Connect a printer](#connect-a-printer)
- [Settings](#settings)

## Start

Start `Demu.exe` and allow the administrator rights. Nothing is installed. On the left are the pages
**Disks**, **Systems** and **Labels**, below them the printer and the settings.

![The page Disks](guide/disks.png)

## Check a disk

1. Connect the disk. It appears by itself after a few seconds.
2. Click it in the list. The big number is its health.

| Rating | Meaning |
| --- | --- |
| Healthy | No problems found |
| Worn | Works, but shows wear or errors. Do not keep important data on it |
| Replace | May be failing. Do not use it |
| Health not readable | The disk or its enclosure gives no health data. This does not mean that it is broken |

**Technical details** at the bottom lists every value the disk reports.

## A disk is missing in the list

Click **Disk not listed?** below the list. The window shows live which USB storage devices Windows sees. Switch
the device off and on while you watch:

| What happens | What it means |
| --- | --- |
| Nothing changes | No signal reaches the computer: power adapter, cable, port or the device itself |
| "Does not answer" | It is plugged in but fails to start: try another cable, another port and its own power adapter |
| "Connected", but the disk is not in the list | The device works but sees no disk. Push the disk in fully or use the other bay |

Copy stations (cloners) usually have a mode that copies without a computer. In that mode they are invisible to
Windows; switch them to PC mode.

![What Windows sees on USB](guide/usb.png)

## Erase and format

Select the disk and choose what you want to do:

| Button | What it does | Time |
| --- | --- | --- |
| Delete all partitions | Removes the partitions. Special programs can still recover the data | Seconds |
| Erase completely | Writes zeros everywhere and checks the result | Hours on large disks |
| Format for Windows | Makes one empty NTFS or exFAT drive | Seconds |

Before anything is erased you type the last characters of the serial number. Compare them with the sticker on the
disk. The disk that Windows runs from is always locked.

## Install a system

1. Open **Systems** and download a system, or add your own ISO file. Find it with the search, by kind (Windows, Windows
   Server, Linux, Virtualization) or with **Normal** and **Debloat**.
2. Select the disk, choose **Install a system** and pick the image.
3. Enter a name, a user and a password. Remote Desktop or SSH is already turned on.
4. Choose [what should be removed](#clean-up-levels).
5. Confirm with the serial number and wait. The window shows every step, the speed and the remaining time.
6. [Take the disk out](#take-the-disk-out), put it into the computer and switch it on.

![The page Systems with search and categories](guide/systems.png)

![Installing a system](guide/install.png)

## Take the disk out

When a job is finished, click **Remove safely** on the card or next to the name of the disk. Unplug the disk when the
program says so. If a dock holds several disks, the program names all of them first, because they are switched off together.

To leave while a job is running, tick **Switch off the computer when everything is finished** on its card. The program
counts down one minute before it switches the computer off, and you can stop it. If a job failed, the computer stays
on, so that you can read what happened.

## Clean-up levels

Every level includes those before it. **What is removed?** next to the choice shows the full list for your system, and
[cleanup.md](cleanup.md) has the lists of all systems.

| Level | Windows 10, 11 | Windows Server | Linux |
| --- | --- | --- | --- |
| Original | Nothing is removed | Nothing | Nothing |
| Basic | Advertising, games, news, Copilot, trial apps | Suggestions | Reports to the makers, advertising |
| Standard | OneDrive and rarely used apps | Azure Arc, OneDrive | Snap, Bluetooth, modem, printing, web administration |
| Aggressive | Everything but Store, Edge and basic tools | Old parts, usage data | Services a server rarely needs |
| Max | Everything but the operating system | Edge and all extra apps | Manuals, Wi-Fi tools and all extras |

Updates, security, network and remote access work at every level. Proxmox has two levels: *Basic* makes updates work
without a subscription, *Standard* also turns off the high availability services, which only a cluster needs.

![What a level removes](guide/levels.png)

## Make a clean Windows ISO

1. Open **Systems** and click **Make a clean ISO** next to a Windows image.
2. Choose the edition and one or more levels. You get one ISO file per level in the download folder.
3. Windows Setup shows the file as, for example, *Windows 11 Pro 24H2 - Demu Debloat Max*. It asks for the disk, the user and the password. It never erases a disk by itself.

Microsoft does not allow passing on changed Windows files. Keep them for your own computers.

## Install from a USB drive with Ventoy

[Ventoy](https://www.ventoy.net) makes a drive from which a computer can start any ISO file that you copy onto it.

1. Install Ventoy on the drive. This normally erases it.
2. Copy the ISO files onto it, for example into a folder `OlfeISO` with the
   subfolders `Normal` and `Debloat`. The program finds the files in these folders, too.
3. Start the computer from the drive and choose a file in the menu.

If the computer has Secure Boot, Ventoy shows a blue window at the first start. Follow its steps to enroll the key, or
turn Secure Boot off.

## Design and print labels

1. Open **Labels** and choose a template on the left, or an empty one.
2. Set the size of your label at the top.
3. Add text, QR codes, barcodes, lines and pictures. Drag them with the mouse; size, font and position are on the right.
4. Insert fields such as model, serial number, capacity or health. They are replaced by the values of the disk. [All variables with examples](labels.md)
5. Choose a disk below the label to see it with real data, then click **Print**.

![The label designer](guide/labels.png)

From the page **Disks**, **Print label** prints a label for the selected disk directly.

## Connect a printer

1. Switch the printer on, open the printer page and click **Search for printers**.
2. Connect it. A USB cable is the fastest and most reliable way.
3. Choose the size of the label in the printer and print a test label.

With Bluetooth the printer must not be connected to a phone at the same time. If it is not found, switch it off
and on and search again. The program supports NIIMBOT printers, every printer installed in Windows, and network label printers
that understand ZPL or TSPL.

## Settings

Language (32 languages), light or dark appearance and the mirror server for downloads.
