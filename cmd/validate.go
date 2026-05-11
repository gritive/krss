package cmd

import (
	"fmt"
	"log/slog"

	"github.com/gritive/krss/internal/config"
	"github.com/spf13/cobra"
)

// validateCmd is the "krss validate" subcommand.
var validateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Validate the configuration (and optionally live-fetch sources)",
	RunE:  runValidateE,
}

func init() {
	validateCmd.Flags().Bool("live", false, "also fetch each source to verify connectivity")
}

func runValidateE(cmd *cobra.Command, args []string) error {
	cfgPath, _ := cmd.Root().PersistentFlags().GetString("config")
	live, _ := cmd.Flags().GetBool("live")

	out := cmd.Root().OutOrStdout()
	errOut := cmd.Root().ErrOrStderr()

	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return err
	}

	if !live {
		fmt.Fprintf(out, "config OK — %d sources\n", len(cfg.Sources))
		return nil
	}

	// --live: build sources and fetch each one; report results.
	srcs, err := buildSources(cfg)
	if err != nil {
		return err
	}

	nFailed := 0
	for _, sf := range srcs {
		items, err := sf.Source.Fetch(cmd.Context())
		if err != nil {
			nFailed++
			slog.Error("fetch failed", "source", sf.Source.Name(), "err", err)
			fmt.Fprintf(errOut, "%s: ERROR %v\n", sf.Source.Name(), err)
		} else {
			fmt.Fprintf(out, "%s: %d items\n", sf.Source.Name(), len(items))
		}
	}

	if nFailed > 0 {
		return fmt.Errorf("%d of %d sources failed fetch", nFailed, len(srcs))
	}
	return nil
}
