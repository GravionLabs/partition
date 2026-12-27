// The commands that add a user and give them something, and end a link.

package main

import (
	"context"
	"fmt"
	"io"
	"strings"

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

// cutBy takes the option --by <user> or --by=<user> out of the words of user
// create, grant and link. Every other word stays as it is, also one that starts
// with a dash, such as the account of an identity provider; the words of another
// command all do. It is not ok when the option is given without a user, so an
// empty variable of a script does not pass as no option.
func cutBy(name string, args []string) (words []string, by string, ok bool) {
	if name != "user create" && name != "user grant" && name != "user link" {
		return args, "", true
	}
	ok = true
	for i := 0; i < len(args); i++ {
		value, found := strings.CutPrefix(args[i], "--by=")
		if args[i] == "--by" {
			value, found = "", true
			if i+1 < len(args) {
				i++
				value = args[i]
			}
		}
		if !found {
			words = append(words, args[i])
			continue
		}
		by, ok = value, ok && value != ""
	}
	return words, by, ok
}
