package labels

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/skip2/go-qrcode"
)

// maxQR is the longest text of a QR code in bytes. More than that becomes too
// dense for a small label.
const maxQR = 1000

// QR is a code as rows of 0 and 1, without the white border.
type QR struct {
	Size int      `json:"size"`
	Rows []string `json:"rows"`
}

// MakeQR encodes a text with error correction level M.
func MakeQR(text string) (QR, error) {
	if text == "" {
		return QR{}, errors.New("the QR code has no text")
	}
	if len(text) > maxQR {
		return QR{}, fmt.Errorf("the text of the QR code is longer than %d bytes", maxQR)
	}
	c, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return QR{}, fmt.Errorf("could not make the QR code: %w", err)
	}
	c.DisableBorder = true
	bits := c.Bitmap()
	q := QR{Size: len(bits), Rows: make([]string, len(bits))}
	for i, line := range bits {
		row := make([]byte, len(line))
		for j, black := range line {
			row[j] = '0'
			if black {
				row[j] = '1'
			}
		}
		q.Rows[i] = string(row)
	}
	return q, nil
}

// Handler serves /api/templates, /api/templates/delete and /api/qr.
func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/templates", func(w http.ResponseWriter, r *http.Request) {
		reply(w, s.List(), nil)
	})
	mux.HandleFunc("POST /api/templates", func(w http.ResponseWriter, r *http.Request) {
		var t Template
		err := read(w, r, maxTemplate, &t)
		if err == nil {
			t, err = s.Put(t)
		}
		reply(w, t, err)
	})
	mux.HandleFunc("POST /api/templates/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ ID string }
		err := read(w, r, 4<<10, &body)
		if err == nil {
			err = s.Delete(body.ID)
		}
		reply(w, map[string]bool{"ok": true}, err)
	})
	mux.HandleFunc("GET /api/qr", func(w http.ResponseWriter, r *http.Request) {
		q, err := MakeQR(r.URL.Query().Get("text"))
		reply(w, q, err)
	})
	return mux
}

// read decodes a limited JSON body.
func read(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	var raw json.RawMessage
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(&raw)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return errors.New("the request is too large")
	case err != nil:
		return errors.New("the request is not valid")
	}
	return json.Unmarshal(raw, v) // validation errors of Template pass through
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
