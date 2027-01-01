package region

import (
	"regexp"
	"sort"
	"testing"
	"time"
	_ "time/tzdata"
)

func TestKeyboards(t *testing.T) {
	input := regexp.MustCompile(`^[0-9a-f]{4}:([0-9a-f]{8}|(\{[0-9A-F]{8}(-[0-9A-F]{4}){3}-[0-9A-F]{12}\}){2})$`)
	seen := map[string]bool{}
	for _, k := range Keyboards() {
		if seen[k.ID] || k.Name == "" || k.Debian == "" || k.XKB == "" || !input.MatchString(k.Windows) {
			t.Errorf("bad entry: %+v", k)
		}
		seen[k.ID] = true
	}
	for _, id := range []string{"us", "gb", "de", "fr", "es", "latam", "it", "pt", "br", "tr", "nl", "be", "ch", "se", "no", "dk", "fi", "pl", "cz", "sk", "hu", "ro", "hr", "si", "gr", "ru", "ua", "il", "ara", "jp", "kr"} {
		if _, ok := FindKeyboard(id); !ok {
			t.Error("missing", id)
		}
	}
	if k, _ := FindKeyboard("ru"); k.Input() != "0409:00000409;0419:00000419" {
		t.Error("a layout without Latin letters needs the US layout first")
	}
}

func TestZones(t *testing.T) {
	l := Zones()
	if l[0] != "UTC" || len(l) < 400 {
		t.Fatal("zone list", len(l))
	}
	for _, z := range l {
		if WindowsZone(z) == "" && z != "Antarctica/Troll" {
			t.Error("no Windows zone:", z)
		}
		if _, err := time.LoadLocation(z); err != nil {
			t.Error(err)
		}
	}
	for z, w := range map[string]string{"Europe/Istanbul": "Turkey Standard Time", "Europe/Berlin": "W. Europe Standard Time", "UTC": "UTC", "Asia/Kolkata": "India Standard Time", "America/New_York": "Eastern Standard Time", "Etc/GMT+5": "SA Pacific Standard Time"} {
		if g := WindowsZone(z); g != w {
			t.Errorf("%s: got %q want %q", z, g, w)
		}
	}
	for old, now := range map[string]string{"Asia/Calcutta": "Asia/Kolkata", "US/Eastern": "America/New_York", "Turkey": "Europe/Istanbul", "GMT": "UTC"} {
		if g, ok := Zone(old); !ok || g != now {
			t.Errorf("%s: got %q want %q", old, g, now)
		}
	}
	for old, now := range aliases {
		if _, ok := Zone(now); !ok {
			t.Errorf("%s points to unknown zone %s", old, now)
		}
	}
	if _, ok := Zone("Mars/Base"); ok || InZoneTab("Etc/GMT+5") {
		t.Error("accepted an unknown zone")
	}
}

func TestLocales(t *testing.T) {
	id, win := regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}$`), regexp.MustCompile(`^[a-z]{2,3}(-[A-Z][a-z]{3})?-[A-Z]{2}$`)
	l := Locales()
	if !sort.SliceIsSorted(l, func(i, j int) bool { return l[i].ID < l[j].ID }) {
		t.Error("locales are not sorted")
	}
	for _, x := range l {
		if f, ok := FindLocale(x.ID); !ok || f.ID != x.ID || x.Name == "" || !id.MatchString(x.ID) || !win.MatchString(x.Windows) || len(x.Country()) != 2 {
			t.Errorf("bad entry: %+v", x)
		}
	}
	h, _ := FindLocale("hi_IN")
	d, _ := FindLocale("de_DE")
	if h.Gen() != "hi_IN UTF-8" || h.Lang() != "hi_IN.UTF-8" || h.System() != "en-US" || d.Gen() != "de_DE.UTF-8 UTF-8" || d.System() != "de-DE" || d.Country() != "de" {
		t.Error("locale values")
	}
	if _, ok := FindLocale("xx_XX"); ok {
		t.Error("accepted an unknown locale")
	}
}
