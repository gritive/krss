package main

import (
	"os"

	"github.com/gritive/krss/cmd"
)

// version is set at link time via -X main.version=<tag> (see Makefile).
var version = "dev"

func main() {
	cmd.SetVersion(version)
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
