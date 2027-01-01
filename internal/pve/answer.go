package pve

import (
	"fmt"
	"net/mail"
	"net/netip"
	"regexp"
	"strconv"
	"strings"

	"olfe.tr/disksentinel-pro/internal/osinst/region"
)

// NICMAC is the address of the virtual network card in the installation machine.
const NICMAC = "52:54:00:0f:e0:01"

// Options are the installation settings given by the user.
type Options struct {
	FQDN     string `json:"fqdn"`
	Password string `json:"password"`
	Email    string `json:"email"`
	CIDR     string `json:"cidr"`
	Gateway  string `json:"gateway"`
	DNS      string `json:"dns"`
	Country  string `json:"country"`  // ISO 3166, default: country of Locale
	Locale   string `json:"locale"`   // region.Locale ID, default en_US
	Keyboard string `json:"keyboard"` // region.Keyboard ID or Proxmox name, default us
	Timezone string `json:"timezone"` // IANA name, default UTC
	FS       string `json:"fs"`
	Clean    int    `json:"clean"` // 1: package source without subscription, 2: also no HA services
}

var (
	reFQDN = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
	reCC   = regexp.MustCompile(`^[a-z]{2}$`)
	// Layouts accepted by the installer.
	keyboards = " de de-ch dk en-gb en-us es fi fr fr-be fr-ca fr-ch hu is it jp lt mk nl no pl pt pt-br se si tr "
)

// Validate fills in the defaults and catches mistakes before the disk is touched.
func (o *Options) Validate() error {
	o.FQDN = strings.ToLower(strings.TrimSpace(o.FQDN))
	for _, p := range []*string{&o.Email, &o.CIDR, &o.Gateway, &o.DNS, &o.Country, &o.Locale, &o.Keyboard, &o.Timezone, &o.FS} {
		*p = strings.TrimSpace(*p)
	}
	if len(o.FQDN) > 253 || !reFQDN.MatchString(o.FQDN) {
		return fmt.Errorf("the server name must be complete, for example pve1.example.lan")
	}
	if len(o.Password) < 8 {
		return fmt.Errorf("the root password needs at least 8 characters")
	}
	if strings.ContainsAny(o.Password, "\x00\r\n") {
		return fmt.Errorf("the password cannot contain line breaks")
	}
	if a, err := mail.ParseAddress(o.Email); err != nil || a.Address != o.Email || strings.ContainsAny(o.Email, "\"\\") {
		return fmt.Errorf("enter a valid e-mail address")
	}
	pfx, err := netip.ParsePrefix(o.CIDR)
	if err != nil {
		return fmt.Errorf("write the IP address with its network size, for example 192.168.1.50/24")
	}
	gw, err := netip.ParseAddr(o.Gateway)
	if err != nil {
		return fmt.Errorf("the gateway is not valid")
	}
	if !pfx.Masked().Contains(gw) || gw == pfx.Addr() {
		return fmt.Errorf("the gateway must be in the same network as the IP address and differ from it")
	}
	if _, err := netip.ParseAddr(o.DNS); err != nil {
		return fmt.Errorf("the DNS address is not valid")
	}
	if o.Locale == "" {
		o.Locale = "en_US"
	}
	loc, ok := region.FindLocale(o.Locale)
	if !ok {
		return fmt.Errorf("this language and region is not supported")
	}
	if o.Country = strings.ToLower(o.Country); o.Country == "" {
		o.Country = loc.Country()
	}
	if !reCC.MatchString(o.Country) {
		return fmt.Errorf("the country code must have two letters, for example de")
	}
	if o.Keyboard == "" {
		o.Keyboard = "us"
	}
	if k, ok := region.FindKeyboard(o.Keyboard); ok {
		if k.Proxmox == "" {
			return fmt.Errorf("the Proxmox installer has no %s keyboard layout, choose another one, for example English (US)", k.Name)
		}
		o.Keyboard = k.Proxmox
	}
	if o.Keyboard == "" || !strings.Contains(keyboards, " "+o.Keyboard+" ") {
		return fmt.Errorf("this keyboard layout is not supported")
	}
	if o.Timezone == "" {
		o.Timezone = "UTC"
	}
	if o.Timezone, ok = region.Zone(o.Timezone); !ok {
		return fmt.Errorf("this time zone is not supported")
	}
	if !region.InZoneTab(o.Timezone) {
		return fmt.Errorf("the Proxmox installer has no such time zone, choose a city with the same time")
	}
	if o.Clean < 0 || o.Clean > 2 {
		return fmt.Errorf("this clean-up level does not exist")
	}
	if o.FS != "ext4" && o.FS != "xfs" {
		return fmt.Errorf("the file system must be ext4 or xfs")
	}
	return nil
}

// Files creates the answer files to add to the ISO. The password is only written
// as a hash.
func (o *Options) Files() ([]ExtraFile, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	hash, err := HashPassword(o.Password)
	if err != nil {
		return nil, err
	}
	ans := fmt.Sprintf(`[global]
keyboard = %q
country = %q
fqdn = %q
mailto = %q
timezone = %q
root-password-hashed = %q
reboot-mode = "power-off"

[network]
source = "from-answer"
cidr = %q
dns = %q
gateway = %q
filter.ID_NET_NAME_MAC = "*%s"

[disk-setup]
filesystem = %q
disk-list = ["sda"]

[first-boot]
source = "from-iso"
ordering = "before-network"
`, o.Keyboard, o.Country, o.FQDN, o.Email, o.Timezone, hash, o.CIDR, o.DNS, o.Gateway,
		strings.ReplaceAll(NICMAC, ":", ""), o.FS)
	return []ExtraFile{
		{Name: "auto-installer-mode.toml", Data: []byte("mode = \"iso\"\n")},
		{Name: "answer.toml", Data: []byte(ans)},
		{Name: "proxmox-first-boot", Data: []byte(strings.Replace(firstBoot, "@CLEAN@", strconv.Itoa(o.Clean), 1)), Exec: true},
	}, nil
}

// firstBoot runs when the disk starts in the real server for the first time. It
// replaces the name of the virtual network card with that of the real one. It also
// removes the serial console, in case a newer installer copied it (see kernelLine).
const firstBoot = `#!/bin/bash
# Olfe Disk Sentinel: adapt the network card name to the real hardware (runs once)
if grep -qs "console=ttyS" /etc/default/grub.d/installer.cfg; then
    rm -f /etc/default/grub.d/installer.cfg
    update-grub
fi
clean=@CLEAN@
if [ "$clean" -ge 1 ]; then
    cd /etc/apt/sources.list.d
    . /etc/os-release
    for f in *enterprise*.sources ceph.sources; do # Proxmox VE 9
        [ -f "$f" ] && grep -q enterprise.proxmox.com "$f" && { sed -i '/^Enabled:/d; /^Types:/i Enabled: false' "$f"; deb822=1; }
    done
    sed -i '/enterprise\.proxmox\.com/s/^deb/# deb/' ./*.list 2>/dev/null # Proxmox VE 8
    if [ -n "$deb822" ]; then
        printf 'Types: deb\nURIs: http://download.proxmox.com/debian/pve\nSuites: %s\nComponents: pve-no-subscription\nSigned-By: /usr/share/keyrings/proxmox-archive-keyring.gpg\n' "$VERSION_CODENAME" > olfe-pve.sources
    else
        echo "deb http://download.proxmox.com/debian/pve $VERSION_CODENAME pve-no-subscription" > olfe-pve.list
    fi
    cd /
fi
[ "$clean" -lt 2 ] || systemctl disable --now pve-ha-lrm pve-ha-crm
IF=/etc/network/interfaces
old=$(awk '$1=="bridge-ports"{print $2; exit}' "$IF")
[ -n "$old" ] || exit 0
[ -e "/sys/class/net/$old" ] && exit 0
udevadm settle --timeout=30
nics=()
for p in /sys/class/net/*; do
    [ -e "$p/device" ] && [ "$(cat "$p/type")" = 1 ] && [ ! -d "$p/wireless" ] && nics+=("${p##*/}")
done
[ ${#nics[@]} -gt 0 ] || { echo "no network card found"; exit 0; }
for n in "${nics[@]}"; do ip link set "$n" up; done
new=
for _ in $(seq 1 15); do
    for n in "${nics[@]}"; do
        [ "$(cat "/sys/class/net/$n/carrier" 2>/dev/null)" = 1 ] && { new=$n; break 2; }
    done
    sleep 1
done
new=${new:-${nics[0]}}
cp -a "$IF" "$IF.olfe-backup"
sed -i "s/\b$old\b/$new/g" "$IF"
echo "network card: $old -> $new"
exit 0
`
