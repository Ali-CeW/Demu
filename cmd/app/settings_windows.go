package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"olfe.tr/disksentinel-pro/internal/osinst"
)

// options are the choices of the user. Prefs holds small things the page remembers,
// such as the last form values; passwords are never part of it.
type options struct {
	Language string                     `json:"language"`
	Theme    string                     `json:"theme"` // "", light, dark
	Mirror   string                     `json:"mirror"`
	Company  string                     `json:"company"`
	Logo     string                     `json:"logo"` // data URL, empty for the built-in logo
	Prefs    map[string]json.RawMessage `json:"prefs"`
	Version  string                     `json:"version"`
}

type settings struct {
	path string
	mu   sync.Mutex
	o    options
}

func openSettings(path string) *settings {
	s := &settings{path: path}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &s.o)
	}
	if osinst.SetMirror(s.o.Mirror) != nil {
		s.o.Mirror = ""
	}
	return s
}

func (s *settings) get() options {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.o
	o.Prefs = maps.Clone(o.Prefs)
	if o.Prefs == nil {
		o.Prefs = map[string]json.RawMessage{}
	}
	o.Version = version
	return o
}

const maxLogo = 700 << 10

func (s *settings) put(o options) error {
	if o.Language != "" && !languages()[o.Language] {
		return errors.New("this language is not available")
	}
	if o.Theme != "" && o.Theme != "light" && o.Theme != "dark" {
		return errors.New("this appearance is not available")
	}
	if len([]rune(o.Company)) > 60 {
		return errors.New("the company name is too long")
	}
	if o.Logo != "" {
		b, ok := strings.CutPrefix(o.Logo, "data:image/png;base64,")
		if !ok {
			b, ok = strings.CutPrefix(o.Logo, "data:image/jpeg;base64,")
		}
		if _, err := base64.StdEncoding.DecodeString(b); !ok || err != nil || len(o.Logo) > maxLogo {
			return errors.New("the logo must be a small PNG or JPEG picture")
		}
	}
	if err := osinst.SetMirror(o.Mirror); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o.Prefs, o.Version = s.o.Prefs, ""
	s.o = o
	return s.save()
}

var rePref = regexp.MustCompile(`^[a-z-]{1,30}$`)

func (s *settings) pref(key string, v json.RawMessage) error {
	if !rePref.MatchString(key) || len(v) > 2<<20 {
		return errors.New("invalid request")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.o.Prefs == nil {
		s.o.Prefs = map[string]json.RawMessage{}
	}
	if len(v) == 0 || string(v) == "null" {
		delete(s.o.Prefs, key)
	} else {
		s.o.Prefs[key] = v
	}
	return s.save()
}

func (s *settings) save() error {
	if err := writeJSONFile(s.path, s.o); err != nil {
		return fmt.Errorf("cannot save the settings: %w", err)
	}
	return nil
}

// writeJSONFile replaces a file in one step, so that it is never half written.
func writeJSONFile(name string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	tmp := name + ".new"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, name)
}

func systemLight() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err != nil || v != 0
}

/* ---- translation of the few texts that are shown outside the page ---- */

func languages() map[string]bool {
	out := map[string]bool{"en": true}
	es, _ := webFS.ReadDir("web/lang")
	for _, e := range es {
		out[strings.TrimSuffix(e.Name(), ".json")] = true
	}
	return out
}

var (
	langMu    sync.RWMutex
	langTable map[string]string
)

func setLanguage(code string) {
	if code == "" {
		code = systemLanguage()
	}
	var t map[string]string
	if b, err := webFS.ReadFile(path.Join("web/lang", code+".json")); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	langMu.Lock()
	langTable = t
	langMu.Unlock()
}

func systemLanguage() string {
	have := languages()
	l, _ := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	for _, x := range l {
		if c := matchLanguage(x, have); c != "" {
			return c
		}
	}
	return "en"
}

// matchLanguage follows the same rules as detect() in i18n.js.
func matchLanguage(name string, have map[string]bool) string {
	name = strings.ToLower(name)
	base, _, _ := strings.Cut(name, "-")
	switch base {
	case "zh":
		base = "zh-CN"
		for _, t := range []string{"tw", "hk", "mo", "hant"} {
			if strings.Contains(name, t) {
				base = "zh-TW"
			}
		}
	case "no", "nn":
		base = "nb"
	}
	if have[base] {
		return base
	}
	return ""
}

func tr(s string) string {
	langMu.RLock()
	defer langMu.RUnlock()
	if t := langTable[s]; t != "" {
		return t
	}
	return s
}

// trError translates the parts of a wrapped error that are known.
func trError(err error) string {
	p := strings.Split(err.Error(), ": ")
	for i := range p {
		p[i] = tr(p[i])
	}
	s := strings.Join(p, ": ")
	if r := []rune(s); len(r) > 0 {
		s = strings.ToUpper(string(r[0])) + string(r[1:])
	}
	return s
}
