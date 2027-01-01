package niimbot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"olfe.tr/disksentinel-pro/internal/printers"
)

// Limits for settings and jobs.
const (
	minLabelMm = 5
	maxLabelMm = 300
	maxCopies  = 100
	maxManual  = 50
)

// Manual is a printer the user entered by hand.
type Manual struct {
	printers.Device
	Address  string `json:"address"`
	Language string `json:"language"`
}

// Settings is the stored printer choice and the defaults for new jobs.
type Settings struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Density       int      `json:"density"`
	LabelType     int      `json:"labelType"`
	Copies        int      `json:"copies"`
	LabelWidthMm  float64  `json:"labelWidthMm"`
	LabelHeightMm float64  `json:"labelHeightMm"`
	TemplateID    string   `json:"templateId"`
	OffsetXMm     float64  `json:"offsetXMm"`
	OffsetYMm     float64  `json:"offsetYMm"`
	Rotate        int      `json:"rotate"`
	Manual        []Manual `json:"manual"`
}

func defaultSettings() Settings {
	return Settings{Density: 3, LabelType: 1, Copies: 1, LabelWidthMm: 50, LabelHeightMm: 30, Manual: []Manual{}}
}

func checkSize(w, h float64) error {
	if !(w >= minLabelMm && w <= maxLabelMm && h >= minLabelMm && h <= maxLabelMm) {
		return fmt.Errorf("the label size must be between %d and %d mm", minLabelMm, maxLabelMm)
	}
	return nil
}

// checkOptions validates what settings and jobs have in common.
func checkOptions(copies, density, labelType, rotate int, dx, dy float64) error {
	switch {
	case copies < 1 || copies > maxCopies:
		return fmt.Errorf("the number of copies must be between %d and %d", 1, maxCopies)
	case density < 1 || density > 20:
		return fmt.Errorf("the density must be between %d and %d", 1, 20)
	case labelType < 1 || labelType > 11:
		return errors.New("unknown label type")
	case rotate != 0 && rotate != 90 && rotate != 180 && rotate != 270:
		return errors.New("the rotation must be 0, 90, 180 or 270")
	case !(dx >= -50 && dx <= 50 && dy >= -50 && dy <= 50):
		return fmt.Errorf("the offset must be between %d and %d mm", -50, 50)
	}
	return nil
}

func (s Settings) check() error {
	if len(s.ID) > 500 || len(s.Name) > 500 || len(s.TemplateID) > 100 {
		return errors.New("a value is too long")
	}
	if err := checkSize(s.LabelWidthMm, s.LabelHeightMm); err != nil {
		return err
	}
	return checkOptions(s.Copies, s.Density, s.LabelType, s.Rotate, s.OffsetXMm, s.OffsetYMm)
}

// loadSettings reads the file. Without one it takes over the printer section of
// the old program. A damaged file is set aside, not overwritten.
func loadSettings(path, oldConfig string) (Settings, error) {
	s := defaultSettings()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		importOld(&s, oldConfig)
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("could not read the printer settings: %w", err)
	}
	if json.Unmarshal(b, &s) != nil || s.check() != nil {
		_ = os.Rename(path, path+".damaged")
		return defaultSettings(), nil
	}
	if s.Manual == nil {
		s.Manual = []Manual{}
	}
	return s, nil
}

// importOld copies the values that are present and valid, one by one.
func importOld(s *Settings, path string) {
	if path == "" {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var old struct {
		Printer struct {
			Port          string  `json:"port"`
			Density       int     `json:"density"`
			LabelType     int     `json:"labelType"`
			Copies        int     `json:"copies"`
			LabelWidthMm  float64 `json:"labelWidthMm"`
			LabelHeightMm float64 `json:"labelHeightMm"`
		} `json:"printer"`
	}
	if json.Unmarshal(b, &old) != nil {
		return
	}
	p := old.Printer
	try := func(change func(*Settings)) {
		n := *s
		if change(&n); n.check() == nil {
			*s = n
		}
	}
	try(func(n *Settings) { n.Density = p.Density })
	try(func(n *Settings) { n.LabelType = p.LabelType })
	try(func(n *Settings) { n.Copies = p.Copies })
	try(func(n *Settings) { n.LabelWidthMm, n.LabelHeightMm = p.LabelWidthMm, p.LabelHeightMm })
	if portName.MatchString(p.Port) {
		s.ID, s.Name = serialPrefix+p.Port, p.Port
	}
}

func (s Settings) save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err == nil {
		err = writeFile(path, b)
	}
	if err != nil {
		return fmt.Errorf("could not save the printer settings: %w", err)
	}
	return nil
}

// writeFile replaces a file in one step, so a crash leaves the old or the new one.
func writeFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
