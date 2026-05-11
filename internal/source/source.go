// Package source defines the Source interface and concrete implementations
// for scraping Korean government announcement listing pages.
package source

import (
	"context"

	"github.com/gritive/krss/internal/model"
)

// Source is the interface implemented by all data sources in krss.
// Name returns the configured source name.
// Fetch fetches items from the source, returning them in scrape order.
type Source interface {
	Name() string
	Fetch(ctx context.Context) ([]model.Item, error)
}

// dedupByGUID returns a new slice containing only the first occurrence of each
// GUID, preserving the original order. Items with an empty GUID are also
// deduplicated — all but the first empty-GUID item are dropped. Callers that
// always produce non-empty GUIDs (e.g. HTMLListSource) are unaffected by this.
func dedupByGUID(items []model.Item) []model.Item {
	seen := make(map[string]struct{}, len(items))
	out := make([]model.Item, 0, len(items))
	for _, item := range items {
		if _, dup := seen[item.GUID]; dup {
			continue
		}
		seen[item.GUID] = struct{}{}
		out = append(out, item)
	}
	return out
}
