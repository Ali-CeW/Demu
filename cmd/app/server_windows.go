package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path"

	"golang.org/x/sys/windows"

	"olfe.tr/demu/internal/ops"
	"olfe.tr/demu/internal/osinst"
	"olfe.tr/demu/internal/usb"
)

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		v = map[string]string{"error": err.Error()}
	}
	_ = json.NewEncoder(w).Encode(v)
}

// read decodes a request of at most max bytes.
func read(r *http.Request, max int64, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, max)).Decode(v); err != nil {
		return errors.New("invalid request")
	}
	return nil
}

var ok = map[string]bool{"ok": true}

// The registry can claim that .js is text, so the types are fixed here.
var types = map[string]string{
	".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8",
	".json": "application/json; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".png": "image/png",
}

func serveFile(w http.ResponseWriter, name string) {
	b, err := fs.ReadFile(webFS, path.Join("web", name))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Content-Type", types[path.Ext(name)])
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	_, _ = w.Write(b)
}

func (a *app) handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { serveFile(w, "index.html") })
	m.HandleFunc("GET /ui/{file...}", func(w http.ResponseWriter, r *http.Request) {
		if f := r.PathValue("file"); fs.ValidPath(f) {
			serveFile(w, f)
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
	})

	// Health
	hh := a.health.Handler()
	m.HandleFunc("GET /api/disks", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		all := q.Get("all") == "1"
		reply(w, a.health.Snapshot(r.Context(), all, q.Get("refresh") == "1"), nil)
	})
	m.Handle("POST /api/hide", hh)
	m.Handle("POST /api/unhide", hh)

	// Labels and printers
	lh, ph := a.labels.Handler(), a.printer.Handler()
	m.Handle("/api/templates", lh)
	m.Handle("/api/templates/", lh)
	m.Handle("GET /api/qr", lh)
	m.Handle("/api/printer/", ph)

	// Settings
	m.HandleFunc("GET /ops/settings", func(w http.ResponseWriter, _ *http.Request) { reply(w, a.set.get(), nil) })
	m.HandleFunc("POST /ops/settings", func(w http.ResponseWriter, r *http.Request) {
		var o options
		err := read(r, 8<<20, &o)
		if err == nil {
			mirror := osinst.Mirror()
			if err = a.set.put(o); err == nil {
				setLanguage(o.Language)
				a.paintTitle()
				if osinst.Mirror() != mirror {
					a.lib.forgetCatalog()
				}
			}
		}
		reply(w, a.set.get(), err)
	})
	m.HandleFunc("POST /ops/prefs", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Key   string
			Value json.RawMessage
		}
		err := read(r, 4<<20, &q)
		if err == nil {
			err = a.set.pref(q.Key, q.Value)
		}
		reply(w, ok, err)
	})

	// Disk operations
	m.HandleFunc("GET /ops/drives", func(w http.ResponseWriter, _ *http.Request) { reply(w, drives(), nil) })
	m.HandleFunc("GET /ops/usb", func(w http.ResponseWriter, _ *http.Request) { l, err := usb.List(); reply(w, l, err) })
	m.HandleFunc("GET /ops/clean", func(w http.ResponseWriter, _ *http.Request) { reply(w, osinst.CleanList(), nil) })
	m.HandleFunc("GET /ops/choices", func(w http.ResponseWriter, _ *http.Request) { reply(w, osinst.Choices(), nil) })
	m.HandleFunc("GET /ops/plan", func(w http.ResponseWriter, r *http.Request) {
		p, err := a.mgr.Plan(r.URL.Query().Get("key"))
		reply(w, p, err)
	})
	m.HandleFunc("GET /ops/jobs", func(w http.ResponseWriter, _ *http.Request) { reply(w, a.mgr.Jobs(), nil) })
	m.HandleFunc("POST /ops/start", func(w http.ResponseWriter, r *http.Request) {
		var q ops.Request
		err := read(r, 1<<16, &q)
		if err == nil {
			err = a.mgr.Start(q)
		}
		reply(w, ok, err)
	})
	m.HandleFunc("POST /ops/cancel", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Key string }
		err := read(r, 1<<12, &q)
		if err == nil {
			a.mgr.Cancel(q.Key)
		}
		reply(w, ok, err)
	})

	m.HandleFunc("POST /ops/eject", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Key string
			All bool
		}
		err := read(r, 1<<12, &q)
		var others []string
		if err == nil {
			others, err = a.eject(q.Key, q.All)
		}
		reply(w, map[string]any{"others": others}, err)
	})
	m.HandleFunc("GET /ops/power", func(w http.ResponseWriter, _ *http.Request) {
		on, left := a.power.status()
		reply(w, map[string]any{"on": on, "left": left}, nil)
	})
	m.HandleFunc("POST /ops/power", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ On bool }
		err := read(r, 1<<12, &q)
		if err == nil && q.On && !a.busy() {
			err = errors.New("nothing is running")
		}
		if err == nil {
			a.power.set(q.On)
		}
		reply(w, ok, err)
	})

	// Installation images
	m.HandleFunc("GET /ops/iso", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"list": a.lib.list(a.exeDir), "downloads": a.lib.downloads(), "dir": a.lib.folder()}, nil)
	})
	m.HandleFunc("GET /ops/catalog", func(w http.ResponseWriter, r *http.Request) {
		c, err := a.lib.catalog(r.Context())
		reply(w, c, err)
	})
	m.HandleFunc("GET /ops/editions", func(w http.ResponseWriter, r *http.Request) {
		// Only an image from the list is ever mounted.
		p := r.URL.Query().Get("path")
		for _, im := range a.lib.list(a.exeDir) {
			if im.Path == p && im.Kind == "windows" {
				l, err := a.mgr.Editions(context.Background(), p)
				reply(w, l, err)
				return
			}
		}
		reply(w, nil, errors.New("the ISO file was not found"))
	})
	m.HandleFunc("POST /ops/iso/build", func(w http.ResponseWriter, r *http.Request) {
		var q osinst.ISOOptions
		err := read(r, 1<<14, &q)
		if err == nil {
			err = errors.New("the ISO file was not found")
			for _, im := range a.lib.list(a.exeDir) {
				if im.Path == q.ISO && im.Kind == "windows" {
					q.Dir = a.lib.folder()
					err = a.mgr.BuildISO(q)
				}
			}
		}
		reply(w, ok, err)
	})
	byID := func(f func(string) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var q struct{ ID string }
			err := read(r, 1<<14, &q)
			if err == nil {
				err = f(q.ID)
			}
			reply(w, ok, err)
		}
	}
	m.HandleFunc("POST /ops/iso/download", byID(a.lib.start))
	m.HandleFunc("POST /ops/iso/stop", byID(func(id string) error { a.lib.stop(id); return nil }))
	m.HandleFunc("POST /ops/iso/add", func(w http.ResponseWriter, _ *http.Request) {
		p, err := pick(false)
		if err != nil || p == "" {
			reply(w, map[string]string{}, err)
			return
		}
		im, err := a.lib.add(p)
		reply(w, im, err)
	})
	m.HandleFunc("POST /ops/iso/dir", func(w http.ResponseWriter, _ *http.Request) {
		p, err := pick(true)
		if err == nil && p != "" {
			err = a.lib.setDir(p)
		}
		reply(w, ok, err)
	})
	return a.guard(m)
}

// guard lets only the window of this program in, because these pages can erase
// disks: random key, fixed Host (DNS rebinding) and same origin (other web sites).
func (a *app) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		eq := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(a.token)) == 1 }
		o := r.Header.Get("Origin")
		if r.Host != a.host || (o != "" && o != "http://"+a.host) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" && eq(r.URL.Query().Get("t")) {
			http.SetCookie(w, &http.Cookie{Name: "olfe", Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie("olfe"); err != nil || !eq(c.Value) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// drives returns the numbers of the present disks without touching them. The page
// uses it to notice disks that were plugged in or taken out.
func drives() []int {
	out := []int{}
	for i := range 64 {
		p, _ := windows.UTF16PtrFromString(fmt.Sprintf(`\\.\PhysicalDrive%d`, i))
		h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			windows.CloseHandle(h)
			out = append(out, i)
		}
	}
	return out
}
