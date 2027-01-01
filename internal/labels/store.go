// Package labels stores label templates and draws QR codes for them.
package labels

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // for DecodeConfig
	_ "image/png"  // for DecodeConfig
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Limits for templates.
const (
	maxTemplates = 500
	maxElements  = 200
	maxName      = 80
	maxText      = 4000
	maxImage     = 512 << 10
	maxTemplate  = 8 << 20 // bytes of JSON
	minLabelMm   = 5
	maxLabelMm   = 300
	logo         = "{logo}"
	fileName     = "templates.json"
)

var (
	errName  = errors.New("the template has no name")
	errImage = errors.New("the picture must be a PNG or JPEG file")
	idForm   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	types    = []string{"text", "line", "rect", "qr", "barcode", "image", "gauge"}
)

// Template is a label design. It keeps every field the designer sends, also
// those this package does not know.
type Template struct {
	ID   string
	Name string
	raw  map[string]json.RawMessage
}

// MarshalJSON writes the template as it was received, with its id.
func (t Template) MarshalJSON() ([]byte, error) { return json.Marshal(t.raw) }

// UnmarshalJSON reads and validates a template.
func (t *Template) UnmarshalJSON(b []byte) error {
	var head struct {
		ID       string            `json:"id"`
		Name     string            `json:"name"`
		WidthMm  float64           `json:"widthMm"`
		HeightMm float64           `json:"heightMm"`
		Elements []json.RawMessage `json:"elements"`
	}
	raw := map[string]json.RawMessage{}
	if json.Unmarshal(b, &raw) != nil || json.Unmarshal(b, &head) != nil {
		return errors.New("the template is not valid")
	}
	head.Name = strings.TrimSpace(head.Name)
	switch {
	case head.ID != "" && !idForm.MatchString(head.ID):
		return errors.New("the template id is not valid")
	case head.Name == "":
		return errName
	case utf8.RuneCountInString(head.Name) > maxName:
		return fmt.Errorf("the name is longer than %d characters", maxName)
	case strings.ContainsFunc(head.Name, unicode.IsControl):
		return errors.New("the name has characters that are not allowed")
	case !between(head.WidthMm, minLabelMm, maxLabelMm) || !between(head.HeightMm, minLabelMm, maxLabelMm):
		return fmt.Errorf("the label size must be between %d and %d mm", minLabelMm, maxLabelMm)
	case len(head.Elements) > maxElements:
		return fmt.Errorf("a label can have at most %d elements", maxElements)
	}
	for i, e := range head.Elements {
		if err := checkElement(e); err != nil {
			return fmt.Errorf("element %d: %w", i+1, err)
		}
	}
	// Only the exact names count, not other spellings Go would also accept.
	for k := range raw {
		for _, known := range []string{"id", "name", "widthMm", "heightMm", "elements"} {
			if k != known && strings.EqualFold(k, known) {
				return errors.New("the template is not valid")
			}
		}
	}
	if len(head.Elements) == 0 {
		raw["elements"] = json.RawMessage("[]")
	}
	t.ID, t.Name, t.raw = head.ID, head.Name, raw
	t.raw["name"], _ = json.Marshal(head.Name)
	t.setID(head.ID)
	return nil
}

func (t *Template) setID(id string) {
	t.ID = id
	t.raw["id"], _ = json.Marshal(id)
}

func between(v, low, high float64) bool { return v >= low && v <= high }

func checkElement(b json.RawMessage) error {
	var e struct {
		Type     string  `json:"type"`
		X        float64 `json:"x"`
		Y        float64 `json:"y"`
		W        float64 `json:"w"`
		H        float64 `json:"h"`
		Rotation float64 `json:"rotation"`
		Text     string  `json:"text"`
		Size     float64 `json:"size"`
		Src      string  `json:"src"`
	}
	if json.Unmarshal(b, &e) != nil {
		return errors.New("a value has the wrong type")
	}
	switch {
	case !slices.Contains(types, e.Type):
		return fmt.Errorf("unknown element type %q", e.Type)
	case !between(e.X, -100, 500) || !between(e.Y, -100, 500):
		return fmt.Errorf("the position must be between %d and %d mm", -100, 500)
	case !between(e.W, 0.1, 500) || !between(e.H, 0.1, 500):
		return fmt.Errorf("width and height must be between %v and %v mm", 0.1, 500)
	case e.Rotation != 0 && e.Rotation != 90 && e.Rotation != 180 && e.Rotation != 270:
		return errors.New("the rotation must be 0, 90, 180 or 270")
	case utf8.RuneCountInString(e.Text) > maxText:
		return fmt.Errorf("the text is longer than %d characters", maxText)
	case !between(e.Size, 0, 1000):
		return errors.New("the font size is not valid")
	case e.Type == "image":
		return checkImage(e.Src)
	}
	return nil
}

// checkImage accepts the logo placeholder or a PNG or JPEG data URL.
func checkImage(src string) error {
	if src == logo {
		return nil
	}
	want := "png"
	data, ok := strings.CutPrefix(src, "data:image/png;base64,")
	if !ok {
		want = "jpeg"
		if data, ok = strings.CutPrefix(src, "data:image/jpeg;base64,"); !ok {
			return errImage
		}
	}
	if base64.StdEncoding.DecodedLen(len(data)) > maxImage+2 {
		return fmt.Errorf("the picture is larger than %d KB", maxImage>>10)
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return errImage
	}
	if len(b) > maxImage {
		return fmt.Errorf("the picture is larger than %d KB", maxImage>>10)
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || kind != want {
		return errImage
	}
	if c.Width < 1 || c.Height < 1 || c.Width > 8000 || c.Height > 8000 {
		return fmt.Errorf("the picture is larger than %d pixels on one side", 8000)
	}
	return nil
}

// Store keeps the templates in one JSON file. It is safe for concurrent use.
type Store struct {
	path string
	mu   sync.Mutex
	list []Template
}

// Open loads the templates from a folder, which is created when something is
// saved. A damaged file is set aside and the store starts empty.
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, fileName)}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the templates: %w", err)
	}
	var raw []json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		if err := os.Rename(s.path, s.path+".damaged"); err != nil {
			return nil, fmt.Errorf("could not read the templates: %w", err)
		}
		return s, nil
	}
	skipped := false
	for _, r := range raw {
		var t Template
		if json.Unmarshal(r, &t) != nil || t.ID == "" || s.index(t.ID) >= 0 {
			skipped = true
			continue
		}
		s.list = append(s.list, t)
	}
	if skipped { // keep a copy, because the next save drops the bad entries
		if err := os.WriteFile(s.path+".damaged", b, 0o644); err != nil {
			return nil, fmt.Errorf("could not read the templates: %w", err)
		}
	}
	return s, nil
}

func (s *Store) index(id string) int {
	return slices.IndexFunc(s.list, func(t Template) bool { return t.ID == id })
}

// List returns all templates in the order they were created.
func (s *Store) List() []Template {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Template{}, s.list...)
}

// Put stores a template. One without id is new and gets an id; one with an id
// replaces the stored template of that id.
func (s *Store) Put(t Template) (Template, error) {
	if t.raw == nil {
		return t, errName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t.ID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b) // never fails
		t.setID(hex.EncodeToString(b))
	}
	list := slices.Clone(s.list)
	if i := s.index(t.ID); i >= 0 {
		list[i] = t
	} else {
		if len(list) >= maxTemplates {
			return t, fmt.Errorf("there can be at most %d templates", maxTemplates)
		}
		list = append(list, t)
	}
	return t, s.save(list)
}

// Delete removes a template.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(id)
	if i < 0 {
		return errors.New("the template does not exist")
	}
	return s.save(slices.Delete(slices.Clone(s.list), i, i+1))
}

// save replaces the file in one step and then the list in memory. The caller
// holds mu.
func (s *Store) save(list []Template) error {
	err := func() error {
		b, err := json.MarshalIndent(list, "", " ")
		if err != nil {
			return err
		}
		dir := filepath.Dir(s.path)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, fileName+".*.tmp")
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
			err = os.Rename(f.Name(), s.path)
		}
		if err != nil {
			os.Remove(f.Name())
		}
		return err
	}()
	if err != nil {
		return fmt.Errorf("could not save the templates: %w", err)
	}
	s.list = list
	return nil
}
