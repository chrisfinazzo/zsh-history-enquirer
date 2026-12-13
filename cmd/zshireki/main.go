// Package main is the CLI entrypoint for zshireki.
package main

import (
	"os"

	"github.com/zthxxx/zshireki/internal/cli"
)

func main() {
	os.Exit(cli.Main())
}
