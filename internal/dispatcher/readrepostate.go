// What the state says of a repository beside its items, as the read side sends
// it.

package dispatcher

import (
	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// untoldReasons are the sentences of the codes of a dropped comment. Nothing of
// an answer of GitHub is part of one.
var untoldReasons = map[string]string{
	events.DroppedForbidden: "GitHub refuses the comment: the GitHub App lacks the permission Pull requests: write, " +
		"or the pull request or its repository is locked",
	events.DroppedNotFound: "the pull request is gone or the GitHub App is not installed for its repository",
}

func readRedBases(bases []store.RedBase) []protocol.ReadRedBase {
	out := []protocol.ReadRedBase{}
	for _, b := range bases {
		out = append(out, protocol.ReadRedBase{
			Repo: b.Repo, Branch: b.Branch, Commit: b.Commit, Since: b.Since.UTC(), URL: b.URL,
		})
	}
	return out
}

func readUntoldReleases(releases []store.UntoldRelease) []protocol.ReadUntoldRelease {
	var out []protocol.ReadUntoldRelease
	for _, r := range releases {
		out = append(out, protocol.ReadUntoldRelease{
			Repo: r.Repo, Pull: r.Pull, Text: r.Text, Code: r.Code, Reason: untoldReasons[r.Code], Since: r.Since.UTC(),
		})
	}
	return out
}
