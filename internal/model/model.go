// Package model defines the core domain types used across all krss packages.
package model

import "time"

// Item represents a single 공고 (announcement) scraped from a Korean government site.
// One Item maps to one RSS <item> element.
type Item struct {
	Title       string
	Link        string // human-facing detail-page URL
	Description string
	PubDate     time.Time
	GUID        string
	Categories  []string
}

// FeedMeta holds the channel-level metadata for an RSS feed.
// It describes the source (listing page), not a single item.
type FeedMeta struct {
	Title       string
	Link        string // human-facing listing page URL
	Description string
}
