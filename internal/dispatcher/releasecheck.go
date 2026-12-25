// The check after a release (#540): the task of the kind release-check a
// finished release asks for. Nothing here writes to GitHub or to the release.

package dispatcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// EventReleaseCheckRequested records the start of the check a release asks
// for; its outcome is flow.EventCheckStarted.
const EventReleaseCheckRequested = "release.check_requested"

// keyCheckStarted is the prefix of the key of the answer to such a request.
const keyCheckStarted = "checkanswer/"

// startCheck starts the task that checks a release, unless one of its cause is
// there. A failure is no answer: the request stays open and is done again.
func (r *Reactor) startCheck(ctx context.Context, held store.Held, ref store.ItemRef, q runRequest) (flow.CheckStarted, error) {
	answer := flow.CheckStarted{Request: q.Request}
	var policy flow.Policy
	var st flow.ReleaseState
	err := held.InTx(ctx, func(ctx context.Context, tx store.Tx) error {
		item, err := r.store.GetItemTx(ctx, tx, ref)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(item.Policy, &policy); err != nil {
			return err
		}
		return json.Unmarshal(item.State, &st)
	})
	if err != nil {
		return answer, err
	}
	if policy.Release == nil || policy.Release.Check == "" {
		return answer, errors.New("the policy of the release names no check")
	}
	task, _, err := StartTask(ctx, r.store, r.flows, TaskRequest{
		Kind: flow.KindReleaseCheck, Repo: ref.Repo, Cause: q.Name,
		Input: releaseCheckInput(st, q.Commit, policy.Release.Check), Needs: policy.Release.TestNeeds, Ref: q.Commit,
	})
	answer.Task = task.Number
	return answer, err
}

// releaseCheckInput is what the prompt of the check says at {input}: the
// version of the release and where the instructions of the repository are.
func releaseCheckInput(st flow.ReleaseState, commit, file string) string {
	version := st.Version
	if version == "" && st.Candidate != nil {
		version = st.Candidate.Version
	}
	out := "The release has no version tag."
	if version != "" {
		out = "The released version is " + oneLine(version) + "."
	}
	out += " The released commit is " + oneLine(commit) + "."
	if st.ReleaseURL != "" {
		out += " The release: " + oneLine(st.ReleaseURL)
	}
	return out + fmt.Sprintf("\n\nThe instructions of the repository for this check are in the file `%s`.", file)
}
