package source

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gritive/krss/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/transform"
)

// serveFile returns an httptest.Server that always responds with the named
// fixture file and Content-Type text/html.
func serveFixture(t *testing.T, name string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	require.NoError(t, err, "read fixture %s", name)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write(data)
	}))
}

// newSource is a helper to build a minimal HTMLListSource with fast retries.
func newSource(name string, spec config.HTMLListSpec, srv *httptest.Server) *HTMLListSource {
	s := NewHTMLListSource(name, spec)
	s.Client = srv.Client()
	s.RetryBase = time.Millisecond
	return s
}

// Test 1: kstartup-style happy path
func TestHTMLListSource_KstartupStyle(t *testing.T) {
	srv := serveFixture(t, "kstartup_style.html")
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:        srv.URL,
		Row:        ".list-item",
		Title:      "h3",
		Date:       "p",
		DateFormat: "2006.01.02",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
			Extract:  `go_view\((\d+)\)`,
			Template: "https://example.gov/view?pbancSn={1}",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := newSource("kstartup-test", spec, srv)
	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 3)

	assert.Equal(t, "kstartup-test", src.Name())

	// Item 0
	assert.Equal(t, "창업공고 1번", items[0].Title)
	assert.Equal(t, "https://example.gov/view?pbancSn=101", items[0].Link)

	// Item 1 — the & must be plain text, not HTML-escaped
	assert.Equal(t, "제목 & 특수문자", items[1].Title)
	assert.Equal(t, "https://example.gov/view?pbancSn=102", items[1].Link)

	// Item 2
	assert.Equal(t, "세번째 공고", items[2].Title)
	assert.Equal(t, "https://example.gov/view?pbancSn=103", items[2].Link)

	// Dates: check timezone offset is +09:00
	for i, item := range items {
		require.False(t, item.PubDate.IsZero(), "item %d PubDate should not be zero", i)
		assert.True(t,
			strings.HasSuffix(item.PubDate.Format(time.RFC3339), "+09:00"),
			"item %d PubDate timezone should be +09:00, got %s", i, item.PubDate.Format(time.RFC3339),
		)
	}

	// Specific date values
	assert.Equal(t, "2026-05-11T00:00:00+09:00", items[0].PubDate.Format(time.RFC3339))
	assert.Equal(t, "2026-05-12T00:00:00+09:00", items[1].PubDate.Format(time.RFC3339))
	assert.Equal(t, "2026-05-13T00:00:00+09:00", items[2].PubDate.Format(time.RFC3339))

	// GUID: for extract+template links the URL is already canonical (no page
	// param, single sorted param), so GUID == Link. Pin the literal.
	assert.Equal(t, "https://example.gov/view?pbancSn=101", items[0].GUID)
	assert.Equal(t, "https://example.gov/view?pbancSn=102", items[1].GUID)
	assert.Equal(t, "https://example.gov/view?pbancSn=103", items[2].GUID)

	// Description is non-empty and whitespace-collapsed (no multiple spaces)
	for _, item := range items {
		assert.NotEmpty(t, item.Description)
		assert.NotContains(t, item.Description, "  ") // no double spaces
	}
}

// Test 2: gnuboard-style relative links
func TestHTMLListSource_GnuboardStyle(t *testing.T) {
	srv := serveFixture(t, "gnuboard_style.html")
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:        srv.URL,
		Row:        "tbody tr",
		Title:      "td.title a",
		Date:       "td.date",
		DateFormat: "2006-01-02",
		Link: &config.LinkSpec{
			Selector: "td.title a",
			// No extract — relative link resolution
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := newSource("gnuboard-test", spec, srv)
	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 2)

	// Links must be absolutized against server URL
	for _, item := range items {
		assert.True(t,
			strings.HasPrefix(item.Link, srv.URL),
			"link should be absolute with server URL prefix, got %s", item.Link,
		)
	}

	// GUID must not contain page= parameter
	for _, item := range items {
		assert.NotContains(t, item.GUID, "page=", "GUID should not contain page param")
	}

	// GUID should contain bo_table and wr_id in sorted order
	assert.Contains(t, items[0].GUID, "bo_table=contents")
	assert.Contains(t, items[0].GUID, "wr_id=678")

	// Verify params are sorted: bo_table < wr_id alphabetically
	idx0 := strings.Index(items[0].GUID, "bo_table=")
	idx1 := strings.Index(items[0].GUID, "wr_id=")
	assert.True(t, idx0 < idx1, "bo_table should come before wr_id in GUID")

	assert.Contains(t, items[1].GUID, "wr_id=677")

	// Dates
	assert.Equal(t, "2026-05-11T00:00:00+09:00", items[0].PubDate.Format(time.RFC3339))
	assert.Equal(t, "2026-05-10T00:00:00+09:00", items[1].PubDate.Format(time.RFC3339))
}

// Test 3: date parse failure is tolerated — item still returned with zero PubDate
func TestHTMLListSource_DateParseFailed(t *testing.T) {
	badDateHTML := `<!DOCTYPE html><html><body>
<div class="row">
  <a href="/view?id=1"><h3>제목 1</h3><span class="date">날짜미정</span></a>
</div>
</body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, badDateHTML)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	spec := config.HTMLListSpec{
		URL:        srv.URL,
		Row:        ".row",
		Title:      "h3",
		Date:       "span.date",
		DateFormat: "2006.01.02",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("date-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond
	src.Logger = logger

	items, err := src.Fetch(context.Background())
	require.NoError(t, err, "Fetch should not error on date parse failure")
	require.Len(t, items, 1)
	assert.True(t, items[0].PubDate.IsZero(), "PubDate should be zero when date parse fails")

	logOutput := buf.String()
	assert.Contains(t, logOutput, "WARN")
	assert.Contains(t, strings.ToLower(logOutput), "date")
}

// Test 4: retry on 5xx then success
func TestHTMLListSource_RetryOnServerError(t *testing.T) {
	fixtureData, err := os.ReadFile("testdata/kstartup_style.html")
	require.NoError(t, err)

	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callCount.Add(1)
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable) // 503
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(fixtureData)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:        srv.URL,
		Row:        ".list-item",
		Title:      "h3",
		Date:       "p",
		DateFormat: "2006.01.02",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
			Extract:  `go_view\((\d+)\)`,
			Template: "https://example.gov/view?pbancSn={1}",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("retry-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	assert.Len(t, items, 3)
	assert.Equal(t, int32(3), callCount.Load(), "handler should be called exactly 3 times")
}

// Test 5: retry exhausted — all 3 attempts return 503
func TestHTMLListSource_RetryExhausted(t *testing.T) {
	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:      srv.URL,
		Row:      ".row",
		Title:    "h3",
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("retry-exhausted", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	_, err := src.Fetch(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "retry-exhausted", "error should mention source name")
	assert.Equal(t, int32(3), callCount.Load(), "handler should be called exactly 3 times")
}

// Test 6: no retry on 4xx — only 1 attempt
func TestHTMLListSource_NoRetryOn4xx(t *testing.T) {
	var callCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		w.WriteHeader(http.StatusNotFound) // 404
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:      srv.URL,
		Row:      ".row",
		Title:    "h3",
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("no-retry-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	_, err := src.Fetch(context.Background())
	require.Error(t, err)
	assert.Equal(t, int32(1), callCount.Load(), "handler should be called exactly once for 4xx")
}

// Test 7: min_items guard fires when too few rows matched
func TestHTMLListSource_MinItemsGuard(t *testing.T) {
	// Fixture has 1 row but MinItems=2
	fixtureHTML := `<!DOCTYPE html><html><body>
<div class="row">
  <a href="/view?id=1"><h3>제목 하나</h3><p>2026.05.11</p></a>
</div>
</body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, fixtureHTML)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:      srv.URL,
		Row:      ".row",
		Title:    "h3",
		MaxPages: 1,
		MinItems: 2, // requires 2 but only 1 available
	}

	src := NewHTMLListSource("min-items-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	_, err := src.Fetch(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), ".row", "error should mention row selector")
	assert.Contains(t, err.Error(), "min-items-test", "error should mention source name")
}

// Test 8: User-Agent header is sent
func TestHTMLListSource_UserAgent(t *testing.T) {
	var capturedUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!DOCTYPE html><html><body>
<div class="row"><a href="/view?id=1"><h3>제목</h3></a></div>
</body></html>`)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:   srv.URL,
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("ua-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	_, err := src.Fetch(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "krss/1.0 (+https://github.com/gritive/krss)", capturedUA)
}

// Test 9: normalizeURL unit tests (table-driven)
func TestNormalizeURL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "param sorting",
			input: "https://example.com/view?wr_id=678&bo_table=contents",
			want:  "https://example.com/view?bo_table=contents&wr_id=678",
		},
		{
			name:  "page removal",
			input: "https://example.com/board?bo_table=contents&wr_id=678&page=2",
			want:  "https://example.com/board?bo_table=contents&wr_id=678",
		},
		{
			name:  "page removal and sorting combined",
			input: "https://example.com/board?page=3&wr_id=678&bo_table=contents",
			want:  "https://example.com/board?bo_table=contents&wr_id=678",
		},
		{
			name:  "no query passthrough",
			input: "https://example.com/view/123",
			want:  "https://example.com/view/123",
		},
		{
			name:  "single param no page",
			input: "https://example.gov/view?pbancSn=101",
			want:  "https://example.gov/view?pbancSn=101",
		},
		{
			name:  "only page param gets removed leaving empty query",
			input: "https://example.com/list?page=1",
			want:  "https://example.com/list",
		},
		{
			name:  "unparseable input returned unchanged",
			input: "http://[::1",
			want:  "http://[::1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeURL(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

// Test 10: substituteTemplate handles {1}..{10} without corruption.
func TestSubstituteTemplate(t *testing.T) {
	// matches[0] is the full match; matches[1..10] are the groups.
	matches := []string{
		"full", "g1", "g2", "g3", "g4", "g5", "g6", "g7", "g8", "g9", "g10",
	}
	require.Len(t, matches, 11)

	got := substituteTemplate("https://x/?a={1}&b={10}&c={2}", matches)
	assert.Equal(t, "https://x/?a=g1&b=g10&c=g2", got)

	// Out-of-range / unknown placeholders are left untouched.
	got = substituteTemplate("a={1}&z={99}", []string{"full", "v1"})
	assert.Equal(t, "a=v1&z={99}", got)

	// No placeholders → returned verbatim.
	assert.Equal(t, "https://x/static", substituteTemplate("https://x/static", matches))
}

// Test 11: buildPageURL behavior.
func TestBuildPageURL(t *testing.T) {
	// p == 1 → unchanged (string identity, no parse/re-encode).
	got, err := buildPageURL("https://x/list?foo=bar", 1)
	require.NoError(t, err)
	assert.Equal(t, "https://x/list?foo=bar", got)

	// p == 2 → page=2 added.
	got, err = buildPageURL("https://x/list?foo=bar", 2)
	require.NoError(t, err)
	u, err := url.Parse(got)
	require.NoError(t, err)
	assert.Equal(t, "2", u.Query().Get("page"))
	assert.Equal(t, "bar", u.Query().Get("foo"))

	// Existing page=1 → replaced with page=2.
	got, err = buildPageURL("https://x/list?page=1&foo=bar", 3)
	require.NoError(t, err)
	u, err = url.Parse(got)
	require.NoError(t, err)
	assert.Equal(t, "3", u.Query().Get("page"))
	assert.Equal(t, "bar", u.Query().Get("foo"))
}

// Test 12: multi-page fetch — second request carries page=2, items from both
// pages are returned, and a row shared across pages is deduped.
func TestHTMLListSource_MultiPage(t *testing.T) {
	// Shared row id=10 appears on both pages.
	page1 := `<!DOCTYPE html><html><body>
<div class="row"><a href="/view?id=10"><h3>공유 항목</h3></a></div>
<div class="row"><a href="/view?id=1"><h3>1페이지 항목 A</h3></a></div>
</body></html>`
	page2 := `<!DOCTYPE html><html><body>
<div class="row"><a href="/view?id=10"><h3>공유 항목</h3></a></div>
<div class="row"><a href="/view?id=2"><h3>2페이지 항목 B</h3></a></div>
</body></html>`

	var requestedURLs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedURLs = append(requestedURLs, r.URL.String())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Query().Get("page") == "2" {
			fmt.Fprint(w, page2)
		} else {
			fmt.Fprint(w, page1)
		}
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:   srv.URL,
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 2,
		MinItems: 1,
	}

	src := NewHTMLListSource("multipage-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	items, err := src.Fetch(context.Background())
	require.NoError(t, err)

	// Two requests; second one has page=2.
	require.Len(t, requestedURLs, 2)
	assert.NotContains(t, requestedURLs[0], "page=2")
	assert.Contains(t, requestedURLs[1], "page=2")

	// Shared + A + B = 3 unique items (shared row deduped across pages).
	require.Len(t, items, 3)
	titles := []string{items[0].Title, items[1].Title, items[2].Title}
	assert.Contains(t, titles, "공유 항목")
	assert.Contains(t, titles, "1페이지 항목 A")
	assert.Contains(t, titles, "2페이지 항목 B")

	// "공유 항목" appears exactly once.
	count := 0
	for _, tt := range titles {
		if tt == "공유 항목" {
			count++
		}
	}
	assert.Equal(t, 1, count, "shared row should be deduped across pages")
}

// Test 13 (fix #1): EUC-KR encoded pages are decoded correctly.
// Serves a fixture with Content-Type: text/html; charset=euc-kr whose body is
// EUC-KR-encoded HTML. Asserts that the parsed title is the original Korean string.
func TestHTMLListSource_EUCKRCharset(t *testing.T) {
	const koreanTitle = "한글 제목 테스트"
	const itemLink = "/view?id=42"

	// Build the HTML template in UTF-8, then encode to EUC-KR.
	utf8HTML := fmt.Sprintf(`<!DOCTYPE html><html><head><meta charset="euc-kr"></head><body>
<div class="row">
  <a href="%s"><h3>%s</h3></a>
</div>
</body></html>`, itemLink, koreanTitle)

	enc := korean.EUCKR.NewEncoder()
	eucBytes, _, err := transform.Bytes(enc, []byte(utf8HTML))
	require.NoError(t, err, "encode to EUC-KR")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=euc-kr")
		w.WriteHeader(http.StatusOK)
		w.Write(eucBytes)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:   srv.URL,
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("euckr-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, koreanTitle, items[0].Title, "EUC-KR title should be correctly decoded")
}

// Test 14 (fix #1, UTF-8 still works): a UTF-8 page with explicit charset header
// continues to parse correctly.
func TestHTMLListSource_UTF8CharsetStillWorks(t *testing.T) {
	const title = "UTF-8 제목"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!DOCTYPE html><html><body>
<div class="row"><a href="/view?id=1"><h3>%s</h3></a></div>
</body></html>`, title)
	}))
	defer srv.Close()

	spec := config.HTMLListSpec{
		URL:   srv.URL,
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("utf8-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, title, items[0].Title)
}

// Test 15 (fix #2): relative links are resolved against the post-redirect URL.
// GET /a → 302 to /b/list; fixture at /b/list has a relative link "item.php?id=7".
// The resolved link should be <server>/b/item.php?id=7, not <server>/item.php?id=7.
func TestHTMLListSource_RedirectBaseURL(t *testing.T) {
	var serverURL string // filled in after srv creation

	listHTML := `<!DOCTYPE html><html><body>
<div class="row"><a href="item.php?id=7"><h3>리다이렉트 테스트</h3></a></div>
</body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			http.Redirect(w, r, serverURL+"/b/list", http.StatusFound)
		case "/b/list":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, listHTML)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	spec := config.HTMLListSpec{
		URL:   srv.URL + "/a",
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("redirect-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond

	items, err := src.Fetch(context.Background())
	require.NoError(t, err)
	require.Len(t, items, 1)

	// Link must be resolved against /b/list, not /a.
	wantLink := srv.URL + "/b/item.php?id=7"
	assert.Equal(t, wantLink, items[0].Link,
		"relative link should be resolved against post-redirect URL /b/list")
}

// Test 16 (fix #3): rows with javascript: links are skipped and a WARN is logged.
func TestHTMLListSource_JavascriptLinkSkipped(t *testing.T) {
	fixtureHTML := `<!DOCTYPE html><html><body>
<div class="row"><a href="javascript:go_view(1);"><h3>자바스크립트 링크</h3></a></div>
<div class="row"><a href="/view?id=2"><h3>정상 링크</h3></a></div>
</body></html>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, fixtureHTML)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	spec := config.HTMLListSpec{
		URL:   srv.URL,
		Row:   ".row",
		Title: "h3",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}

	src := NewHTMLListSource("scheme-test", spec)
	src.Client = srv.Client()
	src.RetryBase = time.Millisecond
	src.Logger = logger

	items, err := src.Fetch(context.Background())
	require.NoError(t, err, "Fetch should not error — valid row still returned")
	require.Len(t, items, 1, "only the valid row should be returned")
	assert.Equal(t, "정상 링크", items[0].Title)

	logOutput := buf.String()
	assert.Contains(t, logOutput, "WARN")
	assert.Contains(t, strings.ToLower(logOutput), "scheme")
}
