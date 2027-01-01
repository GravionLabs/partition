// The releases of the state (docs/read.md#releases).

package dispatcher

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// readReleases keeps of each repository its open release and the last ended
// one. The rows are the two newest of each, the newest first, so the second of a
// repository counts only behind an open one.
func readReleases(rows []store.ReleaseRow) []protocol.ReadRelease {
	out := []protocol.ReadRelease{}
	for _, row := range rows {
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].Repo, row.Ref.Repo) && !out[n-1].Open {
			continue
		}
		out = append(out, readRelease(row))
	}
	return out
}

func readRelease(row store.ReleaseRow) protocol.ReadRelease {
	release := protocol.ReadRelease{
		Repo: row.Ref.Repo, Number: row.Ref.Number, User: row.User, Step: row.Step,
		Open: !slices.Contains(flow.ReleaseEndSteps(), row.Step), Items: []int{},
	}
	var st flow.ReleaseState
	// A state that cannot be read ends the release at its next event.
	// No command takes it either.
	readable := true
	if len(row.State) > 0 && json.Unmarshal(row.State, &st) != nil {
		st, readable = flow.ReleaseState{}, false
	}
	if release.Open && readable {
		release.Commands = flow.ReleaseCommands(row.Step, st)
	}
	if !release.Open && row.StepChangedAt != nil {
		at := row.StepChangedAt.UTC()
		release.EndedAt = &at
	}
	release.Commit = st.Commit
	if d := row.Deployment; d != nil {
		release.Deployment = &protocol.ReadDeployment{State: d.State, Version: d.Version, Worker: d.Worker, Reason: d.Reason}
	}
	if m := st.Milestone; m != nil {
		release.Milestone = &protocol.ReadMilestone{Number: m.Number, Title: m.Title}
		release.Left = st.Left
	}
	release.Items = append(release.Items, st.Items...)
	if c := st.Candidate; c != nil {
		release.Candidate = &protocol.ReadCandidate{Commit: c.Commit, Version: c.Version, URL: c.URL}
	}
	if st.Run != nil {
		release.RunURL = st.Run.URL
	}
	// After the merge the release run is the one to look at.
	if st.Deploy != nil {
		release.RunURL = st.Deploy.URL
	}
	// After the merge the pull request has nothing to say anymore.
	if release.Open && st.MergedAt.IsZero() {
		release.Pull = st.Pull
	}
	switch {
	case !release.Open:
		release.Reason = st.Reason
		if row.Step == flow.StepReleased {
			release.ReleasedVersion = st.Version
		}
	case row.Step == flow.StepNew:
		release.Waiting = "the dispatcher"
	default:
		release.Waiting, release.NeedsPerson = st.Waiting, flow.ReleaseNeedsPerson(row.Step)
	}
	return release
}
