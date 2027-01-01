package osinst

import (
	"errors"
	"net/netip"
	"regexp"
	"strings"

	"olfe.tr/disksentinel-pro/internal/osinst/region"
)

// Level says how much is removed from a system.
type Level int

// The levels. Each one includes those before it.
const (
	LevelNone Level = iota
	LevelLight
	LevelStandard
	LevelAggressive
	LevelMax
)

var levelNames = [...]string{"Original", "Basic", "Standard", "Aggressive", "Max"}

func (l Level) valid() bool { return l >= LevelNone && l <= LevelMax }

// Options are the settings shared by Linux and Windows installations.
type Options struct {
	Hostname string `json:"hostname"`
	User     string `json:"user"`
	Password string `json:"password"`
	Static   bool   `json:"static"` // false: the address comes from DHCP
	CIDR     string `json:"cidr"`
	Gateway  string `json:"gateway"`
	DNS      string `json:"dns"`
	Keyboard string `json:"keyboard"` // region.Keyboard ID, default us
	Timezone string `json:"timezone"` // IANA name, default UTC
	Locale   string `json:"locale"`   // region.Locale ID, default en_US

	Clean Level `json:"clean"` // which apps, parts or packages are removed, see CleanList

	// Linux only
	SSH bool `json:"ssh"`

	// Windows only
	Edition int    `json:"edition"`
	Key     string `json:"productKey"`
	RDP     bool   `json:"rdp"`
	BIOS    bool   `json:"bios"` // MBR for legacy BIOS
}

// KeyboardChoice is a keyboard layout shown to the user.
type KeyboardChoice struct {
	region.Choice
	Proxmox bool `json:"proxmox"` // also offered by the Proxmox installer
}

// ChoiceList holds the values accepted by Options.
type ChoiceList struct {
	Keyboards []KeyboardChoice `json:"keyboards"`
	Timezones []string         `json:"timezones"`
	Locales   []region.Choice  `json:"locales"`
}

// Choices returns the keyboards, time zones and locales the user can pick.
// Locale names are in their own language and need no translation.
func Choices() ChoiceList {
	c := ChoiceList{Timezones: region.Zones()}
	for _, k := range region.Keyboards() {
		c.Keyboards = append(c.Keyboards, KeyboardChoice{region.Choice{ID: k.ID, Name: k.Name}, k.Proxmox != ""})
	}
	for _, l := range region.Locales() {
		c.Locales = append(c.Locales, region.Choice{ID: l.ID, Name: l.Name})
	}
	return c
}

var (
	reHost  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$`)
	reDigit = regexp.MustCompile(`^[0-9]+$`)
	reLUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`)
	reWUser = regexp.MustCompile(`^[\pL\pN][\pL\pN ._-]{0,19}$`)
	reKey   = regexp.MustCompile(`^[A-Z0-9]{5}(-[A-Z0-9]{5}){4}$`)
)

// Validate fills in the defaults and catches mistakes before the disk is touched.
func (o *Options) Validate(kind string) error {
	for _, p := range []*string{&o.Hostname, &o.User, &o.CIDR, &o.Gateway, &o.DNS, &o.Key, &o.Keyboard, &o.Timezone, &o.Locale} {
		*p = strings.TrimSpace(*p)
	}
	if !o.Clean.valid() {
		return errors.New("this clean-up level does not exist")
	}
	win := kind == "windows"
	max := 63
	if win {
		max = 15
	}
	if !reHost.MatchString(o.Hostname) || len(o.Hostname) > max || (win && reDigit.MatchString(o.Hostname)) {
		if win {
			return errors.New("the computer name can have up to 15 characters: letters, digits and -, but not only digits")
		}
		return errors.New("the computer name can only contain letters, digits and -")
	}
	if win {
		if !reWUser.MatchString(o.User) || strings.HasSuffix(o.User, ".") || strings.HasSuffix(o.User, " ") || strings.EqualFold(o.User, o.Hostname) {
			return errors.New("the user name can have up to 20 characters and must differ from the computer name")
		}
		for _, n := range []string{"guest", "defaultaccount", "system", "wdagutilityaccount", "none"} {
			if strings.EqualFold(o.User, n) {
				return errors.New("this user name is reserved by Windows, choose another one")
			}
		}
		if o.Key = strings.ToUpper(o.Key); o.Key != "" && !reKey.MatchString(o.Key) {
			return errors.New("the product key must look like XXXXX-XXXXX-XXXXX-XXXXX-XXXXX")
		}
		if o.Edition < 1 {
			return errors.New("choose a Windows edition")
		}
		classes := 0
		for _, c := range []string{`[a-z]`, `[A-Z]`, `[0-9]`, `[^A-Za-z0-9]`} {
			if regexp.MustCompile(c).MatchString(o.Password) {
				classes++
			}
		}
		if classes < 3 {
			return errors.New("the Windows password needs at least three of: upper case letter, lower case letter, digit, symbol")
		}
	} else if !reLUser.MatchString(o.User) || strings.Contains(" root daemon bin sys sync games man mail news proxy backup list nobody admin sudo wheel adm ", " "+o.User+" ") {
		return errors.New("the user name must start with a lower case letter and can contain lower case letters, digits, - and _ (root and admin are not allowed)")
	}
	if len(o.Password) < 8 || len(o.Password) > 100 {
		return errors.New("the password needs at least 8 characters")
	}
	for _, r := range o.Password {
		if r < 32 {
			return errors.New("the password cannot contain line breaks or tabs")
		}
	}
	if err := o.region(win); err != nil {
		return err
	}
	if !o.Static {
		o.CIDR, o.Gateway, o.DNS = "", "", ""
		return nil
	}
	pfx, err := netip.ParsePrefix(o.CIDR)
	if err != nil || !pfx.Addr().Is4() {
		return errors.New("write the IP address with its network size, for example 192.168.1.50/24")
	}
	gw, err := netip.ParseAddr(o.Gateway)
	if err != nil || !pfx.Masked().Contains(gw) || gw == pfx.Addr() {
		return errors.New("the gateway must be in the same network as the IP address and differ from it")
	}
	if a, err := netip.ParseAddr(o.DNS); err != nil || !a.Is4() {
		return errors.New("the DNS address is not valid")
	}
	return nil
}

// kb and loc fall back to the defaults, like Validate.
func (o *Options) kb() *region.Keyboard {
	if k, ok := region.FindKeyboard(o.Keyboard); ok {
		return k
	}
	k, _ := region.FindKeyboard("us")
	return k
}

func (o *Options) loc() *region.Locale {
	if l, ok := region.FindLocale(o.Locale); ok {
		return l
	}
	l, _ := region.FindLocale("en_US")
	return l
}

// region checks the keyboard, time zone and locale.
func (o *Options) region(win bool) error {
	if o.Keyboard == "" {
		o.Keyboard = "us"
	}
	if o.Timezone == "" {
		o.Timezone = "UTC"
	}
	if o.Locale == "" {
		o.Locale = "en_US"
	}
	var ok bool
	if o.Timezone, ok = region.Zone(o.Timezone); !ok {
		return errors.New("this time zone is not supported")
	}
	if win && region.WindowsZone(o.Timezone) == "" {
		return errors.New("Windows has no such time zone, choose another city with the same time")
	}
	if _, ok = region.FindKeyboard(o.Keyboard); !ok {
		return errors.New("this keyboard layout is not supported")
	}
	if _, ok = region.FindLocale(o.Locale); !ok {
		return errors.New("this language and region is not supported")
	}
	return nil
}
