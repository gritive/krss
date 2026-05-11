package cmd

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gritive/krss/internal/config"
	"github.com/gritive/krss/internal/source"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// execRoot runs the cobra root command with the given args, capturing stdout+stderr
// and returning any error. It resets all flag values so tests don't bleed into
// each other (e.g. a previous test setting --live=true must not affect the next).
func execRoot(t *testing.T, args ...string) (stdout string, err error) {
	t.Helper()
	// Reset flag values on every command so that flag state from a prior test
	// call can't leak into this one.
	for _, cmd := range []*cobra.Command{rootCmd, runCmd, listCmd, validateCmd} {
		cmd.Flags().Visit(func(f *pflag.Flag) { f.Value.Set(f.DefValue) })
		cmd.PersistentFlags().Visit(func(f *pflag.Flag) { f.Value.Set(f.DefValue) })
	}

	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs(args)
	err = rootCmd.ExecuteContext(context.Background())
	return buf.String(), err
}

// ---- Test 7: validate command ----

func TestValidate_InvalidConfig(t *testing.T) {
	tmpDir := t.TempDir()

	// Missing required top-level fields → config.Load should fail.
	bad := `
sources:
  - name: x
    type: html_list
    url: http://localhost
    row: .row
    title: h3
    feed:
      title: X
`
	cfgPath := writeConfig(t, tmpDir, bad)

	_, err := execRoot(t, "validate", "--config", cfgPath)
	require.Error(t, err)
	// The config error should mention missing output_dir or state_dir.
	assert.Contains(t, err.Error(), "output_dir")
}

func TestValidate_ValidConfig(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	good := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: mysource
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
      title: My Source
      link: %s
      description: test
`, filepath.Join(tmpDir, "output"), filepath.Join(tmpDir, "state"), srv.URL, srv.URL)

	cfgPath := writeConfig(t, tmpDir, good)

	out, err := execRoot(t, "validate", "--config", cfgPath)
	assert.NoError(t, err)
	assert.Contains(t, out, "1 sources")
}

func TestValidate_LiveOK(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: live-test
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
      title: Live Test
      link: %s
      description: live
`, filepath.Join(tmpDir, "output"), filepath.Join(tmpDir, "state"), srv.URL, srv.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	out, err := execRoot(t, "validate", "--config", cfgPath, "--live")
	assert.NoError(t, err)
	assert.Contains(t, out, "live-test")
	assert.Contains(t, out, "items")
}

func TestValidate_LiveError(t *testing.T) {
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badSrv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: live-fail
    type: html_list
    url: %s
    row: .item
    title: h3
    feed:
      title: Live Fail
      link: %s
      description: fail
`, filepath.Join(tmpDir, "output"), filepath.Join(tmpDir, "state"), badSrv.URL, badSrv.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	_, err := execRoot(t, "validate", "--config", cfgPath, "--live")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed")
}

// ---- Test 8: list command ----

func TestList(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: list-test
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
      title: List Test
      link: %s
      description: list
`, filepath.Join(tmpDir, "output"), filepath.Join(tmpDir, "state"), srv.URL, srv.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	out, err := execRoot(t, "list", "--config", cfgPath)
	assert.NoError(t, err)
	assert.Contains(t, out, "list-test")
	assert.Contains(t, out, "html_list")
	assert.Contains(t, out, srv.URL)
}

// ---- Test 9: composite list output ----

func TestList_Composite(t *testing.T) {
	srv1 := serveFile(t, "simple.html")
	defer srv1.Close()
	srv2 := serveFile(t, "simple.html")
	defer srv2.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: comp-source
    type: composite
    member_defaults:
      row: .item
      title: h3
      date: p
      date_format: "2006.01.02"
      link:
        selector: a
        attr: href
    members:
      - url: %s
      - url: %s
    feed:
      title: Comp Source
      link: http://example.com
      description: comp
`, filepath.Join(tmpDir, "output"), filepath.Join(tmpDir, "state"), srv1.URL, srv2.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	out, err := execRoot(t, "list", "--config", cfgPath)
	assert.NoError(t, err)
	assert.Contains(t, out, "comp-source")
	assert.Contains(t, out, "composite")
	assert.Contains(t, out, srv1.URL)
	assert.Contains(t, out, srv2.URL)
}

// ---- validate config error contains field name ----

func TestValidate_ConfigFieldError(t *testing.T) {
	tmpDir := t.TempDir()

	// Config with publish.target wrong.
	bad := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: s3
  bucket: my-bucket
sources:
  - name: src1
    type: html_list
    url: http://localhost
    row: .row
    title: h3
    feed:
      title: Src1
      link: http://localhost
      description: x
`, filepath.Join(tmpDir, "out"), filepath.Join(tmpDir, "state"))

	cfgPath := writeConfig(t, tmpDir, bad)

	_, err := execRoot(t, "validate", "--config", cfgPath)
	require.Error(t, err)
	// Should mention publish.target or "r2".
	assert.Contains(t, err.Error(), "r2")
}

// ---- validate --live builds and fetches real sources ----

func TestValidate_LiveFetchCount(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: krss-test
sources:
  - name: fetch-count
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
      title: Fetch Count
      link: %s
      description: fc
`, filepath.Join(tmpDir, "out"), filepath.Join(tmpDir, "state"), srv.URL, srv.URL)

	cfgPath := writeConfig(t, tmpDir, cfgYAML)

	out, err := execRoot(t, "validate", "--config", cfgPath, "--live")
	assert.NoError(t, err)
	assert.Contains(t, out, "3") // simple.html has 3 items
}

// ---- buildSources and filterSources helper tests ----

func TestBuildSources_HTMLList(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: k
sources:
  - name: hl
    type: html_list
    url: %s
    row: .item
    title: h3
    feed:
      title: HL
      link: %s
      description: x
`, filepath.Join(tmpDir, "o"), filepath.Join(tmpDir, "s"), srv.URL, srv.URL)

	cfg, err := config.Parse([]byte(cfgYAML))
	require.NoError(t, err)

	srcs, err := buildSources(cfg)
	require.NoError(t, err)
	require.Len(t, srcs, 1)
	assert.Equal(t, "hl", srcs[0].Source.Name())
	assert.Equal(t, "HL", srcs[0].Meta.Title)
}

func TestBuildSources_Composite(t *testing.T) {
	srv := serveFile(t, "simple.html")
	defer srv.Close()

	tmpDir := t.TempDir()

	cfgYAML := fmt.Sprintf(`
output_dir: %s
state_dir: %s
publish:
  target: r2
  bucket: k
sources:
  - name: comp
    type: composite
    member_defaults:
      row: .item
      title: h3
      link:
        selector: a
        attr: href
    members:
      - url: %s
      - url: %s
    feed:
      title: Comp
      link: http://example.com
      description: c
`, filepath.Join(tmpDir, "o"), filepath.Join(tmpDir, "s"), srv.URL, srv.URL)

	cfg, err := config.Parse([]byte(cfgYAML))
	require.NoError(t, err)

	srcs, err := buildSources(cfg)
	require.NoError(t, err)
	require.Len(t, srcs, 1)
	assert.Equal(t, "comp", srcs[0].Source.Name())

	// The wrapped composite source should implement source.Source.
	_, ok := srcs[0].Source.(*source.CompositeSource)
	require.True(t, ok, "should be a *source.CompositeSource")
}

func TestFilterSources(t *testing.T) {
	srcs := []sourceWithFeed{
		{Source: source.NewHTMLListSource("a", config.HTMLListSpec{})},
		{Source: source.NewHTMLListSource("b", config.HTMLListSpec{})},
		{Source: source.NewHTMLListSource("c", config.HTMLListSpec{})},
	}

	filtered, err := filterSources(srcs, []string{"b", "c"})
	require.NoError(t, err)
	require.Len(t, filtered, 2)
	assert.Equal(t, "b", filtered[0].Source.Name())
	assert.Equal(t, "c", filtered[1].Source.Name())

	// Unknown name → error.
	_, err = filterSources(srcs, []string{"z"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "z")
}

