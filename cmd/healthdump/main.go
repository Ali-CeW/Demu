// Command healthdump prints the health engine output as JSON, for comparing
// versions. Usage: healthdump [-config path] [-visible] [-indent]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"olfe.tr/disksentinel-pro/internal/health"
)

func main() {
	config := flag.String("config", "", "config file, empty for the default one")
	visible := flag.Bool("visible", false, "leave out hidden disks")
	indent := flag.Bool("indent", false, "indent the JSON")
	flag.Parse()
	s, err := health.New(*config)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if *indent {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(s.Snapshot(context.Background(), !*visible, true)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
