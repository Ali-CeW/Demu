package pve

import (
	"regexp"
	"strings"
	"testing"

	"olfe.tr/disksentinel-pro/internal/osinst/region"
)

func TestSHA512Crypt(t *testing.T) {
	// The expected values come from "openssl passwd -6".
	for _, c := range [][3]string{
		{"Hello world!", "saltstring", "$6$saltstring$svn8UoSVapNtMuq1ukKS4tPQd8iKwSMHWjl/O817G3uBnIFNjnQJuesI68u4OTLiBFdcbYEdFCoEOfaS35inz1"},
		{"Uzun-Parola-ĞÜŞİÖÇ-1234567890-1234567890-1234567890-1234567890-abcdefgh", "aB3./xYz01234567", "$6$aB3./xYz01234567$fi5ucs2Og5Jrq.T/ld5eEfBIW3YkJfDZeQLC3x4Y/BFy.s/Bn90LHtZFD8NVI7gt/7hdDZiLtOhUH1lRolP/01"},
	} {
		if g := sha512Crypt(c[0], c[1], 5000, false); g != c[2] {
			t.Errorf("got %s want %s", g, c[2])
		}
	}
}

func good() Options {
	return Options{FQDN: "pve1.example.lan", Password: "test-password-1", Email: "a@example.org", CIDR: "192.168.1.50/24", Gateway: "192.168.1.1", DNS: "1.1.1.1", Country: "tr", Keyboard: "tr", Timezone: "Europe/Istanbul", FS: "ext4"}
}

func TestValidate(t *testing.T) {
	ok := good()
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, f := range map[string]func(*Options){
		"fqdn": func(o *Options) { o.FQDN = "pve" }, "pw": func(o *Options) { o.Password = "short" },
		"mail": func(o *Options) { o.Email = "x" }, "cidr": func(o *Options) { o.CIDR = "192.168.1.50" },
		"gw": func(o *Options) { o.Gateway = "10.0.0.1" }, "kb": func(o *Options) { o.Keyboard = "xx" },
		"inject": func(o *Options) { o.Timezone = "a\"\nb" }, "fs": func(o *Options) { o.FS = "ntfs" },
		"country": func(o *Options) { o.Country = "t\"" }, "locale": func(o *Options) { o.Locale = "xx_XX" },
		"fixed zone": func(o *Options) { o.Timezone = "Etc/GMT+5" }, "two keyboards": func(o *Options) { o.Keyboard = "de dk" },
	} {
		o := good()
		f(&o)
		if o.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestRegion(t *testing.T) {
	o := good()
	o.Country, o.Keyboard, o.Timezone = "", "", ""
	if err := o.Validate(); err != nil || o.Country != "us" || o.Keyboard != "en-us" || o.Timezone != "UTC" {
		t.Error("defaults", err, o.Country, o.Keyboard, o.Timezone)
	}
	o = good()
	o.Country, o.Locale, o.Keyboard, o.Timezone = "", "pt_BR", "br", "America/Buenos_Aires"
	if err := o.Validate(); err != nil || o.Country != "br" || o.Keyboard != "pt-br" || o.Timezone != "America/Argentina/Buenos_Aires" {
		t.Error("mapping", err, o.Country, o.Keyboard, o.Timezone)
	}
	// A job validates its options more than once.
	if err := o.Validate(); err != nil || o.Keyboard != "pt-br" {
		t.Error("second validation", err, o.Keyboard)
	}
	for _, k := range region.Keyboards() {
		o := good()
		o.Keyboard = k.ID
		err := o.Validate()
		if (err == nil) != (k.Proxmox != "") {
			t.Errorf("%s: %v", k.ID, err)
		}
		if k.Proxmox == "" && !strings.Contains(err.Error(), k.Name) {
			t.Errorf("%s: the message does not name the layout: %v", k.ID, err)
		}
	}
	for _, l := range region.Locales() {
		o := good()
		o.Country, o.Locale = "", l.ID
		if err := o.Validate(); err != nil {
			t.Error(l.ID, err)
		}
	}
}

func TestFiles(t *testing.T) {
	o := good()
	f, err := o.Files()
	if err != nil || len(f) != 3 {
		t.Fatal(err)
	}
	a := string(f[1].Data)
	for _, s := range []string{"keyboard = \"tr\"", "country = \"tr\"", "timezone = \"Europe/Istanbul\"", "root-password-hashed"} {
		if !strings.Contains(a, s) {
			t.Error("missing", s)
		}
	}
	if strings.Contains(a, o.Password) {
		t.Error("password written in plain text")
	}
}

// The installer must not copy the serial console to the installed system. This
// repeats what its parse_kernel_cmdline does.
func TestKernelLine(t *testing.T) {
	for _, fs := range []string{"ext4", "xfs"} {
		line := kernelLine(fs)
		if !strings.Contains(line, " console=ttyS0,115200") {
			t.Fatal("no console for the log")
		}
		m := regexp.MustCompile(`(?i)\b(ext4|xfs)\s?`).FindStringSubmatchIndex(line)
		if got := line[m[2]:m[3]]; got != fs {
			t.Errorf("file system %s, want %s", got, fs)
		}
		line = line[:m[0]] + line[m[1]:]
		for _, x := range strings.Fields(line) {
			if !regexp.MustCompile(`^(BOOT_IMAGE|root|ramdisk_size|splash|vga)=\S+$|^(ro|rw|quiet)$|^(prox(debug|tui|auto)|proxmox-\S+)$`).MatchString(x) {
				t.Errorf("%s would be copied to the installed system", x)
			}
		}
	}
}
