// Package osinst installs Linux and Windows on a disk without asking questions.
package osinst

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"olfe.tr/disksentinel-pro/internal/pve"
)

// Image is a recognised installation ISO.
type Image struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // pve, debian, ubuntu, rhel, windows
	Name string `json:"name"`
	Size int64  `json:"size"`

	volume string // ISO label that the RHEL family installer looks for
}

var reDebian = regexp.MustCompile(`^Debian GNU/Linux (\d+)\S* .*amd64 (NETINST|DVD|BD|CD)`)
var reUbuntu = regexp.MustCompile(`^Ubuntu-Server (\d+)\.(\S+).*amd64`)

// Identify checks that the ISO holds a system that can be installed unattended.
func Identify(path string) (*Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open the ISO: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	im := &Image{Path: path, Size: st.Size()}
	head := make([]byte, 64*2048)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, errors.New("the file is not an ISO image")
	}
	pvd := head[16*2048:]
	if string(pvd[1:6]) != "CD001" {
		return nil, errors.New("the file is not an ISO image")
	}
	im.volume = strings.TrimSpace(string(pvd[40:72]))
	if _, err := pve.ReadISOFile(f, ".cd-info"); err == nil {
		i, err := pve.CheckISO(path)
		if err != nil {
			return nil, err
		}
		im.Kind, im.Name = "pve", "Proxmox VE "+i.Release
		return im, nil
	}
	if b, err := pve.ReadISOFile(f, ".disk/info"); err == nil {
		s := strings.TrimSpace(string(b))
		if m := reDebian.FindStringSubmatch(s); m != nil {
			if m[1] != "12" && m[1] != "13" {
				return nil, errors.New("unattended installation supports Debian 12 and 13")
			}
			im.Kind, im.Name = "debian", strings.TrimSpace(strings.SplitN(s, " \"", 2)[0])
			return im, nil
		}
		if m := reUbuntu.FindStringSubmatch(s); m != nil {
			if m[1] < "22" {
				return nil, errors.New("unattended installation supports Ubuntu Server 22.04 and later")
			}
			im.Kind, im.Name = "ubuntu", "Ubuntu Server "+m[1]+"."+strings.TrimSuffix(m[2], ",")
			return im, nil
		}
		return nil, fmt.Errorf("%s cannot be installed unattended; use a Debian netinst/DVD or an Ubuntu Server ISO", s)
	}
	if b, err := pve.ReadISOFile(f, ".treeinfo"); err == nil {
		get := func(k string) string {
			for _, l := range strings.Split(string(b), "\n") {
				if a, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(a) == k {
					return strings.TrimSpace(v)
				}
			}
			return ""
		}
		fam, ver := get("family"), get("version")
		maj, _, _ := strings.Cut(ver, ".")
		ok := false
		for _, n := range []string{"AlmaLinux", "Rocky Linux", "CentOS Stream", "Red Hat Enterprise Linux", "Oracle Linux"} {
			ok = ok || strings.HasPrefix(fam, n)
		}
		if !ok || get("arch") != "x86_64" || (maj != "9" && maj != "10") {
			return nil, fmt.Errorf("%s %s cannot be installed unattended; use AlmaLinux, Rocky Linux or CentOS Stream 9/10 (x86_64)", fam, ver)
		}
		// The small boot-only ISO has no packages.
		if _, err := pve.ReadISOFile(f, "BaseOS/repodata/repomd.xml"); err != nil {
			if _, err := pve.ReadISOFile(f, "Minimal/repodata/repomd.xml"); err != nil {
				return nil, errors.New("this ISO has no packages; use the \"minimal\" or \"dvd\" ISO")
			}
		}
		im.Kind, im.Name = "rhel", fam+" "+ver
		return im, nil
	}
	if bytes.Contains(head[16*2048:], []byte("NSR0")) { // UDF: may be a Windows ISO, its editions are read later
		im.Kind, im.Name = "windows", "Windows ("+im.volume+")"
		return im, nil
	}
	return nil, errors.New("this ISO was not recognised; unattended installation is not supported")
}
