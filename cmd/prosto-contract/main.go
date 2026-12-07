package main

import (
	"os"

	"github.com/ProstoAndriuha/prosto-contract/internal/cli"
)

// Release metadata populated at build time via -ldflags.
var (
	Version = "0.1.1"
	Commit  = "dev"
	Date    = "unknown"
)

func main() {
	code := cli.Execute(os.Args[1:], os.Stdout, os.Stderr, cli.BuildInfo{
		Version: Version,
		Commit:  Commit,
		Date:    Date,
	})
	os.Exit(code)
}
