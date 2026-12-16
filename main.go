// agent-rewind: a time machine for autonomous coding agents.
// Records filesystem snapshots and terminal output of a wrapped agent run
// and lets you rewind to any step — or fork from it with a different command.
package main

import (
	"os"

	"github.com/oomerevren-beep/agent-rewind/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
