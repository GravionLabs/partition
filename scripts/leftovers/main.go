// Command leftovers removes, for a shell script, what test runs that stopped
// left behind: the Compose projects partition-*test-<pid> whose process is gone,
// with their volumes. A removal that fails is reported and is no failure.
//
// Usage: go run ./scripts/leftovers
package main

import (
	"context"
	"os"

	"github.com/GravionLabs/partition/internal/leftovers"
)

func main() {
	leftovers.Remove(context.Background(), os.Stderr)
}
