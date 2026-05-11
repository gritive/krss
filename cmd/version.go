package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// versionValue holds the build-time version string injected via SetVersion.
var versionValue = "dev"

// SetVersion stores the version string so the version subcommand can print it.
// Called from main() with the value linked in by the Makefile's -X flag.
func SetVersion(v string) {
	if v != "" {
		versionValue = v
	}
}

// versionCmd is the "krss version" subcommand.
var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print the krss version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Fprintln(cmd.OutOrStdout(), versionValue)
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
