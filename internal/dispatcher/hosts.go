package dispatcher

import (
	"context"
	"errors"

	"github.com/GravionLabs/partition/internal/events"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// CodeHost is what the merge needs of the code host: one read of a pull
// request right before the merge, whether a person has to do it, and the merge
// of exactly one head commit.
type CodeHost interface {
	PullFacts(ctx context.Context, repo string, number int) (events.PullState, error)
	// RequiredChecks is the conclusion of the checks of the head like Checks of
	// PullFacts, but one that is not required by the base and still runs does
	// not count. It is empty when head is no longer the head.
	RequiredChecks(ctx context.Context, repo string, number int, head string) (string, error)
	// NotStartedChecks returns the failed checks of the commit whose job the
	// code host did not start. What it found is returned also with an error,
	// which says what could not be read.
	NotStartedChecks(ctx context.Context, repo, head string) ([]flow.NotStartedCheck, error)
	// WorkflowFiles returns the workflow files the pull request with these facts
	// changes, a renamed one with both of its names, or why no whole list of them
	// can be had.
	WorkflowFiles(ctx context.Context, repo string, number int, facts events.PullState) (files []string, why string, err error)
	// MayMergeWorkflows says why MergeWorkflows cannot merge in the repository,
	// empty when it can.
	MayMergeWorkflows(ctx context.Context, repo string) (string, error)
	// PullFiles returns the paths the pull request touches, a renamed file with
	// both of its own, or why no whole list of them can be had.
	PullFiles(ctx context.Context, repo string, number int, facts events.PullState) (files, gone []string, why string, err error)
	// SyncNeedsPerson says why only a person may merge the solution of a conflict
	// of a release pull request: it refuses a pull request that is not the one
	// asked for, and passes workflow files that are those of the default
	// branch. It returns the reason of the refusal and why, both empty when the
	// dispatcher may merge.
	SyncNeedsPerson(ctx context.Context, repo string, number int, facts events.PullState, sync flow.SyncMerge) (string, string, error)
	// CarriesPictures says why the merge of the pull request would bring
	// something of flow.PicturesBranch into its base, empty when it would not.
	CarriesPictures(ctx context.Context, repo string, number int, facts events.PullState) (string, error)
	// Merge merges the pull request only when head is its head, and returns
	// the commit the merge made.
	Merge(ctx context.Context, repo string, number int, head, method string) (string, error)
	// MergeWorkflows is Merge with the right to change workflow files.
	MergeWorkflows(ctx context.Context, repo string, number int, head, method string) (string, error)
	// DeleteMergedBranch deletes the head branch of a merged pull request. It
	// keeps one of another repository, one that is no longer at the merged
	// commit, the default branch, base, a protected branch and one another
	// open pull request is from or into, and says why in kept. A branch that is
	// gone already is no error.
	DeleteMergedBranch(ctx context.Context, repo string, number int, base string) (branch, kept string, err error)
}

// Tracker is what the reaction loop writes to the tracker: a handover, its
// end, the close of an issue and a report.
type Tracker interface {
	Handover(ctx context.Context, item store.ItemRef, reason string) error
	// Mark adds the mark of a handover again, without a comment; one that is
	// there already is no error.
	Mark(ctx context.Context, item store.ItemRef) error
	// Resume takes back the mark of a handover; one that is gone is no error.
	Resume(ctx context.Context, item store.ItemRef) error
	// Close closes the issue as completed with a comment that names the merged
	// pull request. One that is closed already is left alone, and a repeated
	// call repeats nothing.
	Close(ctx context.Context, item store.ItemRef, pull int) error
	// PublishReport writes the report as one comment with a mark, which a
	// repeated call changes, and closes the issue as completed. A report with
	// a security flaw of a public repository is withheld: the comment only
	// says that there is one, and the issue stays open.
	PublishReport(ctx context.Context, item store.ItemRef, report protocol.Report) (withheld bool, err error)
}

var errNoCodeHost = errors.New("no code host is configured")

var errNoTracker = errors.New("no tracker is configured")
