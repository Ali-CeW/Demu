//go:build windows

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"olfe.tr/demu/internal/osinst"
)

func table(t *testing.T, name string) map[string]string {
	t.Helper()
	b, err := webFS.ReadFile("web/lang/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return m
}

var (
	reUse  = regexp.MustCompile(`(?:^|[^\w.$])(?:t|K)\(\s*'((?:[^'\\]|\\.)*)'`)
	reHole = regexp.MustCompile(`\{\d\}`)
)

func holes(s string) []string {
	h := reHole.FindAllString(s, -1)
	slices.Sort(h)
	return slices.Compact(h)
}

// Every text of the page must be in en.json, and a translation must keep the placeholders.
func TestTranslations(t *testing.T) {
	en := table(t, "en.json")
	for k, v := range en {
		if k != v {
			t.Errorf("en.json: %q has another text", k)
		}
	}
	js, _ := webFS.ReadDir("web/js")
	for _, f := range js {
		b, _ := webFS.ReadFile("web/js/" + f.Name())
		for _, m := range reUse.FindAllStringSubmatch(string(b), -1) {
			if k := strings.ReplaceAll(m[1], `\'`, `'`); len(regexp.MustCompile(`[A-Za-z]`).FindAllString(k, -1)) > 1 && en[k] == "" {
				t.Errorf("%s: %q is missing in en.json", f.Name(), k)
			}
		}
	}
	list, _ := webFS.ReadFile("web/js/i18n.js")
	files, _ := webFS.ReadDir("web/lang")
	for _, f := range files {
		code := strings.TrimSuffix(f.Name(), ".json")
		if !strings.Contains(string(list), "['"+code+"', '") {
			t.Errorf("%s is not in LANGS of i18n.js", code)
		}
		m := table(t, f.Name())
		for k, v := range m {
			if en[k] == "" {
				t.Errorf("%s: %q is not used", f.Name(), k)
			} else if v == "" || !slices.Equal(holes(k), holes(v)) {
				t.Errorf("%s: %q has other placeholders: %q", f.Name(), k, v)
			}
		}
		if len(m) < len(en) {
			t.Logf("%s: %d of %d texts are translated", f.Name(), len(m), len(en))
		}
	}
	for _, m := range regexp.MustCompile(`\['([a-zA-Z-]+)', '`).FindAllStringSubmatch(strings.SplitN(string(list), "];", 2)[0], -1) {
		if !languages()[m[1]] {
			t.Errorf("%s is offered but has no file", m[1])
		}
	}
}

func TestMatchLanguage(t *testing.T) {
	have := map[string]bool{"de": true, "zh-CN": true, "zh-TW": true, "nb": true}
	for in, want := range map[string]string{"de-AT": "de", "zh-Hans-CN": "zh-CN", "zh-TW": "zh-TW", "zh-Hant-HK": "zh-TW", "nn-NO": "nb", "xx": ""} {
		if got := matchLanguage(in, have); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestSettings(t *testing.T) {
	defer osinst.SetMirror("")
	p := filepath.Join(t.TempDir(), "a", "app.json")
	s := openSettings(p)
	if err := s.pref("form-pve", json.RawMessage(`{"fqdn":"a.b"}`)); err != nil {
		t.Fatal(err)
	}
	if err := s.put(options{Language: "tr", Theme: "dark", Company: "Örnek", Mirror: "https://mirror.example.com"}); err != nil {
		t.Fatal(err)
	}
	o := openSettings(p).get()
	if o.Language != "tr" || o.Company != "Örnek" || !bytes.Contains(o.Prefs["form-pve"], []byte("a.b")) {
		t.Fatalf("not stored: %+v", o)
	}
	for _, bad := range []options{{Language: "../x"}, {Theme: "pink"}, {Mirror: "http://plain.example.com"}, {Logo: "data:text/html;base64,AAAA"}, {Company: strings.Repeat("x", 61)}} {
		if s.put(bad) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	if s.pref("../x", json.RawMessage("1")) == nil {
		t.Error("accepted a bad key")
	}
	if err := s.pref("form-pve", json.RawMessage("null")); err != nil || len(s.get().Prefs) != 0 {
		t.Error("null does not remove")
	}
}

func TestGuard(t *testing.T) {
	a := &app{token: "secret", host: "127.0.0.1:1"}
	h := a.guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	do := func(change func(*http.Request)) int {
		r := httptest.NewRequest("POST", "http://127.0.0.1:1/ops/start", nil)
		r.AddCookie(&http.Cookie{Name: "olfe", Value: "secret"})
		change(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := do(func(*http.Request) {}); c != 204 {
		t.Errorf("own window: %d", c)
	}
	for name, f := range map[string]func(*http.Request){
		"no key":      func(r *http.Request) { r.Header.Del("Cookie") },
		"wrong key":   func(r *http.Request) { r.Header.Set("Cookie", "olfe=x") },
		"other host":  func(r *http.Request) { r.Host = "evil.example" },
		"other site":  func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") },
		"null origin": func(r *http.Request) { r.Header.Set("Origin", "null") },
	} {
		if c := do(f); c != 403 {
			t.Errorf("%s: %d", name, c)
		}
	}
}

func TestUnzip(t *testing.T) {
	pack := func(name string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		w, _ := z.Create(name)
		_, _ = w.Write([]byte("x"))
		z.Close()
		return b.Bytes()
	}
	dir := t.TempDir()
	if err := unzip(pack("a/b.txt"), dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a", "b.txt")); string(b) != "x" {
		t.Error("file is missing")
	}
	if unzip(pack("../b.txt"), dir) == nil {
		t.Error("left the folder")
	}
}

func TestFilesHaveTypes(t *testing.T) {
	for _, f := range []string{"index.html", "app.css", "js/main.js", "lang/en.json", "icon.png", "logo.png", "licences.txt"} {
		w := httptest.NewRecorder()
		serveFile(w, f)
		if w.Code != 200 || w.Header().Get("Content-Type") == "" {
			t.Errorf("%s: %d %q", f, w.Code, w.Header().Get("Content-Type"))
		}
	}
}

func TestPower(t *testing.T) {
	now := time.Now()
	after := func(s int) time.Time { return now.Add(time.Duration(s) * time.Second) }
	var p power
	if p.step(now, false, false) {
		t.Fatal("switches off without being asked")
	}
	p.set(true)
	if p.step(after(1), true, false) || p.step(after(600), true, false) {
		t.Error("switches off during the work")
	}
	if p.step(after(601), false, false) || p.step(after(630), false, false) {
		t.Error("no last minute")
	}
	if p.step(after(640), true, false); p.step(after(662), false, false) {
		t.Error("new work does not start the minute again")
	}
	if p.step(after(721), false, false) || !p.step(after(722), false, false) {
		t.Error("does not switch off after the last minute")
	}
	if p.step(after(900), false, false) {
		t.Error("switches off twice")
	}
	p.set(true)
	p.step(after(1000), false, false)
	p.set(false)
	if p.step(after(1100), false, false) {
		t.Error("cannot be stopped")
	}
	p.set(true)
	p.step(after(1200), true, true)
	if on, _ := p.status(); on || p.step(after(1300), false, false) || p.step(after(1400), false, false) {
		t.Error("switches off although something failed")
	}
}
