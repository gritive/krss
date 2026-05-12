package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/gritive/krss/internal/config"
	"github.com/gritive/krss/internal/feed"
	"github.com/gritive/krss/internal/model"
	"github.com/gritive/krss/internal/publish"
	"github.com/gritive/krss/internal/source"
	"github.com/gritive/krss/internal/store"
	"github.com/spf13/cobra"
)

// sourceWithFeed pairs a source.Source with its channel-level feed metadata.
type sourceWithFeed struct {
	Source source.Source
	Meta   model.FeedMeta
}

// SourceResult is one source's outcome for the run summary.
type SourceResult struct {
	Name  string
	Items int
	Err   error // nil = OK
}

// runCmd is the "krss run" subcommand.
var runCmd = &cobra.Command{
	Use:   "run",
	Short: "Fetch all configured sources and write RSS feeds",
	RunE:  runRunE,
}

func init() {
	runCmd.Flags().StringSlice("source", nil, "only run the named source(s) (may be repeated)")
	runCmd.Flags().Bool("publish", false, "upload feed files to Cloudflare R2 after writing (requires publish: {bucket: ...} in config and R2_ACCOUNT_ID / R2_ACCESS_KEY_ID / R2_SECRET_ACCESS_KEY env vars)")
}

func runRunE(cmd *cobra.Command, args []string) error {
	cfgPath, _ := cmd.Root().PersistentFlags().GetString("config")
	sourceNames, _ := cmd.Flags().GetStringSlice("source")
	doPublish, _ := cmd.Flags().GetBool("publish")
	errOut := cmd.ErrOrStderr()

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return err
	}

	// Build the publisher up front so we fail fast before doing any work.
	var pub *publish.Publisher
	if doPublish {
		p, err := publish.New(
			os.Getenv("R2_ACCOUNT_ID"),
			cfg.Publish.Bucket,
			os.Getenv("R2_ACCESS_KEY_ID"),
			os.Getenv("R2_SECRET_ACCESS_KEY"),
		)
		if err != nil {
			msg := fmt.Errorf("--publish needs a publish: {bucket: ...} in the config and R2_ACCOUNT_ID / R2_ACCESS_KEY_ID / R2_SECRET_ACCESS_KEY in the environment: %w", err)
			fmt.Fprintln(errOut, msg)
			return msg
		}
		pub = p
	}

	srcs, err := buildSources(cfg)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return err
	}

	if len(sourceNames) > 0 {
		srcs, err = filterSources(srcs, sourceNames)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return err
		}
	}

	now := time.Now()
	st := store.New(cfg.StateDir)

	results := runSources(cmd.Context(), srcs, st, cfg.OutputDir, now, slog.Default(), pub)

	// Print per-source summary to stderr.
	nFailed := 0
	for _, r := range results {
		if r.Err != nil {
			nFailed++
			fmt.Fprintf(os.Stderr, "%s: ERROR %v\n", r.Name, r.Err)
		} else {
			fmt.Fprintf(os.Stderr, "%s: ok (%d items)\n", r.Name, r.Items)
		}
	}

	if nFailed > 0 {
		return fmt.Errorf("%d of %d sources failed", nFailed, len(results))
	}
	return nil
}

// buildSources constructs a []sourceWithFeed from cfg. It is a pure function
// (no I/O) and is testable independently of cobra.
func buildSources(cfg *config.Config) ([]sourceWithFeed, error) {
	srcs := make([]sourceWithFeed, 0, len(cfg.Sources))
	for i := range cfg.Sources {
		src := &cfg.Sources[i]
		meta := model.FeedMeta{
			Title:       src.Feed.Title,
			Link:        src.Feed.Link,
			Description: src.Feed.Description,
		}

		var s source.Source
		switch src.Type {
		case "html_list":
			s = source.NewHTMLListSource(src.Name, src.HTMLListSpec)
		case "composite":
			// Build member sources. Note: member names include brackets which
			// is safe here because these sub-sources never touch the store —
			// only the wrapping composite source name is used for state I/O.
			members := make([]source.Source, len(src.Members))
			for i := range src.Members {
				memberName := fmt.Sprintf("%s[%d]", src.Name, i)
				members[i] = source.NewHTMLListSource(memberName, src.MemberSpec(i))
			}
			s = source.NewCompositeSource(src.Name, members)
		default:
			return nil, fmt.Errorf("buildSources: unknown source type %q for %q", src.Type, src.Name)
		}

		srcs = append(srcs, sourceWithFeed{Source: s, Meta: meta})
	}
	return srcs, nil
}

// filterSources returns only the sources whose names are in names. Returns an
// error if any requested name is not found.
func filterSources(srcs []sourceWithFeed, names []string) ([]sourceWithFeed, error) {
	byName := make(map[string]sourceWithFeed, len(srcs))
	for _, s := range srcs {
		byName[s.Source.Name()] = s
	}

	result := make([]sourceWithFeed, 0, len(names))
	for _, name := range names {
		s, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("--source %q: no such source in config", name)
		}
		result = append(result, s)
	}
	return result, nil
}

// runSources fetches each source, writes its feed, updates state, and optionally
// uploads to R2. One source's failure does not stop the others.
// pub == nil means no upload. logger == nil falls back to slog.Default().
func runSources(
	ctx context.Context,
	srcs []sourceWithFeed,
	st *store.Store,
	outputDir string,
	now time.Time,
	logger *slog.Logger,
	pub *publish.Publisher,
) []SourceResult {
	if logger == nil {
		logger = slog.Default()
	}

	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		// If we can't create the output dir, all sources will fail at write time.
		logger.Error("failed to create output_dir", "dir", outputDir, "err", err)
	}

	results := make([]SourceResult, 0, len(srcs))

	for _, sf := range srcs {
		r := runOneSource(ctx, sf, st, outputDir, now, logger, pub)
		results = append(results, r)
	}
	return results
}

// runOneSource handles a single source's full pipeline step: fetch → merge →
// patch pubDates → generate feed → write file → save state → upload (if pub != nil).
// Any error results in a SourceResult with a non-nil Err; a panic is also recovered
// and recorded as a failure so one broken source cannot kill the loop.
func runOneSource(
	ctx context.Context,
	sf sourceWithFeed,
	st *store.Store,
	outputDir string,
	now time.Time,
	logger *slog.Logger,
	pub *publish.Publisher,
) (result SourceResult) {
	if logger == nil {
		logger = slog.Default()
	}

	name := sf.Source.Name()
	result.Name = name

	// Recover panics so source isolation is truly hermetic.
	defer func() {
		if r := recover(); r != nil {
			result.Err = fmt.Errorf("panic: %v", r)
			logger.Error("source panicked", "source", name, "panic", r)
		}
	}()

	// 1. Fetch items.
	items, err := sf.Source.Fetch(ctx)
	if err != nil {
		result.Err = fmt.Errorf("fetch: %w", err)
		logger.Error("fetch failed", "source", name, "err", err)
		return
	}

	// 2. Load state.
	seen, err := st.Load(name)
	if err != nil {
		result.Err = fmt.Errorf("load state: %w", err)
		logger.Error("load state failed", "source", name, "err", err)
		return
	}

	// 3. Merge — adds new GUIDs mapped to now.
	merged := store.Merge(seen, items, now)

	// 4. Back-fill zero PubDates from the merged map (first-seen time).
	for i := range items {
		if items[i].PubDate.IsZero() {
			if t, ok := merged[items[i].GUID]; ok {
				items[i].PubDate = t
			}
		}
	}

	// 5. Generate RSS XML.
	xml, err := feed.Generate(sf.Meta, items, now)
	if err != nil {
		result.Err = fmt.Errorf("generate feed: %w", err)
		logger.Error("feed generation failed", "source", name, "err", err)
		return
	}

	// 6. Write feed file.
	outPath := filepath.Join(outputDir, name+".xml")
	if err := os.WriteFile(outPath, xml, 0o644); err != nil {
		result.Err = fmt.Errorf("write feed: %w", err)
		logger.Error("write feed failed", "source", name, "err", err)
		return
	}

	// 7. Save state — after the file write succeeds.
	if err := st.Save(name, merged); err != nil {
		result.Err = fmt.Errorf("save state: %w", err)
		logger.Error("save state failed", "source", name, "err", err)
		return
	}

	// 8. Upload to R2 — after both file write and state save. If upload fails,
	// the local file and state are already persisted, so the next run will
	// re-upload without re-fetching (intentional: upload failure marks source
	// FAILED for the exit code but does not undo local work).
	// Fix #6: bound the upload with a 60 s timeout so a hung R2 connection
	// doesn't stall the whole run indefinitely.
	if pub != nil {
		key := name + ".xml"
		uctx, ucancel := context.WithTimeout(ctx, 60*time.Second)
		defer ucancel()
		if err := pub.Upload(uctx, key, outPath); err != nil {
			result.Err = fmt.Errorf("upload: %w", err)
			logger.Error("upload failed", "source", name, "err", err)
			return
		}
	}

	// Success.
	result.Items = len(items)
	return
}
