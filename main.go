package main

import (
	"os"

	"github.com/gritive/krss/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
