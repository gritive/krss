package cmd

import (
	"fmt"

	"github.com/gritive/krss/internal/config"
	"github.com/spf13/cobra"
)

// listCmd is the "krss list" subcommand.
var listCmd = &cobra.Command{
	Use:   "list",
	Short: "List all configured sources",
	RunE:  runListE,
}

func runListE(cmd *cobra.Command, args []string) error {
	cfgPath, _ := cmd.Root().PersistentFlags().GetString("config")

	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}

	out := cmd.Root().OutOrStdout()
	for _, src := range cfg.Sources {
		switch src.Type {
		case "html_list":
			fmt.Fprintf(out, "%s (html_list)  %s\n", src.Name, src.HTMLListSpec.URL)
		case "composite":
			fmt.Fprintf(out, "%s (composite)\n", src.Name)
			for i := range src.Members {
				spec := src.MemberSpec(i)
				fmt.Fprintf(out, "  [%d] %s\n", i, spec.URL)
			}
		default:
			fmt.Fprintf(out, "%s (%s)\n", src.Name, src.Type)
		}
	}

	return nil
}
