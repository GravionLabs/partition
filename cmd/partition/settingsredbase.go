package main

import (
	"flag"

	"github.com/GravionLabs/partition/internal/config"
)

// redBaseFlags defines the keys of a repository for a red base and returns what
// sets the given ones.
func redBaseFlags(flags *flag.FlagSet) func(r *config.Repo, given map[string]bool) {
	issues := flags.Bool("red-base-issues", false, "look into a base that turns red")
	repairs := flags.Bool("red-base-repairs", false, "release the repair of a red base without a person")
	return func(r *config.Repo, given map[string]bool) {
		if given["red-base-issues"] {
			r.RedBaseIssues = *issues
		}
		if given["red-base-repairs"] {
			r.RedBaseRepairs = *repairs
		}
	}
}
