// Command mdr is an interactive terminal Markdown reader.
package main

import (
	"os"

	"github.com/badiwidya/mdr/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.DefaultDeps()))
}
