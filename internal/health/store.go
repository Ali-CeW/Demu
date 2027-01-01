package health

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store is the config file. Other parts of the program may keep their own
// top level fields in it, so every change reads the file again and only
// touches the fields it owns.
type Store struct {
	path string
	mu   sync.Mutex
}

// HiddenDisk is one entry of the hidden list.
type HiddenDisk struct {
	Key     string    `json:"key"`
	Serial  string    `json:"serial,omitempty"`
	Model   string    `json:"model,omitempty"`
	Note    string    `json:"note,omitempty"`
	AddedAt time.Time `json:"addedAt"`
}

// DefaultConfigPath is used when no path is given.
func DefaultConfigPath() string {
	return filepath.Join(os.Getenv("ProgramData"), "OlfeDiskSentinel", "config.json")
}

// Path returns the location of the config file.
func (s *Store) Path() string { return s.path }

func (s *Store) read() (map[string]json.RawMessage, error) {
	root := map[string]json.RawMessage{}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return root, nil
	}
	if err != nil {
		return nil, fmt.Errorf("settings file could not be read: %w", err)
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF")))
	if len(b) == 0 {
		return root, nil
	}
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, fmt.Errorf("settings file is damaged: %w", err)
	}
	if root == nil { // the file holds "null"
		root = map[string]json.RawMessage{}
	}
	return root, nil
}

// Read returns the top level fields of the file.
func (s *Store) Read() (map[string]json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Update changes the top level fields and replaces the file in one step.
// Nothing is written when fn fails or the present file is damaged.
func (s *Store) Update(fn func(root map[string]json.RawMessage) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	root, err := s.read()
	if err != nil {
		return err
	}
	if err := fn(root); err != nil {
		return err
	}
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, b); err != nil {
		return fmt.Errorf("settings could not be saved: %w", err)
	}
	return nil
}

func writeAtomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no effect after the rename
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	for try := 0; ; try++ { // virus scanners may hold the old file for a moment
		if err = os.Rename(f.Name(), path); err == nil || try == 5 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type hiddenEntry struct {
	HiddenDisk
	raw map[string]json.RawMessage
}

func decodeHidden(root map[string]json.RawMessage) ([]hiddenEntry, error) {
	var list []map[string]json.RawMessage
	if r, ok := root["hidden"]; ok {
		if err := json.Unmarshal(r, &list); err != nil {
			return nil, fmt.Errorf("settings file is damaged: %w", err)
		}
	}
	out := make([]hiddenEntry, 0, len(list))
	for _, m := range list {
		e := hiddenEntry{raw: m}
		// Field by field: one bad value must not lose the entry.
		json.Unmarshal(m["key"], &e.Key)
		json.Unmarshal(m["serial"], &e.Serial)
		json.Unmarshal(m["model"], &e.Model)
		json.Unmarshal(m["note"], &e.Note)
		json.Unmarshal(m["addedAt"], &e.AddedAt)
		out = append(out, e)
	}
	return out, nil
}

func encodeHidden(root map[string]json.RawMessage, list []hiddenEntry) error {
	raw := make([]map[string]json.RawMessage, len(list))
	for i := range list {
		raw[i] = list[i].raw
	}
	b, err := json.Marshal(raw)
	if err == nil {
		root["hidden"] = b
	}
	return err
}

// Hidden returns the hidden list.
func (s *Store) Hidden() ([]HiddenDisk, error) {
	root, err := s.Read()
	if err != nil {
		return nil, err
	}
	list, err := decodeHidden(root)
	out := make([]HiddenDisk, len(list))
	for i := range list {
		out[i] = list[i].HiddenDisk
	}
	return out, err
}

func (s *Store) hide(h HiddenDisk) error {
	return s.Update(func(root map[string]json.RawMessage) error {
		list, err := decodeHidden(root)
		if err != nil {
			return err
		}
		i := 0
		for i < len(list) && list[i].Key != h.Key {
			i++
		}
		if i == len(list) {
			list = append(list, hiddenEntry{raw: map[string]json.RawMessage{}})
			list[i].raw["addedAt"], _ = json.Marshal(h.AddedAt)
		}
		set := func(name, v string, keep bool) {
			if v != "" {
				list[i].raw[name], _ = json.Marshal(v)
			} else if !keep {
				delete(list[i].raw, name)
			}
		}
		set("key", h.Key, true)
		set("serial", h.Serial, true)
		set("model", h.Model, true)
		set("note", h.Note, false)
		return encodeHidden(root, list)
	})
}

func (s *Store) unhide(match func(key string) bool) error {
	return s.Update(func(root map[string]json.RawMessage) error {
		list, err := decodeHidden(root)
		if err != nil {
			return err
		}
		keep := make([]hiddenEntry, 0, len(list))
		for _, e := range list {
			if !match(e.Key) {
				keep = append(keep, e)
			}
		}
		if len(keep) == len(list) {
			return errNotHidden
		}
		return encodeHidden(root, keep)
	})
}

var errNotHidden = errors.New("the disk is not in the hidden list")
