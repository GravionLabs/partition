package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// envDatabaseURL names the variable that holds the URL of the database.
const envDatabaseURL = "PARTITION_DATABASE_URL"

// storeCommand runs the db, user, token and item commands, which need the
// database.
func storeCommand(args []string, stdout, stderr io.Writer) int {
	usageOf := map[string]string{
		"db migrate":        "db migrate",
		"db pending":        "db pending",
		"user create":       "user create <name>",
		"user grant":        "user grant <name> <owner/repo>",
		"user link":         "user link <user> <account>",
		"user unlink":       "user unlink <user> <account>",
		"token create":      "token create <user> <worker>",
		"token revoke":      "token revoke <user> <worker>",
		"token create-read": "token create-read <user> [--all]",
		"token revoke-read": "token revoke-read <user>",
		"item resume":       "item resume <user> <owner/repo#n>",
		"item take":         "item take <user> <owner/repo#n>",
		"item show":         "item show <owner/repo#n>",
	}
	wantArgs := map[string]int{
		"db migrate": 0, "db pending": 0, "user create": 1, "user grant": 2, "user link": 2, "user unlink": 2, "token create": 2, "token revoke": 2,
		"token create-read": 1, "token revoke-read": 1,
		"item resume": 2, "item take": 2, "item show": 1,
	}
	if len(args) < 2 {
		fmt.Fprintf(stderr, "partition: %s needs a subcommand\n\n%s\n", args[0], usage)
		return 2
	}
	name := args[0] + " " + args[1]
	if name == "db backup" {
		return backupCommand(args[2:], stdout, stderr)
	}
	if _, ok := rightsUsage[name]; ok {
		return rightsCommand(name, args[2:], stdout, stderr)
	}
	n, known := wantArgs[name]
	if !known {
		fmt.Fprintf(stderr, "partition: unknown command %q\n\n%s\n", name, usage)
		return 2
	}
	rest := args[2:]
	readAll := false
	if name == "token create-read" {
		if i := slices.Index(rest, "--all"); i >= 0 {
			rest, readAll = slices.Delete(slices.Clone(rest), i, i+1), true
		}
	}
	if len(rest) != n || (n > 0 && strings.HasPrefix(rest[0], "--")) {
		fmt.Fprintf(stderr, "partition: usage: partition %s\n", usageOf[name])
		return 2
	}

	url := os.Getenv(envDatabaseURL)
	if url == "" {
		fmt.Fprintf(stderr, "partition: %s is not set\n", envDatabaseURL)
		return 1
	}
	ctx := context.Background()
	pool, err := store.Connect(ctx, url)
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	defer pool.Close()

	if name == "db pending" {
		p, err := store.PendingMigrations(ctx, pool, version)
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		printPending(func(line string) { fmt.Fprintln(stdout, line) }, p)
		if len(p.Missing)+len(p.Unknown) == 0 {
			fmt.Fprintln(stderr, "The database is up to date.")
		}
		if len(p.Compatible) != 0 {
			// Not on stdout: an older dispatcher reads the lines there.
			fmt.Fprintf(stderr, "Of a newer version, marked compatible: %s\n", strings.Join(p.Compatible, ", "))
		}
		return 0
	}
	if name == "db migrate" {
		applied, err := store.Migrate(ctx, pool)
		if err != nil {
			fmt.Fprintf(stderr, "partition: %v\n", err)
			return 1
		}
		if len(applied) == 0 {
			fmt.Fprintln(stdout, "The database is up to date.")
		}
		for _, v := range applied {
			fmt.Fprintf(stdout, "Applied migration %d.\n", v)
		}
		return 0
	}

	s, err := store.New(pool, store.Options{})
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	switch name {
	case "user create":
		err = s.CreateUser(ctx, rest[0])
		if err == nil {
			fmt.Fprintf(stdout, "Created user %s.\n", rest[0])
		}
	case "user grant":
		err = s.GrantRepo(ctx, rest[0], rest[1])
		if err == nil {
			fmt.Fprintf(stdout, "Granted %s to user %s.\n", rest[1], rest[0])
		}
	case "user link":
		err = s.LinkAccount(ctx, rest[0], rest[1])
		if err == nil {
			fmt.Fprintf(stdout, "Linked account %s to user %s.\n", rest[1], rest[0])
		}
	case "user unlink":
		err = s.UnlinkAccount(ctx, rest[0], rest[1])
		if err == nil {
			fmt.Fprintf(stdout, "Unlinked account %s from user %s.\n", rest[1], rest[0])
		}
	case "item show":
		var item store.ItemRef
		if item, err = store.ParseItemRef(rest[0]); err == nil {
			err = dispatcher.ShowItem(ctx, s, item, stdout)
		}
	case "item resume":
		var item store.ItemRef
		if item, err = store.ParseItemRef(rest[1]); err == nil {
			err = dispatcher.Resume(ctx, s, flow.Builtin(), item, rest[0])
		}
		if err == nil {
			fmt.Fprintf(stdout, "Gave %s back for user %s. The running dispatcher goes on with it.\n", item, rest[0])
		}
	case "item take":
		var item store.ItemRef
		if item, err = store.ParseItemRef(rest[1]); err == nil {
			err = dispatcher.Take(ctx, s, flow.Builtin(), item, rest[0])
		}
		if err == nil {
			fmt.Fprintf(stdout, "Took %s over for user %s. The running dispatcher hands it over.\n"+
				"A session of it may still run for up to 30 s, until its worker asks again; changes it had not committed are lost.\n", item, rest[0])
		}
	case "token create":
		var token string
		token, err = s.CreateToken(ctx, rest[0], rest[1])
		if err == nil {
			// The one time the token is shown; only its hash is stored.
			fmt.Fprintln(stdout, token)
			fmt.Fprintf(stderr, "Token of worker %s of user %s. It is shown only now; store it with mode 0600.\n", rest[1], rest[0])
		}
	case "token create-read":
		var token string
		token, err = s.CreateReadToken(ctx, rest[0], readAll)
		if err == nil {
			// The one time the token is shown; only its hash is stored.
			fmt.Fprintln(stdout, token)
			scope := "what belongs to them"
			if readAll {
				scope = "everything"
			}
			fmt.Fprintf(stderr, "Read token of user %s, which reads %s. It is shown only now; store it with mode 0600.\n", rest[0], scope)
		}
	case "token revoke-read":
		err = s.RevokeReadToken(ctx, rest[0])
		if err == nil {
			fmt.Fprintf(stdout, "Revoked the read token of user %s.\n", rest[0])
		}
	case "token revoke":
		err = s.RevokeToken(ctx, rest[0], rest[1])
		if err == nil {
			fmt.Fprintf(stdout, "Revoked the token of worker %s of user %s.\n", rest[1], rest[0])
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "partition: %v\n", err)
		return 1
	}
	return 0
}

// rightsUsage is how the commands that take a right away, give a user back or
// rename one are used.
var rightsUsage = map[string]string{
	"user revoke":  "user revoke <user> <owner/repo> --by <user>",
	"user disable": "user disable <user> --by <user>",
	"user enable":  "user enable <user> --by <user>",
	userRename:     "user rename <old> <new> --by <user>",

	"user link-github":   "user link-github <user> <login> --by <user>",
	"user unlink-github": "user unlink-github <user> <login> --by <user>",
}

// rightsCommand runs user revoke, disable, enable, link-github and
// unlink-github, of which doing one a second time changes nothing and says so,
// and user rename.
func rightsCommand(name string, args []string, stdout, stderr io.Writer) int {
	if name == userRename {
		return userRenameCommand(args, stdout, stderr)
	}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	by := flags.String("by", "", "the user who makes the change (required)")
	words, err := parseAnywhere(flags, args)
	if err != nil {
		return 2
	}
	want := 1
	switch name {
	case "user revoke", "user link-github", "user unlink-github":
		want = 2
	}
	if len(words) != want || *by == "" {
		fmt.Fprintln(stderr, "partition: usage: partition "+rightsUsage[name])
		return 2
	}
	user := words[0]
	return withStore(stderr, func(ctx context.Context, s *store.Store) error {
		var changed bool
		var err error
		var done, already string
		switch name {
		case "user revoke":
			changed, err = s.RevokeGrant(ctx, user, words[1], *by)
			done = fmt.Sprintf("Revoked the grant of %s from user %s.", words[1], user)
			already = fmt.Sprintf("The grant of %s of user %s was revoked already; nothing changed.", words[1], user)
		case "user disable":
			changed, err = s.DisableUser(ctx, user, *by)
			done = fmt.Sprintf("Switched user %s off. Sessions that run go on; partition token revoke stops a worker at once.", user)
			already = fmt.Sprintf("User %s is switched off already; nothing changed.", user)
		case "user enable":
			changed, err = s.EnableUser(ctx, user, *by)
			done = fmt.Sprintf("Switched user %s on.", user)
			already = fmt.Sprintf("User %s is switched on already; nothing changed.", user)
		case "user link-github":
			changed, err = s.LinkGitHubLogin(ctx, user, words[1], *by)
			done = fmt.Sprintf("Linked GitHub login %s to user %s.", strings.ToLower(words[1]), user)
			already = fmt.Sprintf("GitHub login %s is linked to user %s already; nothing changed.", strings.ToLower(words[1]), user)
		case "user unlink-github":
			changed, err = s.UnlinkGitHubLogin(ctx, user, words[1], *by)
			done = fmt.Sprintf("Unlinked GitHub login %s from user %s.", strings.ToLower(words[1]), user)
			already = fmt.Sprintf("GitHub login %s is not linked to user %s; nothing changed.", strings.ToLower(words[1]), user)
		}
		if err != nil {
			return err
		}
		if !changed {
			done = already
		}
		fmt.Fprintln(stdout, done)
		return nil
	})
}
