// Command turn takes the turn of the heavy tests of deploy for a shell script:
// its standard input is the file of the turn, which the script has open and
// keeps open, so the turn lasts until the script and what it started end.
//
// Usage: go run ./scripts/turn <file> <holder> <&9
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/GravionLabs/partition/internal/turn"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: turn <file> <holder>, with the file as standard input")
		os.Exit(2)
	}
	if err := turn.Take(context.Background(), os.Stdin, os.Args[1], os.Args[2], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "turn:", err)
		os.Exit(1)
	}
}
