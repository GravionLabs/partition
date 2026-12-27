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
	revert := flags.Bool("red-base-revert", false, "take back the merge that turned the base red when its repair takes too long")
	after := flags.Int("red-base-revert-after", 0, "how many minutes the repair has, default 60")
	return func(r *config.Repo, given map[string]bool) {
		boolean := func(name string, to *bool, value bool) {
			if given[name] {
				*to = value
			}
		}
		boolean("red-base-issues", &r.RedBaseIssues, *issues)
		boolean("red-base-repairs", &r.RedBaseRepairs, *repairs)
		boolean("red-base-revert", &r.RedBaseRevert, *revert)
		switch {
		case given["red-base-revert-after"]:
			r.RedBaseRevertAfter = after
		// Switching it off takes its time limit along.
		case given["red-base-revert"] && !*revert:
			r.RedBaseRevertAfter = nil
		}
	}
}
