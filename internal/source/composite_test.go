package source

import (
	"context"
	"errors"
	"testing"

	"github.com/gritive/krss/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSource is a test-only Source that returns pre-configured items or error.
type fakeSource struct {
	name   string
	items  []model.Item
	err    error
	calls  int
	gotCtx context.Context
}

func (f *fakeSource) Name() string { return f.name }
func (f *fakeSource) Fetch(ctx context.Context) ([]model.Item, error) {
	f.calls++
	f.gotCtx = ctx
	if f.err != nil {
		return nil, f.err
	}
	return f.items, nil
}

// Test 1: two members with disjoint items → all items concatenated in order.
func TestCompositeSource_DisjointItems(t *testing.T) {
	m0 := &fakeSource{
		name: "member-0",
		items: []model.Item{
			{GUID: "g1", Title: "Item 1"},
			{GUID: "g2", Title: "Item 2"},
		},
	}
	m1 := &fakeSource{
		name: "member-1",
		items: []model.Item{
			{GUID: "g3", Title: "Item 3"},
		},
	}

	cs := NewCompositeSource("composite-test", []Source{m0, m1})
	assert.Equal(t, "composite-test", cs.Name())

	items, err := cs.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 3)
	assert.Equal(t, "g1", items[0].GUID)
	assert.Equal(t, "g2", items[1].GUID)
	assert.Equal(t, "g3", items[2].GUID)
}

// Test 2: two members sharing one GUID — member 0's item is kept.
func TestCompositeSource_DedupKeepsFirst(t *testing.T) {
	m0 := &fakeSource{
		name: "member-0",
		items: []model.Item{
			{GUID: "g", Title: "from-member-0"},
		},
	}
	m1 := &fakeSource{
		name: "member-1",
		items: []model.Item{
			{GUID: "g", Title: "from-member-1"},
			{GUID: "g2", Title: "unique"},
		},
	}

	cs := NewCompositeSource("dedup-test", []Source{m0, m1})
	items, err := cs.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 2, "shared GUID should be deduped")

	// The shared GUID must carry member-0's title.
	assert.Equal(t, "g", items[0].GUID)
	assert.Equal(t, "from-member-0", items[0].Title)
	assert.Equal(t, "g2", items[1].GUID)
}

// Test 3: second member returns an error → error returned, member 0 was called.
func TestCompositeSource_SecondMemberError(t *testing.T) {
	sentinelErr := errors.New("network failure")

	m0 := &fakeSource{
		name:  "member-0",
		items: []model.Item{{GUID: "g1", Title: "Item 1"}},
	}
	m1 := &fakeSource{
		name: "member-1",
		err:  sentinelErr,
	}

	cs := NewCompositeSource("fail-second", []Source{m0, m1})
	items, err := cs.Fetch(context.Background())

	require.Error(t, err)
	assert.Nil(t, items)

	// Error must wrap the original error.
	assert.True(t, errors.Is(err, sentinelErr), "error should wrap sentinel")

	// Error message must name both composite and failing member.
	assert.Contains(t, err.Error(), "fail-second")
	assert.Contains(t, err.Error(), "member-1")

	// Both members were called (no short-circuit on first member success).
	assert.Equal(t, 1, m0.calls, "member-0 should have been called once")
	assert.Equal(t, 1, m1.calls, "member-1 should have been called once")
}

// Test 4: first member returns an error → member 1 is never called (short-circuit).
func TestCompositeSource_FirstMemberError_ShortCircuit(t *testing.T) {
	sentinelErr := errors.New("fetch failed")

	m0 := &fakeSource{
		name: "member-0",
		err:  sentinelErr,
	}
	m1 := &fakeSource{
		name:  "member-1",
		items: []model.Item{{GUID: "g2", Title: "Item 2"}},
	}

	cs := NewCompositeSource("fail-first", []Source{m0, m1})
	_, err := cs.Fetch(context.Background())

	require.Error(t, err)
	assert.True(t, errors.Is(err, sentinelErr))
	assert.Contains(t, err.Error(), "fail-first")
	assert.Contains(t, err.Error(), "member-0")

	// member-1 must NOT have been called.
	assert.Equal(t, 0, m1.calls, "member-1 should not have been called (short-circuit)")
}

// Test 5: context is threaded to each member.
func TestCompositeSource_ContextThreaded(t *testing.T) {
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "sentinel-value")

	m0 := &fakeSource{name: "m0", items: []model.Item{{GUID: "g1"}}}
	m1 := &fakeSource{name: "m1", items: []model.Item{{GUID: "g2"}}}

	cs := NewCompositeSource("ctx-test", []Source{m0, m1})
	_, err := cs.Fetch(ctx)
	require.NoError(t, err)

	assert.Equal(t, "sentinel-value", m0.gotCtx.Value(ctxKey{}))
	assert.Equal(t, "sentinel-value", m1.gotCtx.Value(ctxKey{}))
}

// Test 6: empty members list → no items, no error, no panic.
func TestCompositeSource_EmptyMembers(t *testing.T) {
	cs := NewCompositeSource("empty", []Source{})
	items, err := cs.Fetch(context.Background())
	require.NoError(t, err)
	assert.Empty(t, items)
}

// Test 7: dedupByGUID unit tests — empty, no dups, dups keep-first, order preserved.
func TestDedupByGUID(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		got := dedupByGUID(nil)
		assert.Empty(t, got)
	})

	t.Run("no duplicates", func(t *testing.T) {
		items := []model.Item{
			{GUID: "a", Title: "A"},
			{GUID: "b", Title: "B"},
			{GUID: "c", Title: "C"},
		}
		got := dedupByGUID(items)
		require.Len(t, got, 3)
		assert.Equal(t, "a", got[0].GUID)
		assert.Equal(t, "b", got[1].GUID)
		assert.Equal(t, "c", got[2].GUID)
	})

	t.Run("duplicates keep first", func(t *testing.T) {
		items := []model.Item{
			{GUID: "a", Title: "first-a"},
			{GUID: "b", Title: "first-b"},
			{GUID: "a", Title: "second-a"},
		}
		got := dedupByGUID(items)
		require.Len(t, got, 2)
		assert.Equal(t, "a", got[0].GUID)
		assert.Equal(t, "first-a", got[0].Title)
		assert.Equal(t, "b", got[1].GUID)
	})

	t.Run("preserves order", func(t *testing.T) {
		items := []model.Item{
			{GUID: "c", Title: "C"},
			{GUID: "a", Title: "A"},
			{GUID: "b", Title: "B"},
			{GUID: "a", Title: "A-dup"},
		}
		got := dedupByGUID(items)
		require.Len(t, got, 3)
		assert.Equal(t, "c", got[0].GUID)
		assert.Equal(t, "a", got[1].GUID)
		assert.Equal(t, "b", got[2].GUID)
	})
}
