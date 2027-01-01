// pvetest is a development tool that only prepares a Proxmox ISO: pvetest iso folder
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"olfe.tr/disksentinel-pro/internal/pve"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	if len(os.Args) != 3 {
		must(errors.New("usage: pvetest iso folder"))
	}
	src, dir := os.Args[1], os.Args[2]
	in, err := os.Open(src)
	must(err)
	for _, n := range []string{"linux26", "initrd.img"} {
		b, err := pve.ReadISOFile(in, "boot/"+n)
		must(err)
		must(os.WriteFile(filepath.Join(dir, n), b, 0o600))
	}
	out, err := os.Create(filepath.Join(dir, "auto.iso"))
	must(err)
	_, err = io.Copy(out, in)
	must(err)
	o := pve.Options{FQDN: "pvetest.example.lan", Password: "test-password-1", Email: "test@example.org", CIDR: "192.168.77.50/24", Gateway: "192.168.77.1", DNS: "1.1.1.1", Locale: "en_US", Keyboard: "us", Timezone: "UTC", FS: "ext4"}
	f, err := o.Files()
	must(err)
	must(pve.AddFiles(out, f))
	must(out.Close())
}
