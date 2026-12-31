package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/GravionLabs/partition/internal/store"
)

const userRename = "user rename"

// renamedByHand says what outside the store may hold the name of a user. It
// follows the line that says who was renamed, and gets the old and the new name.
const renamedByHand = `The store knows the user by the new name only. Change %[1]s to %[2]s by hand where you wrote it:
  - partition.yaml: user below repos and workers, in a file that partition config import has not taken over yet
  - worker configurations: worker.yaml holds no user, but the path of a token file, a unit or a script that starts a worker may
  - your own scripts: --user, --by and the <user> of partition commands
Tokens stay valid and no worker has to be restarted.
`

// userRenameCommand runs user rename.
func userRenameCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(userRename, flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required)")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	if len(words) != 2 || words[0] == "" || words[1] == "" || *by == "" {
		fmt.Fprintln(stderr, "partition: usage: partition "+rightsUsage[userRename])
		return 2
	}
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		if err := s.RenameUser(ctx, words[0], words[1], *by); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "Renamed user %[1]s to %[2]s.\n"+renamedByHand, words[0], words[1])
		return err
	})
}
