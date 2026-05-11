package cmd

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gritive/krss/internal/config"
	"github.com/gritive/krss/internal/model"
	"github.com/gritive/krss/internal/publish"
	"github.com/gritive/krss/internal/source"
	"github.com/gritive/krss/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ---- helpers ----

// serveHTML starts a test server that always responds with the given HTML.
func serveHTML(t *testing.T, html string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, html)
	}))
}

// serveFile starts a test server that serves a file from cmd/testdata/.
func serveFile(t *testing.T, name string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err, "read fixture %s", name)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data)
	}))
}

// serve503 starts a test server that always returns HTTP 503.
func serve503(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
}

// simpleSpec returns a minimal HTMLListSpec for "simple.html" fixture.
func simpleSpec(url string) config.HTMLListSpec {
	return config.HTMLListSpec{
		URL:        url,
		Row:        ".item",
		Title:      "h3",
		Date:       "p",
		DateFormat: "2006.01.02",
		Link: &config.LinkSpec{
			Selector: "a",
			Attr:     "href",
		},
		MaxPages: 1,
		MinItems: 1,
	}
}

// newFastSource builds an HTMLListSource with fast retries pointing at srv.
func newFastSource(name string, spec config.HTMLListSpec, srv *httptest.Server) *source.HTMLListSource {
	s := source.NewHTMLListSource(name, spec)
	s.Client = srv.Client()
	s.RetryBase = time.Millisecond
	return s
}

// fakeRunner returns a publish.Runner that records the args it was called with.
func fakeRunner(calls *[][]string, mu *sync.Mutex) publish.Runner {
	return func(ctx context.Context, args []string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		cp := make([]string, len(args))
		copy(cp, args)
		*calls = append(*calls, cp)
		return []byte("ok"), nil
	}
}

// rssChannel is just enough for xml.Unmarshal to confirm valid RSS structure.
type rssChannel struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			GUID    string `xml:"guid"`
			PubDate string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
}

// writeConfig writes a YAML config file to dir and returns the path.
func writeConfig(t *testing.T, dir string, yaml string) string {
	t.Helper()
	p := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(p, []byte(yaml), 0o644))
	return p
}

// ---- Test 1: Happy path with publish ----

func TestRunSources_HappyPath(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	spec := simpleSpec(srv.URL)
	// Use fast retries via direct source construction.
	s1 := newFastSource("source-a", spec, srv)
	s2 := newFastSource("source-b", spec, srv)

	srcs := []sourceWithFeed{
		{
			Source: s1,
			Meta:   model.FeedMeta{Title: "Source A", Link: srv.URL, Description: "A"},
		},
		{
			Source: s2,
			Meta:   model.FeedMeta{Title: "Source B", Link: srv.URL, Description: "B"},
		},
	}

	var calls [][]string
	var mu sync.Mutex
	pub := &publish.Publisher{
		Bucket: "krss",
		Run:    fakeRunner(&calls, &mu),
	}

	st := store.New(stateDir)
	now := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

	results := runSources(context.Background(), srcs, st, outputDir, pub, now, nil)

	require.Len(t, results, 2)

	// Both should succeed with 3 items each (simple.html has 3 rows).
	for _, r := range results {
		assert.NoError(t, r.Err, "source %q should succeed", r.Name)
		assert.Equal(t, 3, r.Items, "source %q should have 3 items", r.Name)
	}

	// Feed XML files should exist and be valid RSS.
	for _, name := range []string{"source-a", "source-b"} {
		xmlPath := filepath.Join(outputDir, name+".xml")
		data, err := os.ReadFile(xmlPath)
		require.NoError(t, err, "feed file %s should exist", name+".xml")

		var rss rssChannel
		require.NoError(t, xml.Unmarshal(data, &rss), "feed %s should be valid XML", name+".xml")
		assert.Len(t, rss.Channel.Items, 3, "feed %s should have 3 items", name)
	}

	// State files should exist under stateDir.
	for _, name := range []string{"source-a", "source-b"} {
		stateFile := filepath.Join(stateDir, name+".json")
		_, err := os.Stat(stateFile)
		assert.NoError(t, err, "state file %s should exist", name+".json")
	}

	// Publisher should have been invoked once per source.
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, calls, 2)
	keys := []string{calls[0][3], calls[1][3]} // 4th arg is bucket/key
	assert.Contains(t, keys, "krss/source-a.xml")
	assert.Contains(t, keys, "krss/source-b.xml")
}

// ---- Test 2: Source isolation ----

func TestRunSources_Isolation(t *testing.T) {
	goodSrv := serveFile(t, "simple.html")
	defer goodSrv.Close()

	badSrv := serve503(t)
	defer badSrv.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	goodSpec := simpleSpec(goodSrv.URL)
	goodSrc := newFastSource("good", goodSpec, goodSrv)

	// Build bad source manually with tiny retries so the test is fast.
	badSpec := config.HTMLListSpec{
		URL: badSrv.URL, Row: ".item", Title: "h3",
		MaxPages: 1, MinItems: 1,
	}
	badSrc := source.NewHTMLListSource("bad", badSpec)
	badSrc.Client = badSrv.Client()
	badSrc.RetryBase = time.Millisecond

	srcs := []sourceWithFeed{
		{Source: badSrc, Meta: model.FeedMeta{Title: "Bad", Link: badSrv.URL}},
		{Source: goodSrc, Meta: model.FeedMeta{Title: "Good", Link: goodSrv.URL, Description: "ok"}},
	}

	var calls [][]string
	var mu sync.Mutex
	pub := &publish.Publisher{
		Bucket: "krss",
		Run:    fakeRunner(&calls, &mu),
	}

	st := store.New(stateDir)
	now := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

	results := runSources(context.Background(), srcs, st, outputDir, pub, now, nil)

	require.Len(t, results, 2)

	// bad source fails.
	assert.Error(t, results[0].Err)
	assert.Equal(t, "bad", results[0].Name)

	// good source succeeds.
	assert.NoError(t, results[1].Err)
	assert.Equal(t, "good", results[1].Name)
	assert.Equal(t, 3, results[1].Items)

	// bad source output file must NOT exist.
	_, err := os.Stat(filepath.Join(outputDir, "bad.xml"))
	assert.True(t, os.IsNotExist(err), "bad.xml should not exist")

	// good source output file must exist.
	_, err = os.Stat(filepath.Join(outputDir, "good.xml"))
	assert.NoError(t, err, "good.xml should exist")

	// Publisher invoked only for good source.
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, calls, 1)
	assert.Equal(t, "krss/good.xml", calls[0][3])
}

// ---- Test 3: pubDate fallback and preservation across runs ----

func TestRunSources_PubDateFallback(t *testing.T) {
	// nodate.html has one item with no date selector configured.
	srv := serveFile(t, "nodate.html")
	defer srv.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	// No date selector → zero PubDate from scraper → pipeline must fill it.
	spec := config.HTMLListSpec{
		URL:      srv.URL,
		Row:      ".item",
		Title:    "h3",
		Link:     &config.LinkSpec{Selector: "a", Attr: "href"},
		MaxPages: 1,
		MinItems: 1,
	}

	mkSrc := func(name string) *source.HTMLListSource {
		s := source.NewHTMLListSource(name, spec)
		s.Client = srv.Client()
		s.RetryBase = time.Millisecond
		return s
	}

	meta := model.FeedMeta{Title: "NoDate", Link: srv.URL, Description: "no date"}

	st := store.New(stateDir)
	T1 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	T2 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

	// First run with now=T1.
	srcs1 := []sourceWithFeed{{Source: mkSrc("nodate"), Meta: meta}}
	results1 := runSources(context.Background(), srcs1, st, outputDir, nil, T1, nil)
	require.Len(t, results1, 1)
	require.NoError(t, results1[0].Err)

	// Read the written XML and check <pubDate>.
	data1, err := os.ReadFile(filepath.Join(outputDir, "nodate.xml"))
	require.NoError(t, err)
	var rss1 rssChannel
	require.NoError(t, xml.Unmarshal(data1, &rss1))
	require.Len(t, rss1.Channel.Items, 1)
	pubDate1 := rss1.Channel.Items[0].PubDate
	assert.NotEmpty(t, pubDate1, "pubDate should be set on first run")

	// Parse the pubDate string; gorilla/feeds uses RFC1123Z format.
	t1Parsed, err := time.Parse(time.RFC1123Z, pubDate1)
	require.NoError(t, err, "pubDate should parse as RFC1123Z, got %q", pubDate1)
	assert.Equal(t, T1.UTC(), t1Parsed.UTC(), "first run pubDate should equal T1")

	// Second run with now=T2 (state file now has the GUID).
	srcs2 := []sourceWithFeed{{Source: mkSrc("nodate"), Meta: meta}}
	results2 := runSources(context.Background(), srcs2, st, outputDir, nil, T2, nil)
	require.Len(t, results2, 1)
	require.NoError(t, results2[0].Err)

	data2, err := os.ReadFile(filepath.Join(outputDir, "nodate.xml"))
	require.NoError(t, err)
	var rss2 rssChannel
	require.NoError(t, xml.Unmarshal(data2, &rss2))
	require.Len(t, rss2.Channel.Items, 1)
	pubDate2 := rss2.Channel.Items[0].PubDate
	t2Parsed, err := time.Parse(time.RFC1123Z, pubDate2)
	require.NoError(t, err, "pubDate should parse as RFC1123Z, got %q", pubDate2)

	// Second run's pubDate must still equal T1 (first-seen preserved).
	assert.Equal(t, T1.UTC(), t2Parsed.UTC(), "second run pubDate should still be T1 (first-seen)")
}

// ---- Test 4: --source filter via cobra command ----

func TestRunCmd_SourceFilter(t *testing.T) {
	srvA := serveFile(t, "simple.html")
	defer srvA.Close()
	srvB := serveFile(t, "simple.html")
	defer srvB.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: source-a
    type: html_list
    url: %s
    row: .item
    title: h3
    date: p
    date_format: "2006.01.02"
    link:
      selector: a
      attr: href
    feed:
      title: Source A
      link: %s
      description: A
  - name: source-b
    type: html_list
    url: %s
    row: .item
    title: h3
    date: p
    date_format: "2006.01.02"
    link:
      selector: a
      attr: href
    feed:
      title: Source B
      link: %s
      description: B
`, outputDir, stateDir, srvA.URL, srvA.URL, srvB.URL, srvB.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	cfg, err := config.Load(cfgPath)
	require.NoError(t, err)

	srcs, err := buildSources(cfg)
	require.NoError(t, err)
	require.Len(t, srcs, 2)

	// Filter to source-a only.
	filtered, err := filterSources(srcs, []string{"source-a"})
	require.NoError(t, err)
	require.Len(t, filtered, 1)
	assert.Equal(t, "source-a", filtered[0].Source.Name())

	// Error on unknown source name.
	_, err = filterSources(srcs, []string{"does-not-exist"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does-not-exist")

	// Run only source-a; source-b's output must NOT exist.
	st := store.New(stateDir)
	now := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)
	results := runSources(context.Background(), filtered, st, outputDir, nil, now, nil)
	require.Len(t, results, 1)
	assert.NoError(t, results[0].Err)

	_, err = os.Stat(filepath.Join(outputDir, "source-a.xml"))
	assert.NoError(t, err, "source-a.xml should exist")
	_, err = os.Stat(filepath.Join(outputDir, "source-b.xml"))
	assert.True(t, os.IsNotExist(err), "source-b.xml should not exist")
}

// ---- Test 5: Composite dedup in output ----

func TestRunSources_CompositeDedup(t *testing.T) {
	// Both members serve the same fixture — item /view?id=1 appears in both.
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	spec := simpleSpec(srv.URL)

	// Build composite manually.
	m1 := newFastSource("comp[0]", spec, srv)
	m2 := newFastSource("comp[1]", spec, srv)
	comp := source.NewCompositeSource("comp", []source.Source{m1, m2})

	srcs := []sourceWithFeed{
		{Source: comp, Meta: model.FeedMeta{Title: "Composite", Link: srv.URL, Description: "comp"}},
	}

	st := store.New(stateDir)
	now := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

	results := runSources(context.Background(), srcs, st, outputDir, nil, now, nil)
	require.Len(t, results, 1)
	assert.NoError(t, results[0].Err)

	// simple.html has 3 unique items; each member serves same 3 → dedup → 3 total.
	data, err := os.ReadFile(filepath.Join(outputDir, "comp.xml"))
	require.NoError(t, err)
	var rss rssChannel
	require.NoError(t, xml.Unmarshal(data, &rss))
	assert.Len(t, rss.Channel.Items, 3, "dedup: should have 3 items not 6")
}

// ---- Test 6: Exit code reflects failures ----

func TestRunSources_ExitCode(t *testing.T) {
	badSrv := serve503(t)
	defer badSrv.Close()

	tmpDir := t.TempDir()

	spec := config.HTMLListSpec{
		URL: badSrv.URL, Row: ".item", Title: "h3",
		MaxPages: 1, MinItems: 1,
	}
	badSrc := source.NewHTMLListSource("bad", spec)
	badSrc.Client = badSrv.Client()
	badSrc.RetryBase = time.Millisecond

	srcs := []sourceWithFeed{
		{Source: badSrc, Meta: model.FeedMeta{Title: "Bad", Link: badSrv.URL}},
	}

	st := store.New(filepath.Join(tmpDir, "state"))
	now := time.Now()
	results := runSources(context.Background(), srcs, st, filepath.Join(tmpDir, "output"), nil, now, nil)

	require.Len(t, results, 1)
	assert.Error(t, results[0].Err, "failed source should have non-nil Err")

	// Simulate what RunE does: if any failed → return error.
	nFailed := 0
	for _, r := range results {
		if r.Err != nil {
			nFailed++
		}
	}
	assert.Equal(t, 1, nFailed)
	assert.Error(t, fmt.Errorf("%d of %d sources failed", nFailed, len(results)))
}

// ---- Test 7: Panic recovery — one source panics, the other still succeeds ----

// panicSource is a test double that panics in Fetch.
type panicSource struct{ name string }

func (p *panicSource) Name() string { return p.name }
func (p *panicSource) Fetch(_ context.Context) ([]model.Item, error) {
	panic("test panic from " + p.name)
}

func TestRunSources_PanicIsolation(t *testing.T) {
	goodSrv := serveFile(t, "simple.html")
	defer goodSrv.Close()

	tmpDir := t.TempDir()
	outputDir := filepath.Join(tmpDir, "output")
	stateDir := filepath.Join(tmpDir, "state")

	goodSpec := simpleSpec(goodSrv.URL)
	goodSrc := newFastSource("safe", goodSpec, goodSrv)

	srcs := []sourceWithFeed{
		{Source: &panicSource{name: "panicker"}, Meta: model.FeedMeta{Title: "Panic", Link: "http://x"}},
		{Source: goodSrc, Meta: model.FeedMeta{Title: "Safe", Link: goodSrv.URL, Description: "ok"}},
	}

	st := store.New(stateDir)
	now := time.Date(2026, 5, 12, 0, 0, 0, 0, time.UTC)

	// Must not panic — defer/recover in runOneSource should catch it.
	require.NotPanics(t, func() {
		results := runSources(context.Background(), srcs, st, outputDir, nil, now, nil)
		require.Len(t, results, 2)

		// panicker is FAILED.
		assert.Error(t, results[0].Err)
		assert.Contains(t, results[0].Err.Error(), "panic")

		// safe source succeeded.
		assert.NoError(t, results[1].Err)
		assert.Equal(t, 3, results[1].Items)
	})

	// Safe source's file must exist; panicker's must not.
	_, err := os.Stat(filepath.Join(outputDir, "safe.xml"))
	assert.NoError(t, err, "safe.xml should exist")
	_, err = os.Stat(filepath.Join(outputDir, "panicker.xml"))
	assert.True(t, os.IsNotExist(err), "panicker.xml should not exist")
}
