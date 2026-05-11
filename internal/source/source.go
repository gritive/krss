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
