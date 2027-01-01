// fetch is a development tool that downloads an ISO: fetch url target [sha256]
package main

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"olfe.tr/disksentinel-pro/internal/fetch"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: fetch url target [sha256]")
		os.Exit(2)
	}
	sum := ""
	if len(os.Args) > 3 {
		sum = os.Args[3]
	}
	var d, t atomic.Int64
	s := time.Now()
	err := fetch.File(context.Background(), os.Args[1], os.Args[2], sum, func(a, _, b int64) { d.Store(a); t.Store(b) })
	fmt.Printf("%s %d/%d %.0f s %.0f MB/s verified=%v error=%v\n", os.Args[2], d.Load(), t.Load(), time.Since(s).Seconds(), float64(d.Load())/1e6/time.Since(s).Seconds(), sum != "", err)
	if err != nil {
		os.Exit(1)
	}
}
