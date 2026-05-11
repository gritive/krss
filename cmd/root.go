// Package cmd implements the krss command-line interface.
package cmd

import (
	"github.com/spf13/cobra"
)

const defaultConfigPath = "config.yaml"

// rootCmd is the base command for the krss CLI.
var rootCmd = &cobra.Command{
	Use:           "krss",
	Short:         "Korean government RSS feed aggregator",
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	rootCmd.PersistentFlags().String("config", defaultConfigPath, "path to config YAML file")

	rootCmd.AddCommand(runCmd)
	rootCmd.AddCommand(listCmd)
	rootCmd.AddCommand(validateCmd)
}

// Execute runs the root command and returns any error.
func Execute() error {
	return rootCmd.Execute()
}
