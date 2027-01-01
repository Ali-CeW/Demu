package niimbot

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"time"

	"olfe.tr/disksentinel-pro/internal/printers"
)

const (
	smallBody = 64 << 10
	printBody = 24 << 20
	maxPixels = 40_000_000
)

// printRequest is the body of POST /api/printer/print. What is left out comes
// from the settings.
type printRequest struct {
	PNG       string   `json:"png"`
	WidthMm   float64  `json:"widthMm"`
	HeightMm  float64  `json:"heightMm"`
	Copies    int      `json:"copies"`
	Density   int      `json:"density"`
	LabelType int      `json:"labelType"`
	OffsetXMm *float64 `json:"offsetXMm"`
	OffsetYMm *float64 `json:"offsetYMm"`
	Rotate    *int     `json:"rotate"`
}

func (r printRequest) job(s Settings) (printers.Job, error) {
	j := printers.Job{WidthMm: r.WidthMm, HeightMm: r.HeightMm, Copies: r.Copies, Density: r.Density,
		LabelType: r.LabelType, OffsetXMm: s.OffsetXMm, OffsetYMm: s.OffsetYMm, Rotate: s.Rotate}
	if j.WidthMm == 0 && j.HeightMm == 0 {
		j.WidthMm, j.HeightMm = s.LabelWidthMm, s.LabelHeightMm
	}
	if r.OffsetXMm != nil {
		j.OffsetXMm = *r.OffsetXMm
	}
	if r.OffsetYMm != nil {
		j.OffsetYMm = *r.OffsetYMm
	}
	if r.Rotate != nil {
		j.Rotate = *r.Rotate
	}
	var err error
	j.Image, err = decodePNG(r.PNG)
	return j, err
}

func decodePNG(text string) (image.Image, error) {
	if text == "" {
		return nil, errors.New("the label picture is missing")
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(text, "data:image/png;base64,"))
	if err != nil {
		return nil, errors.New("the label picture is damaged")
	}
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("the label picture is damaged")
	}
	if c.Width < 1 || c.Height < 1 || c.Width > maxPixels/c.Height {
		return nil, errors.New("the label picture is too large")
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("the label picture is damaged")
	}
	return img, nil
}

// Handler serves everything below /api/printer/.
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/printer/settings", func(w http.ResponseWriter, r *http.Request) {
		reply(w, m.Settings(), nil)
	})
	mux.HandleFunc("POST /api/printer/settings", func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if !read(w, r, smallBody, &body) {
			return
		}
		s, err := m.update(func(s *Settings) error {
			manual := s.Manual // only changed by add and remove
			s.Manual = nil
			if json.Unmarshal(body, s) != nil {
				return errRequest
			}
			s.Manual = manual
			return nil
		})
		reply(w, s, err)
	})
	mux.HandleFunc("GET /api/printer/scan", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("seconds"))
		if err != nil {
			n = 6
		}
		reply(w, m.Scan(r.Context(), time.Duration(min(max(n, 1), 30))*time.Second), nil)
	})
	mux.HandleFunc("POST /api/printer/connect", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := readID(w, r); ok {
			err := m.Connect(r.Context(), id)
			reply(w, m.Status(), err)
		}
	})
	mux.HandleFunc("POST /api/printer/disconnect", func(w http.ResponseWriter, r *http.Request) {
		m.Disconnect(r.Context())
		reply(w, m.Status(), nil)
	})
	mux.HandleFunc("GET /api/printer/status", func(w http.ResponseWriter, r *http.Request) {
		reply(w, m.Status(), nil)
	})
	mux.HandleFunc("POST /api/printer/print", func(w http.ResponseWriter, r *http.Request) {
		var body printRequest
		if !read(w, r, printBody, &body) {
			return
		}
		job, err := body.job(m.Settings())
		if err == nil {
			// Closing the page must not stop a label half way; cancel does that.
			err = m.Print(context.WithoutCancel(r.Context()), job)
		}
		reply(w, m.Status(), err)
	})
	mux.HandleFunc("POST /api/printer/cancel", func(w http.ResponseWriter, r *http.Request) {
		m.Cancel()
		reply(w, m.Status(), nil)
	})
	mux.HandleFunc("POST /api/printer/add", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Address, Language string }
		if read(w, r, smallBody, &body) {
			d, err := m.Add(body.Address, body.Language)
			reply(w, d, err)
		}
	})
	mux.HandleFunc("POST /api/printer/remove", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := readID(w, r); ok {
			reply(w, map[string]bool{"ok": true}, m.Remove(r.Context(), id))
		}
	})
	return mux
}

var errRequest = errors.New("the request is not valid")

func readID(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct{ ID string }
	ok := read(w, r, smallBody, &body)
	return body.ID, ok
}

// read decodes a limited JSON body and answers itself when that fails.
func read(w http.ResponseWriter, r *http.Request, limit int64, v any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v)
	if err == nil {
		return true
	}
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		err = errors.New("the request is too large")
	} else {
		err = errRequest
	}
	reply(w, nil, err)
	return false
}

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		v = map[string]string{"error": err.Error()}
	}
	_ = json.NewEncoder(w).Encode(v)
}
