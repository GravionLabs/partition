// Command turn takes a turn of the machine for a shell script, that of the heavy
// tests of deploy or with -gate that of the gate: its standard input is the file
// of the turn, which the script has open and keeps open, so the turn lasts until
// the script and what it started end.
//
// Usage: go run ./scripts/turn [-gate] <file> <holder> <&9
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/GravionLabs/partition/internal/turn"
)

func main() {
	args, of := os.Args[1:], turn.HeavyTest
	if len(args) > 0 && args[0] == "-gate" {
		args, of = args[1:], turn.Gate
	}
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: turn [-gate] <file> <holder>, with the file as standard input")
		os.Exit(2)
	}
	if err := turn.Take(context.Background(), os.Stdin, of, args[0], args[1], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "turn:", err)
		os.Exit(1)
	}
}
