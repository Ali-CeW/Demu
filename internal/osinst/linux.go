package osinst

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"olfe.tr/disksentinel-pro/internal/pve"
)

// The disk will move to another computer, so every system gets: GPT, BIOS and
// UEFI boot, an initramfs with all drivers and a network setup that is not tied
// to one card. The installer reports its state as OLFE lines on the second
// serial port (ttyS1); Install reads them.

// nmConnection is a NetworkManager profile for whichever network card is present.
func (o *Options) nmConnection() string {
	if !o.Static {
		return "[connection]\nid=olfe\ntype=ethernet\nautoconnect-priority=10\nmulti-connect=3\n\n[ipv4]\nmethod=auto\n\n[ipv6]\nmethod=auto\n"
	}
	return fmt.Sprintf("[connection]\nid=olfe\ntype=ethernet\nautoconnect-priority=10\n\n[ipv4]\nmethod=manual\naddress1=%s,%s\ndns=%s;\n\n[ipv6]\nmethod=auto\n", o.CIDR, o.Gateway, o.DNS)
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

const nmDir = "/etc/NetworkManager/system-connections"

// Depending on its version, signed GRUB looks for its configuration in
// EFI/<distribution> or boot/grub on the EFI partition; --removable does not
// write those.
const espCfg = `u=$(findmnt -no UUID /)
[ -n "$u" ]
for d in EFI/BOOT "EFI/$(. /etc/os-release; echo "$ID")" boot/grub; do
  mkdir -p "/boot/efi/$d"
  printf 'search.fs_uuid %s root\nset prefix=($root)/boot/grub\nconfigfile $prefix/grub.cfg\n' "$u" > "/boot/efi/$d/grub.cfg"
done
`

func (o *Options) debian() ([]pve.ExtraFile, error) {
	hash, err := pve.HashPassword(o.Password)
	if err != nil {
		return nil, err
	}
	services, tasks := "NetworkManager", "standard"
	if o.SSH {
		services, tasks = services+" ssh", tasks+", ssh-server"
	}
	late := `#!/bin/sh
# With the debconf connection and input of the installer, apt would wait for an answer forever.
exec < /dev/null > /dev/ttyS0 2>&1
unset DEBIAN_HAS_FRONTEND DEBCONF_REDIR DEBCONF_OLD_FD DEBCONF_SYSTEMRC
set -e
export DEBIAN_FRONTEND=noninteractive DEBCONF_NONINTERACTIVE_SEEN=true
apt() { apt-get -o Dpkg::Use-Pty=0 -o APT::CDROM::NoMount=true -o Acquire::Retries=3 "$@"; }
say() { echo "OLFE: $*" > /dev/ttyS1; }
trap 'echo OLFE-FAIL "last step (line $LINENO)" > /dev/ttyS1' EXIT
say "Adding hardware drivers"
sed -i 's/^deb cdrom/#&/' /etc/apt/sources.list
apt update || say "Package list could not be refreshed"
add=
for p in firmware-linux-free firmware-misc-nonfree firmware-realtek firmware-bnx2 firmware-bnx2x firmware-intel-graphics firmware-amd-graphics intel-microcode amd64-microcode; do
    if apt-cache show "$p" > /dev/null 2>&1; then add="$add $p"; fi
done
apt install -y $add || say "Extra drivers could not be installed"
say "Adding UEFI boot"
apt install -y grub-efi-amd64-bin grub-efi-amd64-signed shim-signed || apt install -y grub-efi-amd64-bin
sfdisk --no-reread --force --part-type /dev/sda 2 C12A7328-F81F-11D2-BA4B-00A0C93EC93B
sed -i -E 's/ ?console=ttyS[0-9][^ "]*//g; s/^GRUB_TERMINAL=.*serial.*//; s/^GRUB_SERIAL_COMMAND=.*//' /etc/default/grub
grub-install --target=x86_64-efi --efi-directory=/boot/efi --removable --no-nvram --uefi-secure-boot
` + espCfg + `grub-install --target=i386-pc /dev/sda
update-grub
printf 'source /etc/network/interfaces.d/*\n\nauto lo\niface lo inet loopback\n' > /etc/network/interfaces
echo ` + b64(o.nmConnection()) + ` | base64 -d > ` + nmDir + `/olfe.nmconnection
chmod 600 ` + nmDir + `/olfe.nmconnection
systemctl enable ` + services + `
` + o.cleanAPT(&cleanDebian) + o.setLocale() + `grep -q MODULES=most /etc/initramfs-tools/initramfs.conf || { echo "MODULES=most" > /etc/initramfs-tools/conf.d/olfe; }
update-initramfs -u -k all
sync
trap - EXIT
rm -f /root/olfe-final.sh
echo OLFE-OK > /dev/ttyS1
`
	supported, toggle := "en_US.UTF-8", ""
	if o.loc().ID != "en_US" {
		supported += ", " + strings.TrimSuffix(o.loc().Gen(), " UTF-8")
	}
	if !o.kb().Latin {
		toggle = "d-i keyboard-configuration/toggle select Alt+Shift\n"
	}
	seed := `d-i debian-installer/locale string en_US.UTF-8
d-i localechooser/supported-locales multiselect ` + supported + `
d-i keyboard-configuration/xkb-keymap select ` + o.kb().Debian + `
` + toggle + `d-i netcfg/choose_interface select auto
d-i netcfg/get_hostname string ` + o.Hostname + `
d-i netcfg/get_domain string
d-i netcfg/hostname string ` + o.Hostname + `
d-i hw-detect/load_firmware boolean false
d-i mirror/country string manual
d-i mirror/protocol string http
d-i mirror/http/hostname string ` + debianHost() + `
d-i mirror/http/directory string /debian
d-i mirror/http/proxy string
d-i passwd/root-login boolean false
d-i passwd/user-fullname string ` + o.User + `
d-i passwd/username string ` + o.User + `
d-i passwd/user-password-crypted password ` + hash + `
d-i clock-setup/utc boolean true
d-i clock-setup/ntp boolean false
d-i time/zone string ` + o.Timezone + `
d-i partman-auto/disk string /dev/sda
d-i partman-auto/method string regular
d-i partman-partitioning/choose_label select gpt
d-i partman-partitioning/default_label string gpt
d-i partman/default_label string gpt
d-i partman-auto/expert_recipe string olfe :: 1 1 1 free $gptonly{ } $primary{ } $bios_boot{ } method{ biosgrub } . 512 512 512 fat32 $gptonly{ } $primary{ } method{ format } format{ } use_filesystem{ } filesystem{ fat32 } mountpoint{ /boot/efi } . 4000 10000 -1 ext4 $gptonly{ } $primary{ } method{ format } format{ } use_filesystem{ } filesystem{ ext4 } mountpoint{ / } .
d-i partman-auto/choose_recipe select olfe
d-i partman-basicfilesystems/no_swap boolean false
d-i partman-partitioning/confirm_write_new_label boolean true
d-i partman/choose_partition select finish
d-i partman/confirm boolean true
d-i partman/confirm_nooverwrite boolean true
d-i partman/mount_style select uuid
d-i apt-setup/cdrom/set-first boolean false
d-i apt-setup/non-free-firmware boolean true
d-i apt-setup/contrib boolean false
tasksel tasksel/first multiselect ` + tasks + `
d-i pkgsel/include string sudo network-manager curl ca-certificates fdisk
d-i pkgsel/upgrade select safe-upgrade
popularity-contest popularity-contest/participate boolean false
d-i grub-installer/only_debian boolean true
d-i grub-installer/bootdev string /dev/sda
d-i finish-install/reboot_in_progress note
d-i debian-installer/exit/poweroff boolean true
d-i partman/early_command string echo "OLFE: Partitioning the disk" > /dev/ttyS1
d-i preseed/late_command string cp /olfe-final.sh /target/root/olfe-final.sh; in-target sh /root/olfe-final.sh
`
	return []pve.ExtraFile{{Name: "preseed.cfg", Data: []byte(seed)}, {Name: "olfe-final.sh", Data: []byte(late), Exec: true}}, nil
}

func (o *Options) ubuntu() (userData string, err error) {
	hash, err := pve.HashPassword(o.Password)
	if err != nil {
		return "", err
	}
	net := "network:\n  version: 2\n  renderer: networkd\n  ethernets:\n    olfe:\n      match: {name: \"e*\"}\n      optional: true\n"
	if o.Static {
		net += fmt.Sprintf("      addresses: [%q]\n      routes: [{to: default, via: %q}]\n      nameservers: {addresses: [%q]}\n", o.CIDR, o.Gateway, o.DNS)
	} else {
		net += "      dhcp4: true\n      dhcp6: true\n      dhcp-identifier: mac\n"
	}
	late := `#!/bin/bash
set -e
export DEBIAN_FRONTEND=noninteractive
echo "OLFE: Adding UEFI boot" > /dev/ttyS1
dpkg -s grub-efi-amd64-bin >/dev/null 2>&1 || apt-get install -y grub-efi-amd64-bin
dpkg -s shim-signed >/dev/null 2>&1 || apt-get install -y grub-efi-amd64-signed shim-signed || true
sed -i -E 's/ ?console=ttyS[0-9][^ "]*//g' /etc/default/grub
[ ! -d /etc/default/grub.d ] || sed -i -E 's/ ?console=ttyS[0-9][^ "]*//g' /etc/default/grub.d/*.cfg 2>/dev/null || true
grub-install --target=x86_64-efi --efi-directory=/boot/efi --removable --no-nvram --uefi-secure-boot
` + espCfg + `grub-install --target=i386-pc /dev/sda
update-grub
rm -f /etc/netplan/*
echo ` + b64(net) + ` | base64 -d > /etc/netplan/01-olfe.yaml
chmod 600 /etc/netplan/01-olfe.yaml
mkdir -p /etc/cloud/cloud.cfg.d
echo 'network: {config: disabled}' > /etc/cloud/cloud.cfg.d/99-olfe-network.cfg
` + o.cleanAPT(&cleanUbuntu) + o.setLocale() + `update-initramfs -u -k all
sync
rm -f /root/olfe-final.sh
`
	// Quoted, because YAML reads a bare no as false.
	kb := "{layout: " + yq(o.kb().XKB) + "}"
	if !o.kb().Latin {
		kb = "{layout: " + yq("us,"+o.kb().XKB) + ", variant: ',', toggle: alt_shift_toggle}"
	}
	return `#cloud-config
autoinstall:
  version: 1
  locale: ` + o.loc().Lang() + `
  timezone: ` + o.Timezone + `
  keyboard: ` + kb + `
  early-commands:
    - 'echo "OLFE: Partitioning the disk" > /dev/ttyS1'
  source: {id: ubuntu-server, search_drivers: false}
  apt: {fallback: offline-install, geoip: false}
  updates: security
  identity: {hostname: ` + yq(o.Hostname) + `, username: ` + yq(o.User) + `, realname: ` + yq(o.User) + `, password: ` + yq(hash) + `}
  ssh: {install-server: ` + strconv.FormatBool(o.SSH) + `, allow-pw: true}
  storage:
    swap: {size: 0}
    config:
      - {type: disk, id: d, path: /dev/sda, ptable: gpt, wipe: superblock-recursive, grub_device: true}
      - {type: partition, id: p1, device: d, number: 1, size: 1M, flag: bios_grub}
      - {type: partition, id: p2, device: d, number: 2, size: 512M, flag: boot}
      - {type: partition, id: p3, device: d, number: 3, size: -1}
      - {type: format, id: f2, volume: p2, fstype: fat32}
      - {type: format, id: f3, volume: p3, fstype: ext4}
      - {type: mount, id: m3, device: f3, path: /}
      - {type: mount, id: m2, device: f2, path: /boot/efi}
  late-commands:
    - 'echo ` + b64(late) + ` | base64 -d > /target/root/olfe-final.sh'
    - 'curtin in-target --target=/target -- bash /root/olfe-final.sh'
    - 'echo OLFE-OK > /dev/ttyS1'
  error-commands:
    - 'echo "OLFE-FAIL the installer reported an error" > /dev/ttyS1'
    - 'tail -n 60 /var/log/installer/subiquity-server-debug.log > /dev/ttyS0'
  shutdown: poweroff
`, nil
}

// setLocale generates the chosen locale and makes it the default. The installers
// themselves always run in en_US.
func (o *Options) setLocale() string {
	if o.loc().ID == "en_US" {
		return ""
	}
	return `for l in "en_US.UTF-8 UTF-8" "` + o.loc().Gen() + `"; do
    grep -qxF "$l" /etc/locale.gen || echo "$l" >> /etc/locale.gen
done
locale-gen && update-locale LANG=` + o.loc().Lang() + ` || echo "locale not set"
`
}

func yq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func (o *Options) rhel() ([]pve.ExtraFile, error) {
	hash, err := pve.HashPassword(o.Password)
	if err != nil {
		return nil, err
	}
	kb := "--xlayouts=" + o.kb().XKB
	services := "--enabled=NetworkManager --disabled=sshd"
	if o.SSH {
		services = "--enabled=sshd,NetworkManager"
	}
	if !o.kb().Latin {
		kb = "--vckeymap=us --xlayouts='us','" + o.kb().XKB + "' --switch='grp:alt_shift_toggle'"
	}
	// The minimal ISO only has the package with all locales. Without it the
	// installer silently changes the language to C.UTF-8, even for en_US.
	ks := `cmdline
cdrom
lang en_US.UTF-8
keyboard ` + kb + `
timezone ` + o.Timezone + ` --utc
network --bootproto=dhcp --device=link --activate --hostname=` + o.Hostname + `
rootpw --lock
user --name=` + o.User + ` --groups=wheel --iscrypted --password=` + hash + `
services ` + services + `
firewall --enabled --ssh
firstboot --disabled
ignoredisk --only-use=sda
zerombr
clearpart --all --initlabel --disklabel=gpt --drives=sda
part biosboot --fstype=biosboot --size=1 --ondisk=sda
part /boot/efi --fstype=vfat --size=512 --ondisk=sda
part /boot --fstype=ext4 --size=1024 --ondisk=sda
part / --fstype=xfs --size=4000 --grow --ondisk=sda
bootloader --location=mbr --boot-drive=sda
poweroff

%pre
echo "OLFE: Partitioning the disk" > /dev/ttyS1
%end

%packages --ignoremissing
@^minimal-environment
grub2-pc
grub2-efi-x64
shim-x64
efibootmgr
dracut-config-generic
linux-firmware
glibc-all-langpacks
%end

%post --erroronfail --log=/root/olfe-install.log
set -e
rpm -q grub2-pc grub2-efi-x64 shim-x64
echo "OLFE: Adding UEFI boot" > /dev/ttyS1
n=$(sfdisk --part-type /dev/sda 1 >/dev/null 2>&1; lsblk -nro PARTN,MOUNTPOINT /dev/sda | awk '$2=="/boot/efi"{print $1}')
[ -n "$n" ] || n=$(findmnt -no SOURCE /boot/efi | grep -oE '[0-9]+$')
sfdisk --part-type /dev/sda "$n" C12A7328-F81F-11D2-BA4B-00A0C93EC93B
[ -e /boot/efi/EFI/BOOT/BOOTX64.EFI ]
u=$(findmnt -no UUID /boot)
for d in /boot/efi/EFI/*/; do
    case "$d" in */BOOT/) continue;; esac
    printf 'search --no-floppy --fs-uuid --set=dev %s\nset prefix=($dev)/grub2\nexport $prefix\nconfigfile $prefix/grub.cfg\n' "$u" > "$d/grub.cfg"
done
sed -i -E 's/ ?console=ttyS[0-9][^ "]*//g; /GRUB_TERMINAL=.*serial/d; /GRUB_SERIAL_COMMAND/d' /etc/default/grub
[ ! -f /etc/kernel/cmdline ] || sed -i -E 's/ ?console=ttyS[0-9][^ ]*//g' /etc/kernel/cmdline
grubby --update-kernel=ALL --remove-args="console"
grep -q GRUB_TERMINAL /etc/default/grub || echo 'GRUB_TERMINAL_OUTPUT="console"' >> /etc/default/grub
grub2-mkconfig -o /boot/grub2/grub.cfg
rm -f ` + nmDir + `/*
echo ` + b64(o.nmConnection()) + ` | base64 -d > ` + nmDir + `/olfe.nmconnection
chmod 600 ` + nmDir + `/olfe.nmconnection
echo LANG=` + o.loc().Lang() + ` > /etc/locale.conf
` + o.cleanDNF() + `dracut --no-hostonly --regenerate-all --force
sync
echo OLFE-OK > /dev/ttyS1
%end

%onerror
echo "OLFE-FAIL the installer reported an error" > /dev/ttyS1
tail -n 40 /tmp/anaconda.log > /dev/ttyS0
poweroff -f
%end
`
	return []pve.ExtraFile{{Name: "ks.cfg", Data: []byte(ks)}}, nil
}

// cpio packs files into a "newc" archive that is appended to the installer's initrd.
func cpio(files []pve.ExtraFile) []byte {
	var b []byte
	add := func(name string, mode, ino int, data []byte) {
		b = fmt.Appendf(b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X", ino, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name)+1, 0)
		b = append(append(b, name...), 0)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
		b = append(b, data...)
		for len(b)%4 != 0 {
			b = append(b, 0)
		}
	}
	for i, f := range files {
		mode := 0o100600
		if f.Exec {
			mode = 0o100700
		}
		add(f.Name, mode, i+1, f.Data)
	}
	add("TRAILER!!!", 0, 0, nil)
	return b
}
