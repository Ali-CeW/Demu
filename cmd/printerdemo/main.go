// Command printerdemo lists label printers in reach. It only looks around: it
// never connects to a printer and never prints.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"olfe.tr/disksentinel-pro/internal/niimbot"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "scan" {
		fmt.Fprintln(os.Stderr, "usage: printerdemo scan")
		os.Exit(2)
	}
	// The settings file is never written, because nothing is changed.
	m, err := niimbot.NewManager(filepath.Join(os.TempDir(), "printerdemo", "printer.json"), "", niimbot.NewBackend())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("searching for 8 seconds")
	res := m.Scan(context.Background(), 8*time.Second)
	for _, d := range res.Devices {
		mark := " "
		if d.Likely {
			mark = "*"
		}
		fmt.Printf("%s %-7s %4d dBm  %-10s %-32s %s\n", mark, d.Kind, d.RSSI, d.Model, d.Name, d.ID)
	}
	for _, w := range res.Warnings {
		fmt.Println("warning:", w)
	}
	fmt.Println(len(res.Devices), "devices")
}
