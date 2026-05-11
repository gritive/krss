package store_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gritive/krss/internal/model"
	"github.com/gritive/krss/internal/store"
	"github.com/stretchr/testify/require"
)

// seoul is +09:00, used to exercise non-UTC zone preservation in round-trip.
var seoul = time.FixedZone("KST", 9*60*60)

// Test 1: Load on a non-existent file → empty non-nil map, no error.
func TestLoad_MissingFile(t *testing.T) {
	s := store.New(t.TempDir())
	seen, err := s.Load("nosuchsource")
	require.NoError(t, err)
	require.NotNil(t, seen)
	require.Empty(t, seen)
}

// Test 2: Save then Load round-trips two GUIDs with a non-UTC zone.
func TestSaveLoad_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)

	t1 := time.Date(2026, 5, 10, 0, 0, 0, 0, seoul)
	t2 := time.Date(2026, 5, 12, 7, 0, 1, 0, seoul)

	input := map[string]time.Time{
		"https://example.gov/view?pbancSn=123": t1,
		"https://example.gov/view?pbancSn=124": t2,
	}

	err := s.Save("mysource", input)
	require.NoError(t, err)

	got, err := s.Load("mysource")
	require.NoError(t, err)
	require.Len(t, got, 2)

	require.True(t, t1.Equal(got["https://example.gov/view?pbancSn=123"]),
		"timestamp for GUID 123 mismatch")
	require.True(t, t2.Equal(got["https://example.gov/view?pbancSn=124"]),
		"timestamp for GUID 124 mismatch")
}

// Test 3: Save creates state_dir when it doesn't exist yet.
func TestSave_CreatesMissingDir(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "sub", "state")
	s := store.New(dir)

	err := s.Save("src", map[string]time.Time{
		"guid1": time.Now().UTC(),
	})
	require.NoError(t, err)

	_, statErr := os.Stat(dir)
	require.NoError(t, statErr, "state_dir should have been created")

	_, statErr = os.Stat(filepath.Join(dir, "src.json"))
	require.NoError(t, statErr, "state file should exist")
}

// Test 4: Load on a file containing malformed JSON → returns an error.
func TestLoad_MalformedJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0o644))

	s := store.New(dir)
	_, err := s.Load("bad")
	require.Error(t, err)
}

// Test 5: Load on a file with a bad timestamp value → returns an error.
func TestLoad_BadTimestamp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "badts.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"g":"not-a-date"}`), 0o644))

	s := store.New(dir)
	_, err := s.Load("badts")
	require.Error(t, err)
}

// Test 6: Save over an existing file replaces it (Save A, Save B, Load → B).
func TestSave_Overwrites(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)

	mapA := map[string]time.Time{
		"g-only-in-a": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	mapB := map[string]time.Time{
		"g-only-in-b": time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
	}

	require.NoError(t, s.Save("src", mapA))
	require.NoError(t, s.Save("src", mapB))

	got, err := s.Load("src")
	require.NoError(t, err)
	require.Len(t, got, 1)
	_, hasA := got["g-only-in-a"]
	_, hasB := got["g-only-in-b"]
	require.False(t, hasA, "map A entry should be gone after overwrite")
	require.True(t, hasB, "map B entry should be present")
}

// Test 7: Invalid source names → error, no file created outside dir.
func TestInvalidSourceNames(t *testing.T) {
	dir := t.TempDir()
	s := store.New(dir)

	badNames := []string{
		"../escape",
		"a/b",
		"",
		"..",
		".",
	}

	for _, name := range badNames {
		t.Run("load_"+name, func(t *testing.T) {
			_, err := s.Load(name)
			require.Error(t, err, "Load(%q) should error", name)
		})
		t.Run("save_"+name, func(t *testing.T) {
			err := s.Save(name, map[string]time.Time{"g": time.Now()})
			require.Error(t, err, "Save(%q) should error", name)
		})
	}

	// Confirm nothing was created outside the dir.
	parent := filepath.Dir(dir)
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	for _, e := range entries {
		full := filepath.Join(parent, e.Name())
		if full == dir {
			continue
		}
		t.Errorf("unexpected file/dir outside state dir: %s", full)
	}
}

// Test 8a: Merge with empty seen, 3 items → all 3 GUIDs map to now.
func TestMerge_EmptySeen(t *testing.T) {
	now := time.Date(2026, 5, 12, 7, 0, 0, 0, seoul)
	items := []model.Item{
		{GUID: "g1"},
		{GUID: "g2"},
		{GUID: "g3"},
	}
	result := store.Merge(nil, items, now)
	require.Len(t, result, 3)
	for _, item := range items {
		require.True(t, now.Equal(result[item.GUID]), "GUID %s should map to now", item.GUID)
	}
}

// Test 8b: seen has g1 at old time, items include g1 and new g2.
// Result must keep g1 at OLD time and add g2 at now.
func TestMerge_ExistingGUIDKept(t *testing.T) {
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 5, 12, 7, 0, 0, 0, seoul)

	seen := map[string]time.Time{"g1": old}
	items := []model.Item{
		{GUID: "g1"},
		{GUID: "g2"},
	}

	result := store.Merge(seen, items, now)
	require.Len(t, result, 2)
	require.True(t, old.Equal(result["g1"]), "g1 should keep old timestamp")
	require.True(t, now.Equal(result["g2"]), "g2 should get now")
}

// Test 8c: seen has a GUID not present in items → still in result (no pruning).
func TestMerge_NoPruning(t *testing.T) {
	now := time.Date(2026, 5, 12, 7, 0, 0, 0, time.UTC)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	seen := map[string]time.Time{
		"old-guid-not-in-items": old,
	}
	items := []model.Item{{GUID: "new-guid"}}

	result := store.Merge(seen, items, now)
	require.Len(t, result, 2)
	_, ok := result["old-guid-not-in-items"]
	require.True(t, ok, "old GUID not in items should survive in result")
}

// Test 8d: item with empty GUID is skipped.
func TestMerge_EmptyGUIDSkipped(t *testing.T) {
	now := time.Date(2026, 5, 12, 7, 0, 0, 0, time.UTC)
	items := []model.Item{
		{GUID: ""},
		{GUID: "real-guid"},
	}
	result := store.Merge(nil, items, now)
	require.Len(t, result, 1)
	_, blank := result[""]
	require.False(t, blank, "empty GUID must not appear in result")
}

// Test 8e: Merge does not mutate the input seen map.
func TestMerge_DoesNotMutateInput(t *testing.T) {
	now := time.Date(2026, 5, 12, 7, 0, 0, 0, time.UTC)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	seen := map[string]time.Time{"g1": old}
	items := []model.Item{{GUID: "g1"}, {GUID: "g2"}}

	_ = store.Merge(seen, items, now)

	require.Len(t, seen, 1, "seen should still have exactly 1 entry")
	require.True(t, old.Equal(seen["g1"]), "seen[g1] must be unchanged")
	_, hasG2 := seen["g2"]
	require.False(t, hasG2, "g2 must not appear in the original seen map")
}
