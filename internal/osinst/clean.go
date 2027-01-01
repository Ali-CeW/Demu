package osinst

import (
	"fmt"
	"strings"
)

// What the clean-up levels remove. The installation scripts and the window that
// explains the levels use the same lists, so that the window never promises
// something else than what happens. For Windows, TestCleanList compares the
// lists with windows.ps1.

// CleanGroup is one kind of things that a level removes.
type CleanGroup struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// CleanLevel is a level and what it removes in addition to those before it.
type CleanLevel struct {
	Level  Level        `json:"level"`
	Groups []CleanGroup `json:"groups"`
}

// CleanInfo describes the levels of one system.
type CleanInfo struct {
	Levels []CleanLevel `json:"levels"`
	Stays  []string     `json:"stays"`
}

const (
	gApps     = "Apps"
	gParts    = "Parts of the system"
	gServices = "Services that are turned off"
	gSettings = "Settings"
	gPackages = "Packages"
)

type group = CleanGroup

var cleanWindows = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{
			{gApps, []string{"Xbox", "Solitaire Collection", "Bing News", "Bing Weather", "Bing Search", "Clipchamp", "Copilot", "Cortana", "LinkedIn", "Skype", "Microsoft Teams", "Microsoft 365 (Office Hub)", "Power Automate", "Dev Home", "Microsoft Family", "Mixed Reality Portal", "3D Viewer", "Print 3D", "Paint 3D", "Get Help", "Tips", "Feedback Hub", "Mobile Plans", "Wallet"}},
			{gSettings, []string{"No advertising ID, suggestions and advertised apps", "No news and widgets on the taskbar", "No Copilot and no Recall", "No web results in the search of the start menu", "Only required usage data is sent to Microsoft"}},
		}},
		{LevelStandard, []group{
			{gApps, []string{"OneDrive", "Outlook (new)", "Mail and Calendar", "People", "Maps", "OneNote", "Sticky Notes", "Microsoft To Do", "Phone Link", "Movies & TV", "Quick Assist"}},
		}},
		{LevelAggressive, []group{
			{gApps, []string{"Camera", "Sound Recorder", "Media Player", "Clock", "Cross Device", "Web Experience Pack"}},
			{gParts, []string{"WordPad", "Steps Recorder", "Internet Explorer", "Math Recognizer", "Windows Hello Face", "Windows Fax and Scan", "XPS Viewer", "Extended wallpapers", "SMB 1.0", "PowerShell 2.0"}},
			{gServices, []string{"DiagTrack", "dmwappushservice", "RetailDemo", "MapsBroker", "XblAuthManager", "XblGameSave", "XboxNetApiSvc", "XboxGipSvc", "WMPNetworkSvc"}},
			{gSettings, []string{"Usage data is off", "Apps do not run in the background", "Updates are not shared with other computers", "Edge does not start by itself", "No hibernation", "Empty start menu and taskbar", "File name extensions are shown"}},
		}},
		{LevelMax, []group{
			{gApps, []string{"Microsoft Store", "Microsoft Edge", "Windows Terminal", "winget", "Photos", "Calculator", "Paint", "Snipping Tool", "HEIF, HEVC, VP9, AV1, WebP, RAW"}},
			{gParts, []string{"Windows Media Player", "PowerShell ISE", "Handwriting", "Speech recognition", "Text to speech", "Text recognition (OCR)", "XPS printer", "Work Folders"}},
			{gServices, []string{"Fax", "PhoneSvc", "WalletService", "wisvc"}},
		}},
	},
	Stays: []string{"Windows Update", "Microsoft Defender", "Windows Firewall", "Remote Desktop", "Network drivers", "PowerShell", ".NET", "WebView2", "OpenSSH"},
}

// Windows Server has hardly any apps of its own.
var cleanServer = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{
			{gApps, []string{"Feedback Hub", "Copilot"}},
			{gSettings, []string{"Server Manager does not open by itself", "No advertising ID, suggestions and advertised apps", "No web results in the search of the start menu", "Only required usage data is sent to Microsoft"}},
		}},
		{LevelStandard, []group{{gParts, []string{"Azure Arc Setup", "OneDrive"}}}},
		{LevelAggressive, []group{
			{gParts, []string{"WordPad", "Steps Recorder", "Internet Explorer", "Math Recognizer", "Windows Fax and Scan", "XPS Viewer", "Extended wallpapers", "SMB 1.0", "PowerShell 2.0"}},
			{gServices, []string{"DiagTrack", "dmwappushservice", "RetailDemo", "MapsBroker"}},
			{gSettings, []string{"Usage data is off", "Updates are not shared with other computers", "Edge does not start by itself", "No hibernation", "Empty start menu and taskbar", "File name extensions are shown"}},
		}},
		{LevelMax, []group{
			{gApps, []string{"Microsoft Edge", "Windows Terminal", "winget"}},
			{gParts, []string{"Windows Media Player", "PowerShell ISE", "Handwriting", "Speech recognition", "Text to speech", "Text recognition (OCR)", "XPS printer"}},
			{gServices, []string{"Fax", "PhoneSvc", "WalletService", "wisvc"}},
		}},
	},
	Stays: []string{"Windows Update", "Microsoft Defender", "Windows Firewall", "Remote Desktop", "Server Manager", "Network drivers", "PowerShell", ".NET", "OpenSSH"},
}

const (
	sCloudOff = "cloud-init is off after the first start"
	sNoDocs   = "No manuals and documentation for new packages"
	sNoWeak   = "New packages come without recommended extras"
	sNoAds    = "No advertising after signing in"
)

var linuxStays = []string{"Linux kernel", "Hardware drivers", "sudo", "SSH", "NetworkManager", "curl", "nano"}

var cleanDebian = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{{gPackages, []string{"popularity-contest", "reportbug", "python3-reportbug", "apt-listchanges", "debian-faq", "doc-debian", "installation-report"}}}},
		{LevelStandard, []group{{gPackages, []string{"modemmanager", "bluez", "avahi-daemon", "cups", "cups-daemon", "exim4-base", "exim4-config", "laptop-detect", "task-english", "dictionaries-common", "wamerican", "ispell", "iamerican", "ibritish", "ienglish-common"}}}},
		{LevelAggressive, []group{{gPackages, []string{"rpcbind", "nfs-common", "telnet", "inetutils-telnet", "packagekit", "fwupd", "udisks2", "plymouth", "mailcap", "bind9-host", "bind9-dnsutils"}}}},
		{LevelMax, []group{{gPackages, []string{"man-db", "manpages", "groff-base", "wpasupplicant", "wireless-regdb", "iw", "whois", "traceroute"}}, {gSettings, []string{sNoDocs, sNoWeak}}}},
	},
	Stays: linuxStays,
}

var cleanUbuntu = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{
			{gPackages, []string{"popularity-contest", "ubuntu-report", "apport", "apport-core-dump-handler", "apport-symptoms", "python3-apport", "whoopsie", "landscape-common", "landscape-client"}},
			{gSettings, []string{sNoAds}},
		}},
		{LevelStandard, []group{{gPackages, []string{"snapd", "lxd-agent-loader", "lxd-installer", "modemmanager", "bluez", "avahi-daemon", "laptop-detect", "ubuntu-pro-client-l10n"}}}},
		{LevelAggressive, []group{
			{gPackages, []string{"packagekit", "packagekit-tools", "fwupd", "udisks2", "byobu", "ftp", "tnftp", "telnet", "inetutils-telnet", "sosreport", "sos", "pollinate", "plymouth", "plymouth-theme-ubuntu-text", "upower"}},
			{gSettings, []string{sCloudOff}},
		}},
		{LevelMax, []group{
			{gPackages, []string{"man-db", "manpages", "command-not-found", "python3-commandnotfound", "multipath-tools", "open-iscsi", "open-vm-tools", "bcache-tools", "wireless-regdb", "friendly-recovery", "bpftrace", "bpfcc-tools", "trace-cmd"}},
			{gSettings, []string{sNoDocs, sNoWeak}},
		}},
	},
	Stays: []string{"Linux kernel", "Hardware drivers", "sudo", "SSH", "Netplan", "curl", "nano"},
}

var cleanRHEL = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{{gPackages, []string{"subscription-manager", "subscription-manager-rhsm-certificates", "insights-client", "rhc"}}}},
		{LevelStandard, []group{{gPackages, []string{"cockpit", "cockpit-ws", "cockpit-system", "cockpit-bridge", "PackageKit", "plymouth", "abrt", "libreport"}}}},
		{LevelAggressive, []group{{gPackages, []string{"kexec-tools", "kdump-utils", "makedumpfile", "sos", "NetworkManager-team", "teamd", "lsscsi"}}}},
		{LevelMax, []group{
			{gPackages, []string{"man-db", "man-pages", "NetworkManager-wifi", "wpa_supplicant", "wireless-regdb", "iwlwifi-dvm-firmware", "iwlwifi-mvm-firmware", "iwlwifi-mld-firmware", "atheros-firmware", "brcmfmac-firmware", "mt7xxx-firmware", "realtek-wifi-firmware"}},
			{gSettings, []string{sNoDocs, sNoWeak}},
		}},
	},
	Stays: []string{"Linux kernel", "Hardware drivers", "sudo", "SSH", "NetworkManager", "firewalld", "SELinux", "dnf"},
}

// Proxmox needs nearly everything it installs, so it only has two levels.
var cleanProxmox = CleanInfo{
	Levels: []CleanLevel{
		{LevelLight, []group{{gSettings, []string{"Updates without a subscription (pve-no-subscription) instead of errors about the missing key"}}}},
		{LevelStandard, []group{{gServices, []string{"pve-ha-lrm", "pve-ha-crm"}}}},
	},
	Stays: []string{"Proxmox VE", "Linux kernel", "SSH", "ZFS", "LXC", "QEMU"},
}

// CleanList returns what the levels remove, by kind of system.
func CleanList() map[string]CleanInfo {
	return map[string]CleanInfo{"windows": cleanWindows, "server": cleanServer, "debian": cleanDebian, "ubuntu": cleanUbuntu, "rhel": cleanRHEL, "pve": cleanProxmox}
}

// packages lists everything that a level removes, including the levels before it.
func (c *CleanInfo) packages(l Level) string {
	var out []string
	for _, x := range c.Levels {
		if x.Level > l {
			break
		}
		for _, g := range x.Groups {
			if g.Title == gPackages {
				out = append(out, g.Items...)
			}
		}
	}
	return strings.Join(out, " ")
}

// cleanAPT is the clean-up for Debian and Ubuntu. Nothing in it can make the
// installation fail. Before something is removed, apt simulates it: a package
// stays when one of those that the system needs would go with it. The packages
// that the meta packages asked for count as wanted, otherwise autoremove would
// take half of the system along.
func (o *Options) cleanAPT(c *CleanInfo) string {
	if o.Clean < LevelLight {
		return ""
	}
	s := fmt.Sprintf(`echo "OLFE: Removing unneeded packages" > /dev/ttyS1
olfe_clean() {
    keep='^(sudo|openssh-server|openssh-client|openssh-sftp-server|network-manager|netplan.io|systemd|systemd-sysv|systemd-resolved|systemd-timesyncd|udev|dbus|grub.*|shim.*|linux-.*|firmware-.*|intel-microcode|amd64-microcode|initramfs-tools|curl|nano|ca-certificates|apt|cloud-init|locales|console-setup|keyboard-configuration|fdisk|iproute2|iputils-ping|isc-dhcp-client|dhcpcd-base|ifupdown|ufw|nftables|less|kbd)$'
    drop=' %s '
    installed() { dpkg-query -W -f '${db:Status-Abbrev} ${Package}\n' 2>/dev/null | awk '$1=="ii"{print $2}'; }
    goes() { apt-get -s "$@" | awk '$1=="Purg"||$1=="Remv"{print $2}'; }
    for p in $(installed); do
        case "$drop" in *" $p "*) continue ;; esac
        if echo "$p" | grep -qE "$keep"; then echo "$p"; fi
    done > /tmp/olfe-wanted
    for m in $(installed | grep -E '^(ubuntu-(minimal|standard|server|server-minimal)|task-.*)$'); do
        dpkg-query -W -f '${Depends}, ${Recommends}\n' "$m"
    done | tr ',|' '\n\n' | sed 's/(.*//; s/:any//; s/ //g' | sort -u | while read -r p; do
        [ -n "$p" ] || continue
        case "$drop" in *" $p "*) continue ;; esac
        installed | grep -qxF "$p" && echo "$p"
    done >> /tmp/olfe-wanted
    xargs -r apt-mark manual < /tmp/olfe-wanted > /dev/null
    rm -f /tmp/olfe-wanted
    list=
    for p in $drop; do if installed | grep -qxF "$p"; then list="$list $p"; fi; done
    if [ -n "$list" ]; then
        if goes purge $list | grep -qE "$keep"; then
            for p in $list; do goes purge "$p" | grep -qE "$keep" || apt-get -y purge "$p"; done
        else
            apt-get -y purge $list
        fi
    fi
    goes autoremove | grep -qE "$keep" || apt-get -y --purge autoremove
    apt-get clean
`, c.packages(o.Clean))
	if c == &cleanUbuntu {
		s += `    [ ! -f /etc/default/motd-news ] || sed -i 's/^ENABLED=.*/ENABLED=0/' /etc/default/motd-news
    chmod -x /etc/update-motd.d/10-help-text /etc/update-motd.d/50-motd-news /etc/update-motd.d/88-esm-announce /etc/update-motd.d/91-contract-ua-esm-status 2>/dev/null
    ! command -v pro > /dev/null || pro config set apt_news=false
`
		if o.Clean >= LevelStandard { // otherwise apt brings snapd back with the next package that wants it
			s += "    printf 'Package: snapd\\nPin: release a=*\\nPin-Priority: -10\\n' > /etc/apt/preferences.d/olfe-no-snapd\n"
		}
		if o.Clean >= LevelAggressive { // the first start still needs cloud-init: it creates the user
			s += `    printf '[Unit]\nDescription=Turn cloud-init off after the first start\nAfter=cloud-final.service\nConditionPathExists=!/etc/cloud/cloud-init.disabled\n[Service]\nType=oneshot\nExecStart=/usr/bin/touch /etc/cloud/cloud-init.disabled\n[Install]\nWantedBy=multi-user.target\n' > /etc/systemd/system/olfe-cloud-off.service
    systemctl enable olfe-cloud-off.service
`
		}
	}
	if o.Clean >= LevelMax {
		s += `    printf 'path-exclude=/usr/share/doc/*\npath-include=/usr/share/doc/*/copyright\npath-exclude=/usr/share/man/*\npath-exclude=/usr/share/info/*\n' > /etc/dpkg/dpkg.cfg.d/olfe-no-docs
    printf 'APT::Install-Recommends "false";\nAPT::Install-Suggests "false";\n' > /etc/apt/apt.conf.d/90olfe-small
    rm -rf /usr/share/man/* /usr/share/info/*
    find /usr/share/doc -type f ! -name copyright -delete
`
	}
	return s + "    true\n}\n( set +e; olfe_clean )\n"
}

// cleanDNF is the same for the Red Hat family. dnf itself refuses to remove
// protected packages.
func (o *Options) cleanDNF() string {
	if o.Clean < LevelLight {
		return ""
	}
	s := fmt.Sprintf(`echo "OLFE: Removing unneeded packages" > /dev/ttyS1
olfe_clean() {
    printf '%%s\n' sudo openssh-server openssh-clients NetworkManager firewalld systemd kernel kernel-core grub2-pc grub2-efi-x64 shim-x64 efibootmgr dracut dracut-config-generic linux-firmware selinux-policy-targeted dnf curl passwd glibc-all-langpacks > /etc/dnf/protected.d/olfe.conf
    [ "$(. /etc/os-release; echo "$ID")" != rhel ] || echo subscription-manager >> /etc/dnf/protected.d/olfe.conf # updates need it there
    for p in %s; do
        ! rpm -q "$p" > /dev/null 2>&1 || dnf -y --disablerepo='*' remove "$p"
    done
    rm -f /etc/dnf/protected.d/olfe.conf
`, cleanRHEL.packages(o.Clean))
	if o.Clean >= LevelMax {
		s += `    for l in tsflags=nodocs install_weak_deps=False; do grep -qxF "$l" /etc/dnf/dnf.conf || echo "$l" >> /etc/dnf/dnf.conf; done
    rm -rf /usr/share/man/* /usr/share/info/*
`
	}
	return s + "    true\n}\n( set +e; olfe_clean )\n"
}
