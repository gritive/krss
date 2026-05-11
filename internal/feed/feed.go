// Package feed generates RSS 2.0 XML from a set of model.Item values.
package feed

import (
	"sort"
	"time"

	gorillaf "github.com/gorilla/feeds"
	"github.com/gritive/krss/internal/model"
)

// Generate produces RSS 2.0 XML bytes for the given feed metadata and items.
//
// now is used as the channel's build timestamp (<pubDate>/<lastBuildDate>);
// pass a fixed value for deterministic output. Items are sorted by PubDate
// descending (newest first). Ties are broken by GUID ascending, using a stable
// sort. The caller's slice is not mutated. An empty or nil items slice is valid
// and produces a feed with zero <item> elements.
func Generate(meta model.FeedMeta, items []model.Item, now time.Time) ([]byte, error) {
	// Sort a copy so the caller's slice is not mutated.
	sorted := make([]model.Item, len(items))
	copy(sorted, items)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if !a.PubDate.Equal(b.PubDate) {
			return a.PubDate.After(b.PubDate) // newest first
		}
		return a.GUID < b.GUID // tie-break: GUID ascending
	})

	feed := &gorillaf.Feed{
		Title:       meta.Title,
		Link:        &gorillaf.Link{Href: meta.Link},
		Description: meta.Description,
		Updated:     now,
	}

	for _, item := range sorted {
		feed.Add(&gorillaf.Item{
			Title:       item.Title,
			Link:        &gorillaf.Link{Href: item.Link},
			Description: item.Description,
			Id:          item.GUID,
			IsPermaLink: "false",
			Created:     item.PubDate,
		})
	}

	rssStr, err := feed.ToRss()
	if err != nil {
		return nil, err
	}
	return []byte(rssStr), nil
}
