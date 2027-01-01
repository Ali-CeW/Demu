package osinst

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"olfe.tr/demu/internal/pve"
)

func good() Options {
	return Options{Hostname: "srv1", User: "olfe", Password: "Secret-1234", Static: true, CIDR: "10.0.0.5/24", Gateway: "10.0.0.1", DNS: "1.1.1.1", Keyboard: "tr", Timezone: "Europe/Istanbul", Locale: "tr_TR", Edition: 1}
}

func TestValidate(t *testing.T) {
	for _, k := range []string{"debian", "windows"} {
		if o := good(); o.Validate(k) != nil {
			t.Fatal(k, o.Validate(k))
		}
	}
	bad := map[string]func(*Options){
		"host name injection": func(o *Options) { o.Hostname = "a; rm" },
		"user line break":     func(o *Options) { o.User = "a\nb" },
		"root":                func(o *Options) { o.User = "root" },
		"short password":      func(o *Options) { o.Password = "abc" },
		"password line break": func(o *Options) { o.Password = "Secret\n1234" },
		"ip without mask":     func(o *Options) { o.CIDR = "10.0.0.5" },
		"wrong gateway":       func(o *Options) { o.Gateway = "10.1.0.1" },
		"dns injection":       func(o *Options) { o.DNS = "1.1.1.1\nx" },
		"time zone":           func(o *Options) { o.Timezone = "x y" },
		"keyboard":            func(o *Options) { o.Keyboard = "tr'" },
		"locale":              func(o *Options) { o.Locale = "tr_TR; reboot" },
	}
	for n, f := range bad {
		o := good()
		f(&o)
		if o.Validate("debian") == nil {
			t.Error("accepted:", n)
		}
	}
	for n, f := range map[string]func(*Options){
		"long name":        func(o *Options) { o.Hostname = "abcdefghijklmnop" },
		"only digits":      func(o *Options) { o.Hostname = "1234" },
		"weak password":    func(o *Options) { o.Password = "aaaaaaaaaa" },
		"key":              func(o *Options) { o.Key = "123" },
		"xml":              func(o *Options) { o.User = "<b>" },
		"name equals user": func(o *Options) { o.User = "srv1" },
		"no Windows zone":  func(o *Options) { o.Timezone = "Antarctica/Troll" },
	} {
		o := good()
		f(&o)
		if o.Validate("windows") == nil {
			t.Error("accepted:", n)
		}
	}
}

func TestDefaults(t *testing.T) {
	for _, k := range []string{"debian", "windows"} {
		o := good()
		o.Keyboard, o.Timezone, o.Locale = "", "", ""
		if err := o.Validate(k); err != nil || o.Keyboard != "us" || o.Timezone != "UTC" || o.Locale != "en_US" {
			t.Fatal(k, err, o.Keyboard, o.Timezone, o.Locale)
		}
	}
	o := good()
	if o.Timezone = "Asia/Calcutta"; o.Validate("ubuntu") != nil || o.Timezone != "Asia/Kolkata" {
		t.Fatal("old zone name", o.Timezone)
	}
}

func parse(t *testing.T, x string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(x))
	for {
		if _, err := d.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnattend(t *testing.T) {
	o := good()
	o.Password = `P<a>&"ş1`
	for _, server := range []bool{false, true} {
		x := o.unattend(&Edition{Lang: "tr-TR", Server: server})
		parse(t, x)
		if strings.Contains(x, o.Password) || strings.Contains(x, "AdministratorPassword") != server {
			t.Fatal("wrong password or account")
		}
		for _, s := range []string{"<InputLocale>041f:0000041f</InputLocale>", "<SystemLocale>tr-TR</SystemLocale>", "<UserLocale>tr-TR</UserLocale>"} {
			if !strings.Contains(x, s) {
				t.Error("missing", s)
			}
		}
		// windows.ps1 replaces this exact text if Windows does not know the zone.
		if strings.Count(x, "<TimeZone>Turkey Standard Time</TimeZone>") != 2 {
			t.Error("time zone")
		}
	}
	if b, _ := base64.StdEncoding.DecodeString(secret("ab", "P")); string(b) != "a\x00b\x00P\x00" {
		t.Fatal("password format")
	}
	if f := o.first(); strings.Contains(f, "@CIDR@") || strings.Contains(f, "@RDP@") || !strings.Contains(f, "@FirewallAPI.dll") {
		t.Fatal("first start script")
	}
}

// Every choice offered to the user must give valid answers for every system.
func TestChoices(t *testing.T) {
	c := Choices()
	if len(c.Keyboards) < 31 || len(c.Timezones) < 400 || len(c.Locales) < 100 {
		t.Fatal(len(c.Keyboards), len(c.Timezones), len(c.Locales))
	}
	try := func(f func(*Options)) {
		t.Helper()
		for _, k := range []string{"debian", "ubuntu", "rhel", "windows"} {
			o := good()
			f(&o)
			if k == "windows" && o.Timezone == "Antarctica/Troll" {
				continue
			}
			if err := o.Validate(k); err != nil {
				t.Errorf("%s %s %s %s: %v", k, o.Keyboard, o.Timezone, o.Locale, err)
			}
			if k == "windows" {
				parse(t, o.unattend(&Edition{Lang: "en-US"}))
			}
		}
	}
	for _, k := range c.Keyboards {
		try(func(o *Options) { o.Keyboard = k.ID })
	}
	for _, z := range c.Timezones {
		try(func(o *Options) { o.Timezone = z })
	}
	for _, l := range c.Locales {
		try(func(o *Options) { o.Locale = l.ID })
	}
}

func TestLinuxFiles(t *testing.T) {
	o := good()
	d, err := o.debian()
	if err != nil {
		t.Fatal(err)
	}
	k, err := o.rhel()
	if err != nil {
		t.Fatal(err)
	}
	u, err := o.ubuntu()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{string(d[0].Data), string(d[1].Data), string(k[0].Data), u} {
		if strings.Contains(s, o.Password) {
			t.Fatal("password written in plain text")
		}
	}
	b := cpio([]pve.ExtraFile{{Name: "a.txt", Data: []byte("hello")}})
	if len(b)%4 != 0 || string(b[:6]) != "070701" || !strings.Contains(string(b), "TRAILER!!!") {
		t.Fatal("cpio")
	}
}

// late returns the script that Ubuntu runs at the end of the installation.
func late(t *testing.T, userData string) string {
	t.Helper()
	m := regexp.MustCompile(`echo (\S+) \| base64 -d > /target`).FindStringSubmatch(userData)
	if m == nil {
		t.Fatal("no late script")
	}
	b, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLinuxRegion(t *testing.T) {
	has := func(name, s string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(s, w) {
				t.Errorf("%s: missing %q", name, w)
			}
		}
	}
	files := func(o Options) (seed, script, ks, ud string) {
		t.Helper()
		d, err := o.debian()
		if err != nil {
			t.Fatal(err)
		}
		k, err := o.rhel()
		if err != nil {
			t.Fatal(err)
		}
		if ud, err = o.ubuntu(); err != nil {
			t.Fatal(err)
		}
		return string(d[0].Data), string(d[1].Data), string(k[0].Data), ud
	}

	o := good()
	o.Keyboard, o.Locale = "us", "en_US"
	seed, script, ks, ud := files(o)
	has("debian", seed, "supported-locales multiselect en_US.UTF-8\n", "xkb-keymap select us\n")
	has("rhel", ks, "keyboard --xlayouts=us\n", "%packages --ignoremissing\n", "\nglibc-all-langpacks\n%end", "echo LANG=en_US.UTF-8 > /etc/locale.conf\ndracut")
	has("ubuntu", ud, "locale: en_US.UTF-8\n", "keyboard: {layout: 'us'}\n")
	for _, s := range []string{seed, script, ks, late(t, ud)} {
		if strings.Contains(s, "locale-gen") || strings.Contains(s, "toggle") {
			t.Error("en_US needs no extra steps")
		}
	}

	o.Keyboard, o.Locale = "ru", "ru_RU"
	seed, script, ks, ud = files(o)
	has("debian", seed, "supported-locales multiselect en_US.UTF-8, ru_RU.UTF-8\n", "xkb-keymap select ru\n", "toggle select Alt+Shift\n")
	has("debian script", script, `"ru_RU.UTF-8 UTF-8"`, "update-locale LANG=ru_RU.UTF-8")
	has("rhel", ks, "--xlayouts='us','ru' --switch='grp:alt_shift_toggle'", "%packages --ignoremissing\n", "\nglibc-all-langpacks\n%end", "echo LANG=ru_RU.UTF-8 > /etc/locale.conf\ndracut")
	has("ubuntu", ud, "locale: ru_RU.UTF-8\n", "{layout: 'us,ru', variant: ',', toggle: alt_shift_toggle}")
	has("ubuntu script", late(t, ud), "update-locale LANG=ru_RU.UTF-8")

	o.Keyboard, o.Locale = "no", "hi_IN"
	seed, script, _, ud = files(o)
	has("debian", seed, "multiselect en_US.UTF-8, hi_IN\n")
	has("debian script", script, `"hi_IN UTF-8"`, "LANG=hi_IN.UTF-8")
	has("ubuntu", ud, "{layout: 'no'}")
}

// The installers write these lines and Linux.Install reads them.
func TestMarkers(t *testing.T) {
	o := good()
	d, _ := o.debian()
	k, _ := o.rhel()
	u, _ := o.ubuntu()
	for n, s := range map[string]string{"debian": string(d[0].Data) + string(d[1].Data), "rhel": string(k[0].Data), "ubuntu": u + late(t, u)} {
		for _, m := range []string{"OLFE: Partitioning the disk", "Adding UEFI boot", "OLFE-OK", "OLFE-FAIL"} {
			if !strings.Contains(s, m) {
				t.Errorf("%s: missing marker %q", n, m)
			}
		}
	}
	for _, p := range []string{`WriteLine("A $t")`, `WriteLine("I $t")`, `WriteLine("P $last")`, `WriteLine('U `, `WriteLine('J ' +`, `WriteLine("E $(`} {
		if !strings.Contains(winScript, p) {
			t.Errorf("windows.ps1: missing %s", p)
		}
	}
}

func TestNewer(t *testing.T) {
	for _, c := range [][2]string{{"13.10.0", "13.7.0"}, {"9.3-1", "9.2-2"}, {"26.04.1", "26.04"}} {
		if !newer(c[0], c[1]) || newer(c[1], c[0]) {
			t.Error(c)
		}
	}
}

func TestMirror(t *testing.T) {
	defer func() { _ = SetMirror("") }()
	for _, s := range []string{"http://example.org", "example.org", "https://", "https://u:p@example.org", "https://example.org/?a=1", "https://example.org/#x", "file:///c:/x", "https://exa mple.org"} {
		if SetMirror(s) == nil {
			t.Error("accepted:", s)
		}
	}
	if Mirror() != DefaultMirror {
		t.Error("a rejected address changed the mirror")
	}
	if err := SetMirror(" https://example.org/iso/ "); err != nil || Mirror() != "https://example.org/iso" || debianHost() != "deb.debian.org" {
		t.Error(err, Mirror(), debianHost())
	}
	if r := (&Remote{ID: "/linux/a b.iso"}); r.URL() != "https://example.org/iso/linux/a%20b.iso" {
		t.Error(r.URL())
	}
	if err := SetMirror(""); err != nil || Mirror() != DefaultMirror || debianHost() != "mirror.olfe.tr" {
		t.Error(err, Mirror(), debianHost())
	}
}

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestCatalog(t *testing.T) {
	sum := strings.Repeat("a", 64)
	old := client.Transport
	defer func() { client.Transport = old; _ = SetMirror("") }()
	client.Transport = transport(func(r *http.Request) *http.Response {
		body := `{"entries":[]}`
		if r.URL.Path != "/m/api/list/" {
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://example.org/"}}, Body: http.NoBody, Request: r}
		}
		if r.URL.Query().Get("path") == "/linux/debian/13/netinst" {
			body = `{"entries":[{"name":"debian-13.9.0-amd64-netinst.iso","size":5,"sha256":"` + sum + `"},{"name":"debian-13.10.0-amd64-netinst.iso","size":6,"sha256":"` + sum + `"},{"name":"debian-13.11.0-amd64-netinst.iso","size":7,"sha256":""}]}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	})

	if err := SetMirror("https://example.org/m"); err != nil {
		t.Fatal(err)
	}
	l, err := Catalog(context.Background())
	if err != nil || len(l) != 1 || l[0].Name != "Debian 13.10.0" {
		t.Fatal(l, err)
	}
	// The address stays the one the checksum came from.
	_ = SetMirror("")
	if l[0].URL() != "https://example.org/m/linux/debian/13/netinst/debian-13.10.0-amd64-netinst.iso" {
		t.Error(l[0].URL())
	}
	if _, err := files(context.Background(), "https://example.org", "/x", reNum); err == nil || !strings.Contains(err.Error(), "redirected") {
		t.Error("followed a redirect to http:", err)
	}
}

// Remote access follows the choice of the user on every system.
func TestRemoteAccess(t *testing.T) {
	linux := map[string]struct{ on, off string }{
		"debian": {"multiselect standard, ssh-server\n", "multiselect standard\n"},
		"ubuntu": {"install-server: true", "install-server: false"},
		"rhel":   {"--enabled=sshd,NetworkManager\n", "--disabled=sshd\n"},
	}
	for kind, want := range linux {
		for _, on := range []bool{true, false} {
			o := good()
			o.SSH = on
			text := ""
			switch kind {
			case "debian":
				f, err := o.debian()
				if err != nil {
					t.Fatal(err)
				}
				for _, x := range f {
					text += string(x.Data)
				}
				if strings.Contains(text, "systemctl enable NetworkManager ssh\n") != on {
					t.Error("debian: wrong services")
				}
			case "ubuntu":
				u, err := o.ubuntu()
				if err != nil {
					t.Fatal(err)
				}
				text = u
			case "rhel":
				f, err := o.rhel()
				if err != nil {
					t.Fatal(err)
				}
				text = string(f[0].Data)
			}
			if strings.Contains(text, want.on) != on || strings.Contains(text, want.off) == on {
				t.Errorf("%s: wrong answer with SSH %v", kind, on)
			}
		}
	}
	for _, on := range []bool{true, false} {
		o := good()
		o.RDP = on
		x := o.unattend(&Edition{Lang: "en-US"})
		parse(t, x)
		if strings.Contains(x, "<fDenyTSConnections>false</fDenyTSConnections>") != on || strings.Contains(x, "FirewallGroup") != on || strings.Contains(o.first(), "'1' -eq '1'") != on {
			t.Errorf("windows: wrong answer with Remote Desktop %v", on)
		}
	}
}

func TestISOFiles(t *testing.T) {
	e := &Edition{Name: "Windows 10 Pro", Build: 19041, Update: 3803, Lang: "tr-TR", Edition: "Professional"}
	o := &ISOOptions{Dir: `D:\x`, Levels: []Level{LevelMax, LevelLight, LevelMax}, Names: map[Level]string{LevelLight: "Basit", LevelMax: "../x"}, RDP: true}
	f, err := o.Files(e)
	if err != nil || len(f) != 2 || f[0].Path != `D:\x\Windows_10_Pro_22H2_TR_Debloat_1_Basit.iso` || f[1].Path != `D:\x\Windows_10_Pro_22H2_TR_Debloat_4_Max.iso` {
		t.Errorf("%+v %v", f, err)
	}
	if len(f[0].Label) > 32 || f[0].Label != "W_10_PRO_22H2_TR_BASIT" {
		t.Error(f[0].Label)
	}
	if f[0].Title != "Windows 10 Pro 22H2 - Demu Debloat Basit" {
		t.Error(f[0].Title)
	}
	a := o.answer(e)
	if err := xml.Unmarshal([]byte(a), new(struct{})); err != nil {
		t.Error(err)
	}
	// The ISO must never choose or erase a disk by itself.
	for _, bad := range []string{"DiskConfiguration", "WillWipeDisk", "InstallTo", "Password", "AutoLogon", "LabConfig"} {
		if strings.Contains(a, bad) {
			t.Error("the answer file contains", bad)
		}
	}
	if !strings.Contains(a, "fDenyTSConnections") {
		t.Error("Remote Desktop is missing")
	}
	e.Build, o.RDP = 26100, false
	if a = o.answer(e); !strings.Contains(a, "BypassTPMCheck") || strings.Contains(a, "fDenyTSConnections") {
		t.Error(a)
	}
	if _, err := (&ISOOptions{}).Files(e); err == nil {
		t.Error("accepted without a level")
	}
}

// Nothing that the installation needs may end up in the lists, and the Windows
// script must know what the window promises.
func TestCleanList(t *testing.T) {
	for kind, c := range CleanList() {
		if len(c.Levels) == 0 || len(c.Stays) == 0 {
			t.Error(kind, "is empty")
		}
		seen := map[string]bool{}
		for i, l := range c.Levels {
			if l.Level != Level(i+1) {
				t.Error(kind, "levels are not in order")
			}
			for _, g := range l.Groups {
				for _, x := range g.Items {
					if seen[g.Title+x] {
						t.Error(kind, "has twice:", x)
					}
					seen[g.Title+x] = true
					if g.Title == gPackages && !regexp.MustCompile(`^[A-Za-z0-9._+-]+$`).MatchString(x) {
						t.Error("not a package name:", x)
					}
					if g.Title == gServices && (kind == "windows" || kind == "server") && !strings.Contains(winScript, "'"+x+"'") {
						t.Error("the script does not turn off", x)
					}
				}
			}
		}
	}
	for _, c := range []*CleanInfo{&cleanDebian, &cleanUbuntu, &cleanRHEL} {
		for _, p := range strings.Fields(c.packages(LevelMax)) {
			for _, need := range []string{"openssh", "sudo", "linux-image", "grub", "network-manager", "netplan", "systemd", "initramfs", "dracut", "kernel"} {
				if strings.HasPrefix(p, need) || p == "NetworkManager" || p == "cloud-init" {
					t.Error("must stay:", p)
				}
			}
		}
	}
}

func TestCleanLinux(t *testing.T) {
	for l := LevelNone; l <= LevelMax; l++ {
		o := &Options{Hostname: "h", User: "u1", Password: "Abcd-1234", SSH: true, Clean: l}
		if err := o.Validate("debian"); err != nil {
			t.Fatal(err)
		}
		d, err := o.debian()
		if err != nil {
			t.Fatal(err)
		}
		k, _ := o.rhel()
		u, _ := o.ubuntu()
		m := regexp.MustCompile(`echo (\S+) \| base64 -d > /target`).FindStringSubmatch(u)
		ub, _ := base64.StdEncoding.DecodeString(m[1])
		for name, s := range map[string]string{"debian": string(d[1].Data), "rhel": string(k[0].Data), "ubuntu": string(ub)} {
			if strings.Contains(s, "olfe_clean") != (l > LevelNone) || strings.Contains(s, "%!") {
				t.Error(name, l)
			}
			if strings.Contains(s, "man-db") != (l == LevelMax) {
				t.Error(name, l, "man-db")
			}
		}
	}
}

func TestISOIsClosedByTheLastUser(t *testing.T) {
	old, n := dismount, 0
	dismount = func(string) { n++ }
	defer func() { dismount = old }()
	openISO(`C:\a.iso`)
	isoMounted(`C:\a.iso`)
	openISO(`c:\A.iso`)
	closeISO(`C:\a.iso`)
	if n != 0 {
		t.Fatal("closed while another installation uses it")
	}
	closeISO(`C:\a.iso`)
	openISO(`C:\b.iso`) // was open before the program used it
	closeISO(`C:\b.iso`)
	if n != 1 || len(isoUsed)+len(isoOurs) != 0 {
		t.Fatal(n, isoUsed, isoOurs)
	}
}

func TestDetach(t *testing.T) {
	dir := t.TempDir()
	v := filepath.Join(dir, "win-1", "work.vhdx")
	if err := os.MkdirAll(filepath.Dir(v), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(v, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old, got := dismount, ""
	defer func() { dismount = old }()
	dismount = func(p string) { got += p }
	Detach(dir)
	if got != v {
		t.Errorf("detached %q", got)
	}
}
