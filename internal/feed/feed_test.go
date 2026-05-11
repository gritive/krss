package feed_test

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
	"time"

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
	Title   string       `xml:"title"`
	Link    string       `xml:"link"`
	PubDate string       `xml:"pubDate"`
	Guid    minimalGuid  `xml:"guid"`
}

type minimalGuid struct {
	Value       string `xml:",chardata"`
	IsPermaLink string `xml:"isPermaLink,attr"`
}

// fixedTime returns a UTC time for a given RFC3339-like date string.
func fixedTime(s string) time.Time {
	t, err := time.Parse("2006-01-02T15:04:05Z", s)
	if err != nil {
		panic(err)
	}
	return t
}

var testMeta = model.FeedMeta{
	Title:       "정부 지원사업 공고",
	Link:        "https://example.go.kr/announce",
	Description: "중소기업 지원사업 공고 피드",
}

// TestGenerate_OrderingAndEscaping checks:
//   - channel title/link/description present and correct
//   - items appear in PubDate-descending order
//   - each item has <guid isPermaLink="false"> with the right value
//   - XML special chars in title are escaped (&amp; and &lt;)
//   - output is well-formed XML
func TestGenerate_OrderingAndEscaping(t *testing.T) {
	items := []model.Item{
		{
			Title:       "일반 공고 제목",
			Link:        "https://example.go.kr/anno/1",
			Description: "설명 1",
			PubDate:     fixedTime("2024-03-01T09:00:00Z"),
			GUID:        "guid-1",
		},
		{
			// Contains & and < which must be XML-escaped
			Title:       "R&D 지원<공고>",
			Link:        "https://example.go.kr/anno/2",
			Description: "설명 2 &amp; 테스트",
			PubDate:     fixedTime("2024-03-03T09:00:00Z"), // newest
			GUID:        "guid-2",
		},
		{
			Title:       "세 번째 공고",
			Link:        "https://example.go.kr/anno/3",
			Description: "설명 3",
			PubDate:     fixedTime("2024-03-02T09:00:00Z"),
			GUID:        "guid-3",
		},
	}

	out, err := feed.Generate(testMeta, items)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}

	// --- well-formedness: parse into minimal struct ---
	var rss minimalRSS
	if err := xml.Unmarshal(out, &rss); err != nil {
		t.Fatalf("output is not well-formed XML: %v\noutput:\n%s", err, out)
	}

	// --- channel metadata ---
	if rss.Channel.Title != testMeta.Title {
		t.Errorf("channel title: got %q, want %q", rss.Channel.Title, testMeta.Title)
	}
	if rss.Channel.Link != testMeta.Link {
		t.Errorf("channel link: got %q, want %q", rss.Channel.Link, testMeta.Link)
	}
	if rss.Channel.Description != testMeta.Description {
		t.Errorf("channel description: got %q, want %q", rss.Channel.Description, testMeta.Description)
	}

	// --- item count ---
	if len(rss.Channel.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(rss.Channel.Items))
	}

	// --- ordering: newest first ---
	wantOrder := []string{"guid-2", "guid-3", "guid-1"}
	for i, want := range wantOrder {
		got := rss.Channel.Items[i].Guid.Value
		if got != want {
			t.Errorf("item[%d] guid: got %q, want %q", i, got, want)
		}
	}

	// --- guid isPermaLink="false" ---
	for i, item := range rss.Channel.Items {
		if item.Guid.IsPermaLink != "false" {
			t.Errorf("item[%d] guid isPermaLink: got %q, want \"false\"", i, item.Guid.IsPermaLink)
		}
	}

	// --- XML escaping: raw bytes must have &amp; and &lt;, not bare & or < ---
	if !bytes.Contains(out, []byte("R&amp;D")) {
		t.Errorf("expected &amp; escaping in title, not found in output:\n%s", out)
	}
	if !bytes.Contains(out, []byte("&lt;")) {
		t.Errorf("expected &lt; escaping in title, not found in output:\n%s", out)
	}
	// must NOT contain the raw unescaped string inside XML text
	if bytes.Contains(out, []byte("R&D ")) {
		t.Errorf("found unescaped & in XML output (R&D unescaped)")
	}

	// --- caller's slice not mutated: original order preserved ---
	origGuids := []string{"guid-1", "guid-2", "guid-3"}
	for i, want := range origGuids {
		if items[i].GUID != want {
			t.Errorf("caller slice mutated at index %d: got %q, want %q", i, items[i].GUID, want)
		}
	}

	t.Logf("output:\n%s", out)
}

// TestGenerate_TieBreakByGUID checks that two items with equal PubDate are ordered
// by GUID ascending (deterministic, stable).
func TestGenerate_TieBreakByGUID(t *testing.T) {
	same := fixedTime("2024-06-15T12:00:00Z")
	items := []model.Item{
		{Title: "B공고", Link: "https://example.go.kr/b", Description: "b", PubDate: same, GUID: "guid-z"},
		{Title: "A공고", Link: "https://example.go.kr/a", Description: "a", PubDate: same, GUID: "guid-a"},
	}

	out, err := feed.Generate(testMeta, items)
	if err != nil {
		t.Fatalf("Generate returned error: %v", err)
	}

	var rss minimalRSS
	if err := xml.Unmarshal(out, &rss); err != nil {
		t.Fatalf("output is not well-formed XML: %v", err)
	}

	if len(rss.Channel.Items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(rss.Channel.Items))
	}

	// GUID ascending: "guid-a" before "guid-z"
	if rss.Channel.Items[0].Guid.Value != "guid-a" {
		t.Errorf("tie-break: first item guid: got %q, want %q", rss.Channel.Items[0].Guid.Value, "guid-a")
	}
	if rss.Channel.Items[1].Guid.Value != "guid-z" {
		t.Errorf("tie-break: second item guid: got %q, want %q", rss.Channel.Items[1].Guid.Value, "guid-z")
	}
}

// TestGenerate_EmptyItems checks that a nil/empty items slice produces valid XML
// with zero <item> elements and no error.
func TestGenerate_EmptyItems(t *testing.T) {
	out, err := feed.Generate(testMeta, nil)
	if err != nil {
		t.Fatalf("Generate(meta, nil) returned error: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("Generate(meta, nil) returned empty output")
	}

	var rss minimalRSS
	if err := xml.Unmarshal(out, &rss); err != nil {
		t.Fatalf("output is not well-formed XML: %v\noutput:\n%s", err, out)
	}

	if len(rss.Channel.Items) != 0 {
		t.Errorf("expected 0 items for empty input, got %d", len(rss.Channel.Items))
	}

	// must still have channel metadata
	if !strings.Contains(string(out), testMeta.Title) {
		t.Errorf("channel title %q not found in output", testMeta.Title)
	}
}
