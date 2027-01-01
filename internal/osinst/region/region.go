// Package region holds the keyboard layouts, time zones and locales that the
// installers accept, and translates them for every supported system.
package region

import (
	"sort"
	"strings"
)

// Choice is one entry of a list shown to the user.
type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Keyboard is a layout and its name in every installer.
type Keyboard struct {
	ID      string
	Name    string
	Debian  string // keyboard-configuration/xkb-keymap
	XKB     string // layout for Ubuntu and the RHEL family
	Windows string // InputLocale
	Proxmox string // empty: the Proxmox installer has no such layout

	// Latin is false for layouts without Latin letters. Those are installed
	// next to the US layout, so that user names and passwords can be typed.
	Latin bool
}

const usInput = "0409:00000409"

// Windows values: Microsoft, "Default input profiles (input locales) in Windows".
var keyboards = []Keyboard{
	{"us", "English (US)", "us", "us", usInput, "en-us", true},
	{"gb", "English (UK)", "gb", "gb", "0809:00000809", "en-gb", true},
	{"ara", "Arabic", "ara", "ara", "0401:00000401", "", false},
	{"be", "Belgian", "be", "be", "080c:0000080c", "fr-be", true},
	{"br", "Portuguese (Brazil)", "br", "br", "0416:00000416", "pt-br", true},
	{"hr", "Croatian", "hr", "hr", "041a:0000041a", "", true},
	{"cz", "Czech", "cz", "cz", "0405:00000405", "", true},
	{"dk", "Danish", "dk", "dk", "0406:00000406", "dk", true},
	{"nl", "Dutch", "nl", "nl", "0413:00000413", "nl", true},
	{"fi", "Finnish", "fi", "fi", "040b:0000040b", "fi", true},
	{"fr", "French", "fr(latin9)", "fr", "040c:0000040c", "fr", true},
	{"de", "German", "de", "de", "0407:00000407", "de", true},
	{"gr", "Greek", "gr", "gr", "0408:00000408", "", false},
	{"il", "Hebrew", "il", "il", "040d:0002040d", "", false},
	{"hu", "Hungarian", "hu", "hu", "040e:0000040e", "hu", true},
	{"it", "Italian", "it", "it", "0410:00000410", "it", true},
	{"jp", "Japanese", "jp", "jp", "0411:{03B5835F-F03C-411B-9CE2-AA23E1171E36}{A76C93D9-5523-4E90-AAFA-4DB112F9AC76}", "jp", true},
	{"kr", "Korean", "kr(kr104)", "kr", "0412:{A028AE76-01B1-46C2-99C4-ACD9858AE02F}{B5FE1F02-D5F2-4445-9C03-C568F23C99A1}", "", true},
	{"no", "Norwegian", "no", "no", "0414:00000414", "no", true},
	{"pl", "Polish", "pl", "pl", "0415:00000415", "pl", true},
	{"pt", "Portuguese (Portugal)", "pt", "pt", "0816:00000816", "pt", true},
	{"ro", "Romanian", "ro", "ro", "0418:00010418", "", true},
	{"ru", "Russian", "ru", "ru", "0419:00000419", "", false},
	{"sk", "Slovak", "sk", "sk", "041b:0000041b", "", true},
	{"si", "Slovenian", "si", "si", "0424:00000424", "si", true},
	{"es", "Spanish (Spain)", "es", "es", "0c0a:0000040a", "es", true},
	{"latam", "Spanish (Latin America)", "latam", "latam", "080a:0000080a", "", true},
	{"se", "Swedish", "se", "se", "041d:0000041d", "se", true},
	{"ch", "Swiss German", "ch", "ch", "0807:00000807", "de-ch", true},
	{"tr", "Turkish (Q)", "tr", "tr", "041f:0000041f", "tr", true},
	{"ua", "Ukrainian", "ua", "ua", "0422:00020422", "", false},
}

// FindKeyboard returns the layout with the given ID.
func FindKeyboard(id string) (*Keyboard, bool) {
	for i := range keyboards {
		if keyboards[i].ID == id {
			return &keyboards[i], true
		}
	}
	return nil, false
}

// Keyboards lists the layouts.
func Keyboards() []Keyboard { return append([]Keyboard(nil), keyboards...) }

// Input is the Windows InputLocale value. US comes first for layouts without
// Latin letters, because Windows uses the first one on the sign-in screen.
func (k *Keyboard) Input() string {
	if k.Latin {
		return k.Windows
	}
	return usInput + ";" + k.Windows
}

// Zone returns the current name of a time zone; old names are accepted.
func Zone(name string) (string, bool) {
	if n, ok := aliases[name]; ok {
		name = n
	}
	_, a := zones[name]
	_, b := fixedZones[name]
	return name, a || b
}

// InZoneTab reports whether the zone is UTC or belongs to a country. The
// Proxmox installer accepts only those.
func InZoneTab(name string) bool { _, ok := zones[name]; return ok }

// WindowsZone returns the Windows name of a zone, or "" if there is none.
func WindowsZone(name string) string {
	if w := zones[name]; w != "" {
		return w
	}
	return fixedZones[name]
}

// Zones lists the time zones, UTC first.
func Zones() []string {
	l := make([]string, 0, len(zones))
	for z := range zones {
		if z != "UTC" {
			l = append(l, z)
		}
	}
	sort.Strings(l)
	return append([]string{"UTC"}, l...)
}

// Locale is a language and country, which set the formats and the default
// language of Linux programs and the region of Windows.
type Locale struct {
	ID      string // glibc name without the character set
	Name    string // in its own language
	Windows string // UserLocale

	bare   bool // glibc lists it without ".UTF-8"
	noANSI bool // has no code page, so it cannot be the Windows system locale
}

// FindLocale returns the locale with the given ID.
func FindLocale(id string) (*Locale, bool) {
	i := sort.Search(len(locales), func(i int) bool { return locales[i].ID >= id })
	if i == len(locales) || locales[i].ID != id {
		return nil, false
	}
	return &locales[i], true
}

// Locales lists the locales.
func Locales() []Locale { return append([]Locale(nil), locales...) }

// Lang is the value of the LANG variable.
func (l *Locale) Lang() string { return l.ID + ".UTF-8" }

// Gen is the line of /etc/locale.gen.
func (l *Locale) Gen() string {
	if l.bare {
		return l.ID + " UTF-8"
	}
	return l.Lang() + " UTF-8"
}

// System is the Windows SystemLocale, used by programs without Unicode.
func (l *Locale) System() string {
	if l.noANSI {
		return "en-US"
	}
	return l.Windows
}

// Country is the lower case ISO 3166 code.
func (l *Locale) Country() string {
	_, c, _ := strings.Cut(l.ID, "_")
	return strings.ToLower(c)
}
