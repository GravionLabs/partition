// The commands that add a user and give them something, and end a link.

package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/GravionLabs/partition/internal/store"
)

// userCommand runs user create, grant, link and unlink with the words of the
// command; by is the user of --by, empty without it.
func userCommand(ctx context.Context, s *store.Store, name string, words []string, by string, stdout io.Writer) error {
	asker := store.OnServer(by)
	var err error
	var done string
	switch name {
	case "user create":
		err = s.CreateUser(ctx, words[0], asker)
		done = fmt.Sprintf("Created user %s.", words[0])
	case "user grant":
		err = s.GrantRepo(ctx, words[0], words[1], asker)
		done = fmt.Sprintf("Granted %s to user %s.", words[1], words[0])
	case "user link":
		err = s.LinkAccount(ctx, words[0], words[1], asker)
		done = fmt.Sprintf("Linked account %s to user %s.", words[1], words[0])
	case "user unlink":
		err = s.UnlinkAccount(ctx, words[0], words[1], asker)
		done = fmt.Sprintf("Unlinked account %s from user %s.", words[1], words[0])
	}
	if err == nil {
		fmt.Fprintln(stdout, done)
	}
	return err
}

// cutBy takes the option --by <user> out of the words of user create, grant and
// link; the words of another command stay as they are. It is not ok when the option is given without a user, so an empty variable of a script
// does not pass as no option.
func cutBy(name string, args []string, stderr io.Writer) (words []string, by string, ok bool) {
	if name != "user create" && name != "user grant" && name != "user link" {
		return args, "", true
	}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&by, "by", "", "the user who makes the change")
	words, err := parseAnywhere(flags, args)
	given := false
	flags.Visit(func(*flag.Flag) { given = true })
	return words, by, err == nil && (!given || by != "")
}
