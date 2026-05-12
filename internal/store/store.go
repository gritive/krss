// Package store records the first time each item (keyed by GUID) was seen for
// a given source. One JSON file per source lives in a configurable state
// directory. The files are small (gov sites add ~10–15 items/day) and are
// never pruned — once an item is seen it stays in the file forever so that it
// is never re-flagged as "new" if it scrolls off the listing page.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/gritive/krss/internal/model"
)

// validName is the allowed character set for source names. Dot and dotdot are
// checked separately because they both match this pattern.
var validName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// validateSourceName returns an error if name is not safe to use as a filename
// component. It must be non-empty, contain only [A-Za-z0-9._-], and must not
// be the special directory entries "." or "..".
func validateSourceName(name string) error {
	if name == "" || !validName.MatchString(name) || name == "." || name == ".." {
		return fmt.Errorf("store: invalid source name %q", name)
	}
	return nil
}

// Store manages per-source "first seen" JSON state files.
type Store struct {
	dir string
}

// New returns a Store that reads and writes state files under dir.
// dir is typically Config.StateDir.
func New(dir string) *Store {
	return &Store{dir: dir}
}

// Load reads the state file for sourceName and returns a map of GUID →
// first-seen time. If the file does not exist (first run) it returns an empty
// non-nil map and a nil error. Any other I/O error, JSON decode error, or
// unparseable timestamp is returned as a wrapped error — corrupted state is
// loud, not silently reset.
func (s *Store) Load(sourceName string) (map[string]time.Time, error) {
	if err := validateSourceName(sourceName); err != nil {
		return nil, err
	}

	path := filepath.Join(s.dir, sourceName+".json")

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]time.Time), nil
		}
		return nil, fmt.Errorf("store: load %q: %w", path, err)
	}

	// Unmarshal into map[string]string so we can control timestamp parsing
	// explicitly and produce a clear error on bad values.
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("store: load %q: %w", path, err)
	}

	seen := make(map[string]time.Time, len(raw))
	for guid, ts := range raw {
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			return nil, fmt.Errorf("store: load %q: %w", path, err)
		}
		seen[guid] = t
	}
	return seen, nil
}

// Save writes seen to the state file for sourceName atomically: it creates a
// temp file in s.dir, marshals the data, flushes and renames it onto the
// final path. A cron killed mid-write therefore never leaves a partial file.
// s.dir is created if it does not exist.
func (s *Store) Save(sourceName string, seen map[string]time.Time) error {
	if err := validateSourceName(sourceName); err != nil {
		return err
	}

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("store: save %q: mkdir: %w", s.dir, err)
	}

	// Marshal to JSON with indentation for human readability.
	// We encode as map[string]string using RFC3339 for portability and
	// to match the Load path exactly.
	raw := make(map[string]string, len(seen))
	for guid, t := range seen {
		raw[guid] = t.Format(time.RFC3339)
	}

	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("store: save %q: marshal: %w", sourceName, err)
	}

	// Atomic write: temp file → rename.
	tmp, err := os.CreateTemp(s.dir, sourceName+".json.tmp-*")
	if err != nil {
		return fmt.Errorf("store: save %q: create temp: %w", sourceName, err)
	}
	tmpPath := tmp.Name()

	committed := false
	defer func() {
		if !committed {
			os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("store: save %q: write temp: %w", sourceName, err)
	}

	// Fix #7: fsync before close to ensure durability across a crash.
	// Without this, the OS may not flush the data to disk before the rename,
	// leaving a zero-length state file after a power failure.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("store: save %q: sync temp: %w", sourceName, err)
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("store: save %q: close temp: %w", sourceName, err)
	}

	finalPath := filepath.Join(s.dir, sourceName+".json")
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return fmt.Errorf("store: save %q: rename: %w", sourceName, err)
	}

	committed = true
	return nil
}

// Merge returns a new map equal to seen plus an entry {item.GUID: now} for
// every item whose GUID is not already in seen. Existing entries are kept
// unchanged (their original first-seen time is preserved). Items are never
// pruned. Items with an empty GUID are skipped. The input seen map is never
// mutated.
func Merge(seen map[string]time.Time, items []model.Item, now time.Time) map[string]time.Time {
	result := make(map[string]time.Time, len(seen)+len(items))
	for guid, t := range seen {
		result[guid] = t
	}
	for _, item := range items {
		if item.GUID == "" {
			continue
		}
		if _, exists := result[item.GUID]; !exists {
			result[item.GUID] = now
		}
	}
	return result
}
