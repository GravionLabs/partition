package dispatcher

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
)

// stubHost answers reads in turn and counts the merges.
type stubHost struct {
	reads    []events.PullState
	readErr  error
	mergeErr error
	read     int
	merged   []string
	// person and personErr answer NeedsPerson, asked counts its calls.
	person    string
	personErr error
	asked     int
	// pictures and picturesErr answer MissingPictures, looked is what it was
	// last given; carries and carriesErr answer CarriesPictures.
	pictures    string
	picturesErr error
	looked      []string
	carries     string
	carriesErr  error
	// notStarted and notStartedErr answer NotStartedChecks, jobsAsked counts
	// its calls.
	notStarted    []flow.NotStartedCheck
	notStartedErr error
	jobsAsked     int
	// files, gone, filesCut and filesErr answer PullFiles.
	files    []string
	gone     []string
	filesCut string
	filesErr error
	// required and requiredErr answer RequiredChecks, requiredAsked counts its calls.
	required      string
	requiredErr   error
	requiredAsked int
}

func (h *stubHost) RequiredChecks(context.Context, string, int, string) (string, error) {
	h.requiredAsked++
	return h.required, h.requiredErr
}

func (h *stubHost) PullFiles(context.Context, string, int, events.PullState) ([]string, []string, string, error) {
	return h.files, h.gone, h.filesCut, h.filesErr
}

func (h *stubHost) NeedsPerson(context.Context, string, int, events.PullState) (string, error) {
	h.asked++
	return h.person, h.personErr
}

func (h *stubHost) SyncNeedsPerson(context.Context, string, int, events.PullState, flow.SyncMerge) (string, string, error) {
	h.asked++
	return flow.RefusedWorkflowFiles, h.person, h.personErr
}

func (h *stubHost) MissingPictures(_ context.Context, _ string, _ int, _ events.PullState, _, looked []string) (string, string, error) {
	h.looked = looked
	if h.pictures == "" {
		return "", "", h.picturesErr
	}
	return flow.RefusedNoPictures, h.pictures, h.picturesErr
}

func (h *stubHost) CarriesPictures(context.Context, string, int, events.PullState) (string, error) {
	return h.carries, h.carriesErr
}

func (h *stubHost) NotStartedChecks(context.Context, string, string) ([]flow.NotStartedCheck, error) {
	h.jobsAsked++
	return h.notStarted, h.notStartedErr
}

func (h *stubHost) PullFacts(context.Context, string, int) (events.PullState, error) {
	if h.readErr != nil {
		return events.PullState{}, h.readErr
	}
	state := h.reads[min(h.read, len(h.reads)-1)]
	h.read++
	return state, nil
}

func (h *stubHost) Merge(_ context.Context, _ string, _ int, head, method string) (string, error) {
	h.merged = append(h.merged, head+" "+method)
	if h.mergeErr != nil {
		return "", h.mergeErr
	}
	return "cccccccccccccccccccccccccccccccccccccccc", nil
}

var approvedA = mergeRequest{Request: 9, Action: flow.Action{
	Kind: flow.ActionMerge, Pull: 12, Head: headA, Gates: []string{flow.GateChecksGreen, flow.GateApprovedCommit}, Method: "squash",
}}

func open(head, checks string) events.PullState {
	return events.PullState{State: events.StateOpen, Head: head, Mergeable: "MERGEABLE", Checks: checks, BaseChecks: "success"}
}

func TestTheMergeJudgesTheGatesByOneReadRightBeforeIt(t *testing.T) {
	t.Parallel()
	conflicting := open(headA, "success")
	conflicting.Mergeable = events.Conflicting
	// GitHub starts no checks for a pull request with a conflict.
	unchecked := open(headA, "")
	unchecked.Mergeable = events.Conflicting
	merged := open(headB, "success")
	merged.State = events.StateMerged
	closed := open(headA, "success")
	closed.State = events.StateClosed
	redBase := open(headA, "failure")
	redBase.BaseChecks = "failure"
	cases := []struct {
		name   string
		state  events.PullState
		typ    string
		reason string
		base   string
	}{
		{"green checks of the approved head", open(headA, "success"), flow.EventMergeDone, "", "success"},
		{"merged already", merged, flow.EventMergeDone, "", "success"},
		{"closed", closed, flow.EventMergeRefused, flow.RefusedClosed, "success"},
		{"another head", open(headB, "success"), flow.EventMergeRefused, flow.RefusedHeadChanged, "success"},
		{"red checks", open(headA, "failure"), flow.EventMergeRefused, flow.RefusedChecksFailed, "success"},
		{"red checks on a red base", redBase, flow.EventMergeRefused, flow.RefusedChecksFailed, "failure"},
		{"running checks", open(headA, ""), flow.EventMergeRefused, flow.RefusedChecksPending, "success"},
		{"a conflict", conflicting, flow.EventMergeRefused, flow.RefusedConflict, "success"},
		{"a conflict without checks", unchecked, flow.EventMergeRefused, flow.RefusedConflict, "success"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			host := &stubHost{reads: []events.PullState{c.state}}
			r := &Reactor{host: host}
			typ, o := r.merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
			if typ != c.typ || o.Reason != c.reason || o.BaseChecks != c.base || o.Request != 9 || o.Pull != 12 || o.Head != c.state.Head {
				t.Errorf("merge = %s %+v; want %s %q", typ, o, c.typ, c.reason)
			}
			wantMerges := 0
			if c.name == "green checks of the approved head" {
				wantMerges = 1
				if o.Commit == "" {
					t.Error("the merge commit is not recorded")
				}
			}
			// The files are asked for only when nothing else keeps the merge.
			if host.asked != wantMerges {
				t.Errorf("asked %d times whether a person has to merge, want %d", host.asked, wantMerges)
			}
			if len(host.merged) != wantMerges || host.read != 1 {
				t.Errorf("%d merges after %d reads; want %d after one read", len(host.merged), host.read, wantMerges)
			}
			if wantMerges == 1 && host.merged[0] != headA+" squash" {
				t.Errorf("merged %q, want the approved head with squash", host.merged[0])
			}
		})
	}
}

// Right after a push GitHub may answer for the head before it, or not know
// yet whether there is a conflict.
func TestAPullRequestIsReadAgainUntilTheAnswerIsForItsHead(t *testing.T) {
	t.Parallel()
	stale, unknown, clean := open(headA, ""), open(headB, ""), open(headB, "")
	stale.Mergeable, unknown.Mergeable = events.Conflicting, events.Unknown
	host := &stubHost{reads: []events.PullState{stale, unknown, clean}}
	r := &Reactor{host: host, pause: time.Millisecond}
	got := r.readPull(context.Background(), store.ItemRef{Repo: repo, Number: 7}, readRequest{Request: 9, Pull: 12, Head: headB})
	if got != (flow.PullRead{Request: 9, Pull: 12, Head: headB}) || host.read != 3 {
		t.Errorf("answer %+v after %d reads", got, host.read)
	}

	host = &stubHost{reads: []events.PullState{stale, stale, stale}}
	got = (&Reactor{host: host, pause: time.Millisecond}).readPull(context.Background(), store.ItemRef{Repo: repo, Number: 7},
		readRequest{Request: 9, Pull: 12, Head: headB})
	if got.Head != headA || got.Error == "" || host.read != conflictReads {
		t.Errorf("answer %+v after %d reads, want an error", got, host.read)
	}
}

func TestAMergeWithoutChecksAsksAgainForAConflict(t *testing.T) {
	t.Parallel()
	unknown, conflicting := open(headA, ""), open(headA, "")
	unknown.Mergeable, conflicting.Mergeable = events.Unknown, events.Conflicting
	host := &stubHost{reads: []events.PullState{unknown, conflicting}}
	typ, o := (&Reactor{host: host, pause: time.Millisecond}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedConflict || host.read != 2 {
		t.Errorf("merge = %s %+v after %d reads", typ, o, host.read)
	}
}

func TestAFailedMergeCallIsCheckedWithASecondRead(t *testing.T) {
	t.Parallel()
	timeout := errors.New("github: PUT /repos/{repo}/pulls/{number}/merge: context deadline exceeded")
	mergedLate := open(headA, "success")
	mergedLate.State = events.StateMerged

	// GitHub merged although the call failed: recorded as done, not tried
	// again.
	host := &stubHost{reads: []events.PullState{open(headA, "success"), mergedLate}, mergeErr: timeout}
	typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeDone || o.Error != "" || len(host.merged) != 1 || host.read != 2 {
		t.Errorf("merge = %s %+v after %d merges and %d reads", typ, o, len(host.merged), host.read)
	}

	// GitHub did not merge: recorded as failed with the error.
	host = &stubHost{reads: []events.PullState{open(headA, "success")}, mergeErr: timeout}
	typ, o = (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeFailed || o.Error != timeout.Error() || len(host.merged) != 1 || host.read != 2 {
		t.Errorf("merge = %s %+v after %d merges and %d reads", typ, o, len(host.merged), host.read)
	}

	// The head moved meanwhile: GitHub refused the sha; the second read says
	// why.
	host = &stubHost{reads: []events.PullState{open(headA, "success"), open(headB, "")}, mergeErr: errors.New("HTTP 409")}
	typ, o = (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedHeadChanged || o.Head != headB || o.Error != "HTTP 409" {
		t.Errorf("merge = %s %+v", typ, o)
	}
}

func TestAMergeWithoutAReadOrACodeHostFails(t *testing.T) {
	t.Parallel()
	host := &stubHost{readErr: errors.New("github: rate limit of GravionLabs/graphql")}
	typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeFailed || o.Error != host.readErr.Error() || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v after %d merges", typ, o, len(host.merged))
	}
	typ, o = (&Reactor{}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, approvedA)
	if typ != flow.EventMergeFailed || o.Error != "no code host is configured" {
		t.Errorf("merge = %s %+v", typ, o)
	}
}

func TestAMergeOnlyChecksTheGatesItNames(t *testing.T) {
	t.Parallel()
	only := approvedA
	only.Gates = []string{flow.GateApprovedCommit}
	host := &stubHost{reads: []events.PullState{open(headA, "")}}
	if typ, o := (&Reactor{host: host}).merge(context.Background(), store.ItemRef{Repo: repo, Number: 7}, only); typ != flow.EventMergeDone {
		t.Errorf("merge = %s %+v", typ, o)
	}
}

// The pictures are asked for by a merge that names paths only, before the
// question whether a person has to merge.
func TestTheMergeAsksForThePicturesOfTheNamedPaths(t *testing.T) {
	t.Parallel()
	pictured := approvedA
	pictured.Pictures = []string{"web/"}
	read := []events.PullState{open(headA, "success")}
	host := &stubHost{reads: read, pictures: "it lacks pictures", person: changesCI}
	typ, o := (&Reactor{host: host}).merge(context.Background(), ref(7), pictured)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedNoPictures || o.Error != "it lacks pictures" || host.asked != 0 || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
	host = &stubHost{reads: read, picturesErr: errors.New("HTTP 502")}
	typ, o = (&Reactor{host: host}).merge(context.Background(), ref(7), pictured)
	if typ != flow.EventMergeFailed || o.Error != "HTTP 502" || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
	host = &stubHost{reads: read}
	if typ, o = (&Reactor{host: host}).merge(context.Background(), ref(7), pictured); typ != flow.EventMergeDone {
		t.Errorf("with pictures: %s %+v", typ, o)
	}
	host = &stubHost{reads: read, pictures: "it lacks pictures"}
	if typ, o = (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA); typ != flow.EventMergeDone {
		t.Errorf("without paths: %s %+v", typ, o)
	}
}

// Nothing of the branch of the pictures is merged, also by a merge that asks for
// no picture.
func TestNothingOfTheBranchOfThePicturesIsMerged(t *testing.T) {
	t.Parallel()
	read := []events.PullState{open(headA, "success")}
	host := &stubHost{reads: read, carries: "it carries the branch"}
	typ, o := (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeRefused || o.Reason != flow.RefusedPicturesBranch || o.Error != "it carries the branch" || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
	host = &stubHost{reads: read, carriesErr: errors.New("HTTP 502")}
	typ, o = (&Reactor{host: host}).merge(context.Background(), ref(7), approvedA)
	if typ != flow.EventMergeFailed || o.Error != "HTTP 502" || len(host.merged) != 0 {
		t.Errorf("merge = %s %+v, merged %q", typ, o, host.merged)
	}
}

func (h *stubHost) DeleteMergedBranch(context.Context, string, int, string) (string, string, error) {
	return "", "", nil
}
