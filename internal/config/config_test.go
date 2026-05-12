package config_test

import (
	"strings"
	"testing"

	"github.com/gritive/krss/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// loadFromString runs the real Parse pipeline (parse → defaults → validate) on
// a YAML string, for use in negative tests.
func loadFromString(t *testing.T, s string) (*config.Config, error) {
	t.Helper()
	return config.Parse([]byte(s))
}

// TestLoad_ValidYAML checks that the testdata/valid.yaml loads successfully and
// that the parsed structure matches expectations.
func TestLoad_ValidYAML(t *testing.T) {
	cfg, err := config.Load("testdata/valid.yaml")
	require.NoError(t, err)
	require.NotNil(t, cfg)

	assert.Equal(t, "/var/lib/krss/feeds", cfg.OutputDir)
	assert.Equal(t, "/var/lib/krss/state", cfg.StateDir)
	require.Len(t, cfg.Sources, 2)

	// kstartup — composite
	kstartup := cfg.Sources[0]
	assert.Equal(t, "kstartup", kstartup.Name)
	assert.Equal(t, "composite", kstartup.Type)
	assert.Equal(t, "K-Startup 사업공고", kstartup.Feed.Title)
	require.NotNil(t, kstartup.MemberDefaults)
	assert.Len(t, kstartup.Members, 2)

	// member_defaults is left raw — the YAML sets neither max_pages/min_items
	// nor link.attr; defaulting happens in MemberSpec post-merge.
	assert.Equal(t, 0, kstartup.MemberDefaults.MaxPages)
	assert.Equal(t, 0, kstartup.MemberDefaults.MinItems)
	require.NotNil(t, kstartup.MemberDefaults.Link)
	assert.Equal(t, "", kstartup.MemberDefaults.Link.Attr)

	// The effective spec for a member has the defaults filled in.
	km0 := kstartup.MemberSpec(0)
	assert.Equal(t, 1, km0.MaxPages)
	assert.Equal(t, 1, km0.MinItems)
	require.NotNil(t, km0.Link)
	assert.Equal(t, "href", km0.Link.Attr)

	// tips — html_list
	tips := cfg.Sources[1]
	assert.Equal(t, "tips", tips.Name)
	assert.Equal(t, "html_list", tips.Type)
	assert.Equal(t, "TIPS 공고", tips.Feed.Title)

	// Defaults applied to html_list spec.
	assert.Equal(t, 1, tips.MaxPages)
	assert.Equal(t, 1, tips.MinItems)

	// bare-string link: "td.title a" → {Selector: "td.title a", Attr: "href"}
	require.NotNil(t, tips.Link)
	assert.Equal(t, &config.LinkSpec{
		Selector: "td.title a",
		Attr:     "href",
	}, tips.Link)
}

// TestLoad_CompositeMemberMerge checks that MemberSpec correctly merges
// member_defaults and per-member overrides.
func TestLoad_CompositeMemberMerge(t *testing.T) {
	cfg, err := config.Load("testdata/valid.yaml")
	require.NoError(t, err)

	kstartup := cfg.Sources[0]

	// Member 0: no overrides — should inherit everything from member_defaults.
	m0 := kstartup.MemberSpec(0)
	assert.Equal(t, "https://www.k-startup.go.kr/web/contents/bizpbanc-ongoing.do?page=1&pbancClssCd=PBC010", m0.URL)
	assert.Equal(t, ".list-item", m0.Row)
	assert.Equal(t, "h3", m0.Title)
	assert.Equal(t, "p:nth-of-type(1)", m0.Date)
	assert.Equal(t, "2006.01.02", m0.DateFormat)
	require.NotNil(t, m0.Link)
	assert.Equal(t, "a", m0.Link.Selector)

	// Member 1: different URL but otherwise same defaults.
	m1 := kstartup.MemberSpec(1)
	assert.Equal(t, "https://www.k-startup.go.kr/web/contents/bizpbanc-ongoing.do?page=1&pbancClssCd=PBC020", m1.URL)
	assert.Equal(t, ".list-item", m1.Row)
}

// TestLoad_CompositeMemberOverride checks that a member-level override wins over member_defaults.
func TestLoad_CompositeMemberOverride(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: comp
    feed:
      title: "Test"
    type: composite
    member_defaults:
      row: ".default-row"
      title: "h3"
      date: ""
    members:
      - url: "https://example.com/a"
      - url: "https://example.com/b"
        row: ".override-row"
        title: "h4"
`
	cfg, err := loadFromString(t, src)
	require.NoError(t, err)

	comp := cfg.Sources[0]
	// Member 0: no overrides
	m0 := comp.MemberSpec(0)
	assert.Equal(t, ".default-row", m0.Row)
	assert.Equal(t, "h3", m0.Title)

	// Member 1: row and title overridden
	m1 := comp.MemberSpec(1)
	assert.Equal(t, ".override-row", m1.Row)
	assert.Equal(t, "h4", m1.Title)
}

// TestLoad_CompositeNoMemberDefaults checks that a composite source without a
// member_defaults block still gets max_pages/min_items defaulted on each
// member's effective spec.
func TestLoad_CompositeNoMemberDefaults(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: comp
    feed:
      title: "Test"
    type: composite
    members:
      - url: "https://example.com/a"
        row: ".row"
        title: "h3"
      - url: "https://example.com/b"
        row: ".row"
        title: "h3"
        link:
          selector: "a"
`
	cfg, err := loadFromString(t, src)
	require.NoError(t, err)

	comp := cfg.Sources[0]
	require.Nil(t, comp.MemberDefaults)

	m0 := comp.MemberSpec(0)
	assert.Equal(t, 1, m0.MaxPages)
	assert.Equal(t, 1, m0.MinItems)

	m1 := comp.MemberSpec(1)
	assert.Equal(t, 1, m1.MaxPages)
	assert.Equal(t, 1, m1.MinItems)
	require.NotNil(t, m1.Link)
	assert.Equal(t, "href", m1.Link.Attr) // link.attr defaulted post-merge
}

// TestLoad_FileNotFound checks that Load returns an error for a missing file.
func TestLoad_FileNotFound(t *testing.T) {
	_, err := config.Load("testdata/nonexistent.yaml")
	require.Error(t, err)
}

// TestValidate_MissingOutputDir checks the error for a missing output_dir.
func TestValidate_MissingOutputDir(t *testing.T) {
	const src = `
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "output_dir")
}

// TestValidate_DuplicateSourceNames checks the duplicate name error.
func TestValidate_DuplicateSourceNames(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: dup
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
  - name: dup
    feed:
      title: "T2"
    type: html_list
    url: "https://example.com/2"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "dup")
	assert.ErrorContains(t, err, "duplicate")
	assert.ErrorContains(t, err, "source[1]")
}

// TestValidate_HTMLList_MissingURL checks that html_list requires url.
func TestValidate_HTMLList_MissingURL(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "url")
}

// TestValidate_HTMLList_MissingRow checks that html_list requires row.
func TestValidate_HTMLList_MissingRow(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "row")
}

// TestValidate_HTMLList_MissingTitle checks that html_list requires title.
func TestValidate_HTMLList_MissingTitle(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "title")
}

// TestValidate_HTMLList_DateWithoutFormat checks that date requires date_format.
func TestValidate_HTMLList_DateWithoutFormat(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    date: "span.date"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "date")
	assert.ErrorContains(t, err, "date_format")
}

// TestValidate_Composite_ZeroMembers checks that composite requires at least one member.
func TestValidate_Composite_ZeroMembers(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: comp
    feed:
      title: "T"
    type: composite
    member_defaults:
      row: ".row"
      title: "h3"
    members: []
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "comp"`)
	assert.ErrorContains(t, err, "member")
}

// TestValidate_Composite_MemberMissingTitle checks that a composite member
// that lacks title (even after merge) is invalid.
func TestValidate_Composite_MemberMissingTitle(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: comp
    feed:
      title: "T"
    type: composite
    member_defaults:
      row: ".row"
    members:
      - url: "https://example.com"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "comp"`)
	assert.ErrorContains(t, err, "title")
}

// TestValidate_Link_ExtractWithoutTemplate checks the extract/template pairing rule.
func TestValidate_Link_ExtractWithoutTemplate(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    link:
      selector: "a"
      extract: "id=(\\d+)"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "extract")
	assert.ErrorContains(t, err, "template")
}

// TestValidate_MultipleErrors checks that multiple errors are collected and all reported.
func TestValidate_MultipleErrors(t *testing.T) {
	const src = `
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	// Both output_dir and state_dir missing.
	assert.ErrorContains(t, err, "output_dir")
	assert.ErrorContains(t, err, "state_dir")
	// errors.Join puts each error on its own line; expect at least 2.
	assert.GreaterOrEqual(t, strings.Count(err.Error(), "\n")+1, 2)
}

// TestParse_UnknownTopLevelKey checks that a bogus top-level key is rejected.
func TestParse_UnknownTopLevelKey(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
bogus_top_level: nope
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "bogus_top_level")
}

// TestParse_UnknownSourceKey checks that a bogus key under a source is rejected.
func TestParse_UnknownSourceKey(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row_selector: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "row_selector")
}

// TestValidate_HTMLList_RejectsMembers checks that an html_list source using
// members/member_defaults is rejected.
func TestValidate_HTMLList_RejectsMembers(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    members:
      - url: "https://example.com/x"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "members")
}

// TestValidate_Composite_RejectsInlineFetchFields checks that a composite source
// with top-level fetch-spec fields is rejected.
func TestValidate_Composite_RejectsInlineFetchFields(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: comp
    feed:
      title: "T"
    type: composite
    url: "https://example.com"
    member_defaults:
      row: ".row"
      title: "h3"
    members:
      - url: "https://example.com/a"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "comp"`)
	assert.ErrorContains(t, err, "composite type does not use")
}

// TestPublish_ParsesCorrectly checks that a publish: block parses into cfg.Publish.
func TestPublish_ParsesCorrectly(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
publish:
  account_id: "abc123"
  bucket: my-bucket
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	cfg, err := loadFromString(t, src)
	require.NoError(t, err)
	assert.Equal(t, "abc123", cfg.Publish.AccountID)
	assert.Equal(t, "my-bucket", cfg.Publish.Bucket)
}

// TestPublish_MissingAccountID checks that a publish: block with only bucket errors.
func TestPublish_MissingAccountID(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
publish:
  bucket: my-bucket
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "publish:")
	assert.ErrorContains(t, err, "account_id")
}

// TestPublish_MissingBucket checks that a publish: block with only account_id errors.
func TestPublish_MissingBucket(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
publish:
  account_id: "abc123"
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, "publish:")
	assert.ErrorContains(t, err, "bucket")
}

// TestPublish_Absent checks that omitting the publish: block entirely is valid.
func TestPublish_Absent(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
`
	cfg, err := loadFromString(t, src)
	require.NoError(t, err)
	assert.Equal(t, "", cfg.Publish.AccountID)
	assert.Equal(t, "", cfg.Publish.Bucket)
}

// TestLinkSpec_BareString verifies that a bare string link parses to {Selector: ...}.
func TestLinkSpec_BareString(t *testing.T) {
	input := `link: "td.title a"`
	type wrapper struct {
		Link *config.LinkSpec `yaml:"link"`
	}
	var w wrapper
	err := yaml.Unmarshal([]byte(input), &w)
	require.NoError(t, err)
	require.NotNil(t, w.Link)
	assert.Equal(t, "td.title a", w.Link.Selector)
	assert.Equal(t, "", w.Link.Attr) // attr default not applied here — no config.Load call
}

// TestValidate_Link_PlaceholderOutOfRange checks that {N} referencing a group beyond
// the extract pattern's capture count is an error (fix #4).
func TestValidate_Link_PlaceholderOutOfRange(t *testing.T) {
	// extract has 1 capture group; template references {2} — should fail.
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    link:
      selector: "a"
      extract: 'go_view\((\d+)\)'
      template: "https://x/v?id={2}"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "{2}")
	assert.ErrorContains(t, err, "capture group")
}

// TestValidate_Link_PlaceholderValid checks that {1} with a 1-group extract is valid (fix #4).
func TestValidate_Link_PlaceholderValid(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    link:
      selector: "a"
      extract: 'go_view\((\d+)\)'
      template: "https://x/v?id={1}"
`
	_, err := loadFromString(t, src)
	require.NoError(t, err, "valid {1} with 1-group extract should pass")
}

// TestValidate_Link_ExtractBadRegexp checks that an invalid regexp in extract is an error (fix #4).
func TestValidate_Link_ExtractBadRegexp(t *testing.T) {
	const src = `
output_dir: /out
state_dir: /state
sources:
  - name: s
    feed:
      title: "T"
    type: html_list
    url: "https://example.com"
    row: "tr"
    title: "td"
    link:
      selector: "a"
      extract: '(\d+[invalid'
      template: "https://x/v?id={1}"
`
	_, err := loadFromString(t, src)
	require.Error(t, err)
	assert.ErrorContains(t, err, `source "s"`)
	assert.ErrorContains(t, err, "compile")
}
