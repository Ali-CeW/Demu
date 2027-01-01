package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// qemu.zip is made by tools/pack, see docs/BUILD.md.
//
//go:embed assets/qemu.zip
var qemuZip []byte

//go:embed web
var webFS embed.FS

func unzip(b []byte, dir string) error {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	for _, f := range z.File {
		if !filepath.IsLocal(f.Name) {
			return errors.New("the package is damaged")
		}
		p := filepath.Join(dir, f.Name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := unzipFile(f, p); err != nil {
			return err
		}
	}
	return nil
}

func unzipFile(f *zip.File, p string) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(p)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if e := w.Close(); err == nil {
		err = e
	}
	return err
}
