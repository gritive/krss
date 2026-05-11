package feed_test

import (
	"encoding/xml"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gritive/krss/internal/feed"
	"github.com/gritive/krss/internal/model"
)

// minimalRSS is used for well-formedness validation via xml.Unmarshal.
type minimalRSS struct {
	XMLName xml.Name    `xml:"rss"`
	Channel minimalChan `xml:"channel"`
}

type minimalChan struct {
	Title       string        `xml:"title"`
	Link        string        `xml:"link"`
	Description string        `xml:"description"`
	Items       []minimalItem `xml:"item"`
}

type minimalItem struct {
	Title   string      `xml:"title"`
	Link    string      `xml:"link"`
	PubDate string      `xml:"pubDate"`
	Guid    minimalGuid `xml:"guid"`
}

type minimalGuid struct {
	Value       string `xml:",chardata"`
	IsPermaLink string `xml:"isPermaLink,attr"`
}

// fixedTime returns a UTC time for a given RFC3339-like date string.
func fixedTime(t *testing.T, s string) time.Time {
	t.Helper()
	parsed, err := time.Parse("2006-01-02T15:04:05Z", s)
	require.NoError(t, err)
	return parsed
}

// buildNow is a fixed channel build timestamp for deterministic output.
var buildNow = time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

var testMeta = model.FeedMeta{
	Title:       "정부 지원사업 공고",
	Link:        "https://example.go.kr/announce",
	Description: "중소기업 지원사업 공고 피드",
}

// TestGenerate_OrderingAndEscaping checks:
//   - channel title/link/description present and correct
//   - items appear in PubDate-descending order
//   - each item has <guid isPermaLink="false"> with the right value
//   - XML special chars in title/description are escaped exactly once
//   - output is well-formed XML
func TestGenerate_OrderingAndEscaping(t *testing.T) {
	items := []model.Item{
		{
			Title:       "일반 공고 제목",
			Link:        "https://example.go.kr/anno/1",
			Description: "설명 1",
			PubDate:     fixedTime(t, "2024-03-01T09:00:00Z"),
			GUID:        "guid-1",
		},
		{
			// Plain text containing & and < which must be XML-escaped.
			Title:       "R&D 지원<공고>",
			Link:        "https://example.go.kr/anno/2",
			Description: "설명 2 & 테스트",
			PubDate:     fixedTime(t, "2024-03-03T09:00:00Z"), // newest
			GUID:        "guid-2",
		},
		{
			Title:       "세 번째 공고",
			Link:        "https://example.go.kr/anno/3",
			Description: "설명 3",
			PubDate:     fixedTime(t, "2024-03-02T09:00:00Z"),
			GUID:        "guid-3",
		},
	}

	out, err := feed.Generate(testMeta, items, buildNow)
	require.NoError(t, err)

	// --- well-formedness: parse into minimal struct ---
	var rss minimalRSS
	require.NoError(t, xml.Unmarshal(out, &rss), "output must be well-formed XML:\n%s", out)

	// --- channel metadata ---
	require.Equal(t, testMeta.Title, rss.Channel.Title)
	require.Equal(t, testMeta.Link, rss.Channel.Link)
	require.Equal(t, testMeta.Description, rss.Channel.Description)

	// --- item count + ordering: newest first ---
	require.Len(t, rss.Channel.Items, 3)
	gotOrder := []string{
		rss.Channel.Items[0].Guid.Value,
		rss.Channel.Items[1].Guid.Value,
		rss.Channel.Items[2].Guid.Value,
	}
	require.Equal(t, []string{"guid-2", "guid-3", "guid-1"}, gotOrder)

	// --- guid isPermaLink="false" on every item ---
	for i, item := range rss.Channel.Items {
		assert.Equalf(t, "false", item.Guid.IsPermaLink, "item[%d] guid isPermaLink", i)
	}

	// --- XML escaping: raw bytes must have escaped forms exactly once ---
	raw := string(out)
	require.Contains(t, raw, "R&amp;D")            // & escaped in title
	require.Contains(t, raw, "&lt;")               // < escaped in title
	require.NotContains(t, raw, "R&D ")            // no bare & in XML text
	require.Contains(t, raw, "설명 2 &amp; 테스트") // & escaped (exactly once) in description
	require.NotContains(t, raw, "&amp;amp;")       // not double-escaped

	// --- caller's slice not mutated ---
	require.Equal(t, []string{"guid-1", "guid-2", "guid-3"},
		[]string{items[0].GUID, items[1].GUID, items[2].GUID})

	t.Logf("output:\n%s", out)
}

// TestGenerate_TieBreakByGUID checks that two items with equal PubDate are ordered
// by GUID ascending (deterministic, stable).
func TestGenerate_TieBreakByGUID(t *testing.T) {
	same := fixedTime(t, "2024-06-15T12:00:00Z")
	items := []model.Item{
		{Title: "B공고", Link: "https://example.go.kr/b", Description: "b", PubDate: same, GUID: "guid-z"},
		{Title: "A공고", Link: "https://example.go.kr/a", Description: "a", PubDate: same, GUID: "guid-a"},
	}

	out, err := feed.Generate(testMeta, items, buildNow)
	require.NoError(t, err)

	var rss minimalRSS
	require.NoError(t, xml.Unmarshal(out, &rss))
	require.Len(t, rss.Channel.Items, 2)

	// GUID ascending: "guid-a" before "guid-z".
	require.Equal(t, "guid-a", rss.Channel.Items[0].Guid.Value)
	require.Equal(t, "guid-z", rss.Channel.Items[1].Guid.Value)
}

// TestGenerate_EmptyItems checks that a nil items slice produces valid XML with
// zero <item> elements and no error.
func TestGenerate_EmptyItems(t *testing.T) {
	out, err := feed.Generate(testMeta, nil, buildNow)
	require.NoError(t, err)
	require.NotEmpty(t, out)

	var rss minimalRSS
	require.NoError(t, xml.Unmarshal(out, &rss), "output must be well-formed XML:\n%s", out)
	require.Empty(t, rss.Channel.Items)

	// channel metadata still present
	require.Equal(t, testMeta.Title, rss.Channel.Title)
}

// TestGenerate_Deterministic checks that the same inputs (including a fixed now)
// produce byte-identical output across calls.
func TestGenerate_Deterministic(t *testing.T) {
	items := []model.Item{
		{Title: "공고", Link: "https://example.go.kr/x", Description: "d", PubDate: fixedTime(t, "2024-01-01T00:00:00Z"), GUID: "g1"},
	}
	a, err := feed.Generate(testMeta, items, buildNow)
	require.NoError(t, err)
	b, err := feed.Generate(testMeta, items, buildNow)
	require.NoError(t, err)
	require.Equal(t, a, b)
}
