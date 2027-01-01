// ostest is a development tool that tries a Linux installation on an empty disk
// image. It never opens a physical disk.
//
//	ostest [flags] iso qemu-folder disk.raw work-folder
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"olfe.tr/disksentinel-pro/internal/osinst"
)

func check(err error) {
	if err != nil {
		fmt.Println("ERROR", err)
		os.Exit(1)
	}
}

func main() {
	// Test values only, the image is thrown away.
	o := &osinst.Options{Hostname: "olfetest", User: "tester", Password: "Test-1234"}
	flag.StringVar(&o.Keyboard, "keyboard", "us", "keyboard layout")
	flag.StringVar(&o.Timezone, "timezone", "UTC", "time zone")
	flag.StringVar(&o.Locale, "locale", "en_US", "language and region")
	flag.BoolVar(&o.Static, "static", false, "use the fixed address 192.168.77.50")
	clean := flag.Int("clean", 0, "clean-up level, 0 to 4")
	flag.Parse()
	o.SSH, o.Clean = true, osinst.Level(*clean)
	a := flag.Args()
	if len(a) != 4 {
		fmt.Fprintln(os.Stderr, "usage: ostest [flags] iso qemu-folder disk.raw work-folder")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if strings.HasPrefix(a[2], `\\`) || strings.HasPrefix(a[2], "//") {
		check(fmt.Errorf("%s is not a disk image", a[2]))
	}
	if o.Static {
		o.CIDR, o.Gateway, o.DNS = "192.168.77.50/24", "192.168.77.1", "1.1.1.1"
	}
	im, err := osinst.Identify(a[0])
	check(err)
	fmt.Printf("%+v\n", *im)
	l, err := osinst.PrepareLinux(im, a[3], o)
	check(err)
	s := time.Now()
	lg, err := os.Create(a[2] + ".log")
	check(err)
	err = l.Install(context.Background(), a[1], "file="+a[2], 512, func(*os.Process) {},
		func(p string) { fmt.Printf("%4.0f s  %s\n", time.Since(s).Seconds(), p) }, func(t string) { fmt.Fprintln(lg, t) })
	l.Remove()
	lg.Close()
	fmt.Printf("RESULT %s %.0f s error=%v\n", im.Name, time.Since(s).Seconds(), err)
	if err != nil {
		os.Exit(1)
	}
}
