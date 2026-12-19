// Command partition is the binary of the second study: a GitHub proxy and,
// later, a coordinator for several machines (ADR 0003).
package main

import (
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=<v>".
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one command and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "version":
		fmt.Fprintf(stdout, "partition %s\n", version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "partition: unknown command %q\n\n%s\n", args[0], usage)
		return 2
	}
}

const usage = `Usage: partition <command>

Commands:
  version   print the version
  help      print this help`
