// pack zips the part of QEMU that the installations need: the emulator, the DLLs
// it loads, its firmware and the licences. scripts/build.ps1 runs it.
//
//	pack qemu-folder cmd/app/assets/qemu.zip
package main

import (
	"archive/zip"
	"compress/flate"
	"debug/pe"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: pack qemu-folder target.zip")
		os.Exit(2)
	}
	src, dst := os.Args[1], os.Args[2]
	files := []string{}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(n string) {
		if seen[strings.ToLower(n)] {
			return
		}
		f, err := pe.Open(filepath.Join(src, n))
		if err != nil {
			return // part of Windows
		}
		defer f.Close()
		seen[strings.ToLower(n)] = true
		files = append(files, n)
		l, err := f.ImportedLibraries()
		if err != nil {
			panic(err)
		}
		if s, err := f.ImportedSymbols(); err == nil {
			for _, x := range s {
				if _, d, ok := strings.Cut(x, ":"); ok {
					l = append(l, d)
				}
			}
		}
		for _, d := range l {
			walk(d)
		}
	}
	walk("qemu-system-x86_64.exe")
	walk("SDL3.dll") // SDL2.dll loads this itself at the start
	for _, n := range []string{"bios-256k.bin", "kvmvapic.bin", "linuxboot_dma.bin", "vgabios-stdvga.bin"} {
		files = append(files, "share/"+n)
	}
	files = append(files, "COPYING", "COPYING.LIB")
	o, err := os.Create(dst)
	if err != nil {
		panic(err)
	}
	z := zip.NewWriter(o)
	z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, 9) })
	var total int64
	for _, n := range files {
		b, err := os.ReadFile(filepath.Join(src, n))
		if err != nil {
			panic(err)
		}
		total += int64(len(b))
		w, err := z.Create(filepath.ToSlash(n))
		if err != nil {
			panic(err)
		}
		if _, err := w.Write(b); err != nil {
			panic(err)
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	st, _ := o.Stat()
	if err := o.Close(); err != nil {
		panic(err)
	}
	fmt.Printf("%d files, %d MB -> %d MB\n", len(files), total>>20, st.Size()>>20)
}
