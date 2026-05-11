package source

import (
	"context"
	"fmt"

	"github.com/gritive/krss/internal/model"
)

// CompositeSource merges N member Sources into one feed.
// Items are concatenated in member order and then de-duplicated by GUID
// (first occurrence wins). If any member returns an error, Fetch returns
// immediately without fetching remaining members.
type CompositeSource struct {
	name    string
	members []Source
}

// NewCompositeSource creates a CompositeSource with the given name and members.
func NewCompositeSource(name string, members []Source) *CompositeSource {
	return &CompositeSource{name: name, members: members}
}

// Name returns the composite source name.
func (c *CompositeSource) Name() string {
	return c.name
}

// Fetch fetches items from each member in order, concatenates them, and
// de-duplicates by GUID (first occurrence wins). If a member returns an error,
// Fetch returns immediately with a wrapped error — no items are returned.
// An empty members list returns an empty (non-nil) slice and nil error; no panic.
func (c *CompositeSource) Fetch(ctx context.Context) ([]model.Item, error) {
	var all []model.Item
	for _, m := range c.members {
		items, err := m.Fetch(ctx)
		if err != nil {
			return nil, fmt.Errorf("composite source %q: member %q failed: %w", c.name, m.Name(), err)
		}
		all = append(all, items...)
	}
	return dedupByGUID(all), nil
}
