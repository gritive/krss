package source

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/gritive/krss/internal/config"
	"github.com/gritive/krss/internal/model"
	"golang.org/x/net/html/charset"
)

// kst is the Korea Standard Time zone (UTC+9).
var kst = time.FixedZone("KST", 9*3600)

// HTMLListSource scrapes a single HTML listing page and returns []model.Item.
// It is constructed from a name and an already-normalized config.HTMLListSpec.
type HTMLListSource struct {
	name string
	spec config.HTMLListSpec

	// Injectable for testing.
	Client    *http.Client
	Logger    *slog.Logger
	RetryBase time.Duration // default ~1s
}

// NewHTMLListSource creates a new HTMLListSource with the given name and spec.
func NewHTMLListSource(name string, spec config.HTMLListSpec) *HTMLListSource {
	return &HTMLListSource{
		name: name,
		spec: spec,
	}
}

// Name returns the configured source name.
func (s *HTMLListSource) Name() string {
	return s.name
}

// client returns the HTTP client to use, defaulting to a 30s-timeout client.
func (s *HTMLListSource) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// logger returns the logger to use, defaulting to slog.Default().
func (s *HTMLListSource) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

// retryBase returns the retry backoff base duration, defaulting to 1s.
func (s *HTMLListSource) retryBase() time.Duration {
	if s.RetryBase > 0 {
		return s.RetryBase
	}
	return time.Second
}

// Fetch fetches all items by scraping up to spec.MaxPages pages.
func (s *HTMLListSource) Fetch(ctx context.Context) ([]model.Item, error) {
	spec := s.spec

	// Compile the extract regexp once (outside row loop).
	var extractRe *regexp.Regexp
	if spec.Link != nil && spec.Link.Extract != "" {
		var err error
		extractRe, err = regexp.Compile(spec.Link.Extract)
		if err != nil {
			return nil, fmt.Errorf("source %q: link extract regexp %q: %w", s.name, spec.Link.Extract, err)
		}
	}

	var allItems []model.Item

	for p := 1; p <= spec.MaxPages; p++ {
		pageURL, err := buildPageURL(spec.URL, p)
		if err != nil {
			return nil, fmt.Errorf("source %q: build page URL for page %d: %w", s.name, p, err)
		}

		resp, err := s.fetchPage(ctx, pageURL)
		if err != nil {
			return nil, err
		}

		// Fix #5: limit body size to 20 MB to guard against gzip-bombs / hostile pages.
		limited := io.LimitReader(resp.Body, 20<<20)

		// Fix #1: decode charset-encoded bodies (e.g. EUC-KR) before parsing.
		// Falls back to the original reader on error rather than failing the fetch.
		contentType := resp.Header.Get("Content-Type")
		bodyReader, charsetErr := charset.NewReader(limited, contentType)
		if charsetErr != nil {
			s.logger().Warn("charset detection failed, using raw reader", "source", s.name, "err", charsetErr)
			bodyReader = limited
		}

		// Fix #2: use the post-redirect URL as base for relative-link resolution.
		finalURLStr := resp.Request.URL.String()

		items, err := s.parseItems(bodyReader, finalURLStr, extractRe)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("source %q: parse page %d: %w", s.name, p, err)
		}

		allItems = append(allItems, items...)
	}

	allItems = dedupByGUID(allItems)

	if len(allItems) < spec.MinItems {
		return nil, fmt.Errorf(
			"source %q: scraped %d items, want >= %d (row selector %q matched too few — site markup may have changed)",
			s.name, len(allItems), spec.MinItems, spec.Row,
		)
	}

	return allItems, nil
}

// buildPageURL returns the URL for the given page number.
// For p == 1, it returns the URL as-is.
// For p > 1, it sets/replaces the "page" query parameter.
//
// The "page" parameter name is coupled with normalizeURL, which strips the
// same parameter so GUIDs stay stable across pagination — keep them in sync.
func buildPageURL(rawURL string, p int) (string, error) {
	if p == 1 {
		return rawURL, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("page", strconv.Itoa(p))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// fetchPage performs an HTTP GET with retry and returns the full response.
// The caller is responsible for closing resp.Body.
// resp.Request.URL is the post-redirect URL, suitable as a base for resolving
// relative links (fix #2).
func (s *HTMLListSource) fetchPage(ctx context.Context, pageURL string) (*http.Response, error) {
	const maxAttempts = 3
	base := s.retryBase()

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := base * time.Duration(1<<(attempt-1)) // base, 2*base
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, fmt.Errorf("source %q: %w", s.name, ctx.Err())
			case <-timer.C:
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, fmt.Errorf("source %q: build request: %w", s.name, err)
		}
		req.Header.Set("User-Agent", "krss/1.0 (+https://github.com/gritive/krss)")

		resp, err := s.client().Do(req)
		if err != nil {
			lastErr = err
			continue // retry on network/timeout error
		}

		if resp.StatusCode >= 500 {
			// Read and discard body before retry to allow connection reuse.
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, pageURL)
			continue // retry on 5xx
		}

		if resp.StatusCode >= 400 {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			return nil, fmt.Errorf("source %q: HTTP %d from %s", s.name, resp.StatusCode, pageURL)
		}

		return resp, nil
	}

	return nil, fmt.Errorf("source %q: all %d attempts failed for %s: %w", s.name, maxAttempts, pageURL, lastErr)
}

// parseItems parses the HTML body and extracts items per the spec.
// extractRe is the pre-compiled extract regexp (may be nil).
// pageURLStr is the raw page URL string used for resolving relative links.
func (s *HTMLListSource) parseItems(body io.Reader, pageURLStr string, extractRe *regexp.Regexp) ([]model.Item, error) {
	spec := s.spec
	log := s.logger()

	pageURL, err := url.Parse(pageURLStr)
	if err != nil {
		return nil, fmt.Errorf("parse page URL %q: %w", pageURLStr, err)
	}

	doc, err := goquery.NewDocumentFromReader(body)
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}

	var items []model.Item

	doc.Find(spec.Row).Each(func(_ int, row *goquery.Selection) {
		// --- Title ---
		title := strings.TrimSpace(row.Find(spec.Title).First().Text())
		if title == "" {
			log.Warn("row missing title", "source", s.name)
			return
		}

		// --- Link ---
		var linkNode *goquery.Selection
		if spec.Link != nil && spec.Link.Selector != "" {
			linkNode = row.Find(spec.Link.Selector).First()
		} else {
			linkNode = row
		}

		attr := "href"
		if spec.Link != nil && spec.Link.Attr != "" {
			attr = spec.Link.Attr
		}

		raw := linkNode.AttrOr(attr, "")
		if raw == "" {
			log.Warn("row missing link", "source", s.name, "title", title)
			return
		}

		var detailURL string
		if extractRe != nil {
			matches := extractRe.FindStringSubmatch(raw)
			if matches == nil {
				log.Warn("link did not match extract pattern", "source", s.name, "raw", raw, "pattern", spec.Link.Extract)
				return
			}
			detailURL = substituteTemplate(spec.Link.Template, matches)
		} else {
			// Resolve relative link against page URL.
			resolved, err := pageURL.Parse(raw)
			if err != nil {
				log.Warn("could not resolve link", "source", s.name, "raw", raw, "err", err)
				return
			}
			detailURL = resolved.String()
		}

		// Fix #3: reject non-http(s) schemes (javascript:, data:, mailto:, etc.).
		if parsedLink, err := url.Parse(detailURL); err == nil {
			scheme := strings.ToLower(parsedLink.Scheme)
			if scheme != "http" && scheme != "https" {
				log.Warn("link has unsupported scheme", "source", s.name, "scheme", scheme, "url", detailURL)
				return
			}
		}

		// --- PubDate ---
		var pubDate time.Time
		if spec.Date != "" {
			dateText := strings.TrimSpace(row.Find(spec.Date).First().Text())
			if dateText == "" {
				log.Warn("date parse failed for empty date text", "source", s.name, "layout", spec.DateFormat)
			} else {
				parsed, err := time.ParseInLocation(spec.DateFormat, dateText, kst)
				if err != nil {
					log.Warn("date parse failed", "source", s.name, "text", dateText, "layout", spec.DateFormat, "err", err)
				} else {
					pubDate = parsed
				}
			}
		}

		// --- Description ---
		// Intentionally the whole row's visible text (title + date + the rest),
		// whitespace-collapsed. v1 has no separate description selector — don't
		// "fix" this to be title-only.
		description := strings.Join(strings.Fields(row.Text()), " ")

		// --- GUID ---
		guid := normalizeURL(detailURL)

		items = append(items, model.Item{
			Title:       title,
			Link:        detailURL,
			Description: description,
			PubDate:     pubDate,
			GUID:        guid,
			Categories:  nil,
		})
	})

	return items, nil
}

// substituteTemplate replaces {1}, {2}, ... placeholders in tmpl with the
// corresponding regexp submatches (matches[1], matches[2], ...). It does a
// single pass so that {10} is not corrupted by an earlier {1} substitution.
func substituteTemplate(tmpl string, matches []string) string {
	return placeholderRe.ReplaceAllStringFunc(tmpl, func(ph string) string {
		// ph is like "{3}"; parse the index between the braces.
		n, err := strconv.Atoi(ph[1 : len(ph)-1])
		if err != nil || n < 1 || n >= len(matches) {
			return ph // leave unknown / out-of-range placeholders untouched
		}
		return matches[n]
	})
}

// placeholderRe matches {N} template placeholders (N a positive integer).
var placeholderRe = regexp.MustCompile(`\{(\d+)\}`)

// normalizeURL produces a stable GUID from a URL by sorting query parameters
// by key and dropping the "page" parameter. If the URL cannot be parsed,
// it is returned unchanged.
func normalizeURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	q := u.Query()
	// Drop "page" so GUIDs are stable across pagination. The parameter name
	// is coupled with buildPageURL, which sets the same one — keep in sync.
	q.Del("page")

	// Sort keys and re-encode deterministically.
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}

	u.RawQuery = strings.Join(parts, "&")
	return u.String()
}
