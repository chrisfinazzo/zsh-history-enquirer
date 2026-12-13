// Package main is the CLI entrypoint for zshireki.
package main

import (
	"os"

	"github.com/zthxxx/zshireki/internal/cli"
	"github.com/zthxxx/zshireki/internal/tty"
)

func main() {
	os.Exit(cli.Execute(os.Args[1:], tty.DefaultIOStreams()))
}
