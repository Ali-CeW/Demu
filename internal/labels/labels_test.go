package labels

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func picture(t *testing.T, kind string) string {
	t.Helper()
	var b bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 9, 7))
	var err error
	if kind == "png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return "data:image/" + kind + ";base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func call(t *testing.T, s *Store, method, path, body string, v any) int {
	t.Helper()
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("%s %s: %v in %q", method, path, err, w.Body)
	}
	return w.Code
}

func TestStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if c := call(t, s, "GET", "/api/templates", "", &list); c != 200 || list == nil || len(list) != 0 {
		t.Errorf("empty list: %d %v", c, list)
	}
	body := `{"id":"","name":"  Disk etiketi ğüşİ 硬盘 ","widthMm":50,"heightMm":30,"grid":2,"elements":[
		{"type":"text","x":-3,"y":1,"w":40.5,"h":5,"text":"{model}","size":9.5,"font":"Segoe UI","bold":true,"future":{"a":[1,2]}},
		{"type":"image","x":1,"y":1,"w":10,"h":5,"src":"{logo}","rotation":90},
		{"type":"image","x":1,"y":1,"w":10,"h":5,"src":"` + picture(t, "jpeg") + `"},
		{"type":"image","x":1,"y":1,"w":10,"h":5,"src":"` + picture(t, "png") + `"},
		{"type":"gauge","x":1,"y":1,"w":10,"h":0.1}]}`
	var got map[string]any
	if c := call(t, s, "POST", "/api/templates", body, &got); c != 200 || got["id"] == "" || got["name"] != "Disk etiketi ğüşİ 硬盘" {
		t.Fatalf("create: %d %v", c, got)
	}
	id := got["id"].(string)
	got["name"] = "Renamed"
	b, _ := json.Marshal(got)
	if c := call(t, s, "POST", "/api/templates", string(b), &got); c != 200 || got["id"] != id {
		t.Errorf("update: %d %v", c, got)
	}

	s, err = Open(dir) // after a restart
	if err != nil {
		t.Fatal(err)
	}
	call(t, s, "GET", "/api/templates", "", &list)
	if len(list) != 1 || list[0]["name"] != "Renamed" || list[0]["grid"] != 2.0 {
		t.Fatalf("stored: %v", list)
	}
	first := list[0]["elements"].([]any)[0].(map[string]any)
	if fmt.Sprint(first["future"]) != "map[a:[1 2]]" {
		t.Errorf("unknown field: %v", first)
	}
	if c := call(t, s, "POST", "/api/templates/delete", `{"id":"nope"}`, &got); c != 400 {
		t.Error("deleted what does not exist")
	}
	if c := call(t, s, "POST", "/api/templates/delete", `{"id":"`+id+`"}`, &got); c != 200 || len(s.List()) != 0 {
		t.Error("not deleted")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestInvalid(t *testing.T) {
	s, _ := Open(t.TempDir())
	element := func(e string) string {
		return `{"name":"a","widthMm":50,"heightMm":30,"elements":[` + e + `]}`
	}
	big := "data:image/png;base64," + base64.StdEncoding.EncodeToString(make([]byte, maxImage+1))
	for what, body := range map[string]string{
		"garbage":       `{"name":`,
		"list":          `[]`,
		"null":          `null`,
		"no name":       `{"widthMm":50,"heightMm":30}`,
		"long name":     `{"name":"` + strings.Repeat("ş", 81) + `","widthMm":50,"heightMm":30}`,
		"small":         `{"name":"a","widthMm":4.9,"heightMm":30}`,
		"large":         `{"name":"a","widthMm":50,"heightMm":301}`,
		"bad id":        `{"id":"../x","name":"a","widthMm":50,"heightMm":30}`,
		"other case":    `{"Name":"a","widthMm":50,"heightMm":30}`,
		"unknown type":  element(`{"type":"video","w":1,"h":1}`),
		"no size":       element(`{"type":"text","x":1,"y":1}`),
		"far away":      element(`{"type":"text","x":501,"y":1,"w":1,"h":1}`),
		"rotation":      element(`{"type":"text","w":1,"h":1,"rotation":45}`),
		"wrong value":   element(`{"type":"text","w":"1","h":1}`),
		"no picture":    element(`{"type":"image","w":1,"h":1}`),
		"link":          element(`{"type":"image","w":1,"h":1,"src":"http://example.test/a.png"}`),
		"svg":           element(`{"type":"image","w":1,"h":1,"src":"data:image/svg+xml;base64,PHN2Zy8+"}`),
		"fake png":      element(`{"type":"image","w":1,"h":1,"src":"data:image/png;base64,AAAA"}`),
		"big png":       element(`{"type":"image","w":1,"h":1,"src":"` + big + `"}`),
		"many elements": element(strings.Repeat(`{"type":"rect","w":1,"h":1},`, maxElements) + `{"type":"rect","w":1,"h":1}`),
		"huge":          `{"name":"` + strings.Repeat("a", maxTemplate) + `"}`,
	} {
		var v map[string]any
		if c := call(t, s, "POST", "/api/templates", body, &v); c != 400 || v["error"] == "" || v["error"] == nil {
			t.Errorf("%s: %d %v", what, c, v)
		}
	}
	if len(s.List()) != 0 {
		t.Error("something was stored")
	}
}

func TestDamagedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, fileName)
	os.WriteFile(path, []byte(`[{"id":"a","name":"ok","widthMm":50,"heightMm":30},{"id":"b"}]`), 0o644)
	s, err := Open(dir)
	if err != nil || len(s.List()) != 1 {
		t.Errorf("%v %v", s, err)
	}
	os.WriteFile(path, []byte(`[{"id"`), 0o644)
	if s, err = Open(dir); err != nil || len(s.List()) != 0 {
		t.Errorf("%v %v", s, err)
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Error("the damaged file is gone")
	}
}

func TestConcurrentPut(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			var v map[string]any
			call(t, s, "POST", "/api/templates", fmt.Sprintf(`{"name":"n%d","widthMm":50,"heightMm":30}`, i), &v)
			s.List()
		})
	}
	wg.Wait()
	if s, _ = Open(dir); len(s.List()) != 20 {
		t.Errorf("%d templates", len(s.List()))
	}
}

func TestQR(t *testing.T) {
	s, _ := Open(t.TempDir())
	var q QR
	if c := call(t, s, "GET", "/api/qr?text="+url.QueryEscape("Model: Örnek\nS/N: 123"), "", &q); c != 200 {
		t.Fatal(c)
	}
	if q.Size < 21 || (q.Size-17)%4 != 0 || len(q.Rows) != q.Size {
		t.Fatalf("size %d with %d rows", q.Size, len(q.Rows))
	}
	for _, r := range q.Rows {
		if len(r) != q.Size || strings.Trim(r, "01") != "" {
			t.Fatalf("bad row %q", r)
		}
	}
	// The corner marks, which also show that there is no border.
	if q.Rows[0][:8] != "11111110" || q.Rows[1][:8] != "10000010" || q.Rows[q.Size-1][:8] != "11111110" {
		t.Error("corner marks are missing")
	}
	var v map[string]any
	for _, text := range []string{"", strings.Repeat("a", maxQR+1)} {
		if c := call(t, s, "GET", "/api/qr?text="+text, "", &v); c != 400 {
			t.Errorf("text of %d bytes was accepted", len(text))
		}
	}
}
