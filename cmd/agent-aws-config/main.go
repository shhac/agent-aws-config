package main

import (
	"os"

	"github.com/shhac/agent-aws-config/internal/cli"
)

// version is set at build time with -ldflags.
var version = "dev"

func main() {
	os.Exit(cli.New(version).Run(os.Args[1:]))
}
