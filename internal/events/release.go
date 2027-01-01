package events

import (
	"errors"
	"strconv"
	"strings"

	"github.com/GravionLabs/partition/internal/store"
)

// The release of an issue with the app (ADR 0009): a person released a text,
// and the dispatcher writes the ready mark for them, or the dispatcher releases
// the repair of a red base (ADR 0017). All three are events of the dispatcher
// and of no item, so they wake no flow.
const (
	// IssueReleased is the record of a release. The reader counts a mark of
	// partition's app only when it holds one for the issue and the hash.
	IssueReleased = "issue.released"
	// IssueReleaseMarked says that the mark and the accept label of a release
	// are written, IssueReleaseEnded that they are never written.
	IssueReleaseMarked = "issue.release_marked"
	IssueReleaseEnded  = "issue.release_ended"
)

// Release is the payload of the three events of a release.
type Release struct {
	Repo  string `json:"repo"`
	Issue int    `json:"issue"`
	// Kind is empty for a release by a person and ReleaseKindRedRepair for one
	// of the dispatcher (ADR 0017).
	Kind string `json:"kind,omitempty"`
	// BodySHA256 is the hash of the released text, as the ready mark has it.
	BodySHA256 string `json:"body_sha256"`
	// By is who released the text, a person or with Kind the dispatcher, Reason why the dispatcher marks
	// it.
	By string `json:"by"`
	// ByKind says what By names: ByUser a user of partition, ByGitHub a
	// GitHub login. It is empty for a release of the dispatcher and in a
	// record from before the field.
	ByKind string `json:"by_kind,omitempty"`
	Reason string `json:"reason"`
	// Ended says why nothing is written, in IssueReleaseEnded.
	Ended string `json:"ended,omitempty"`
	// NoAccept writes the mark without the accept label, for an issue a person
	// works on.
	NoAccept bool `json:"no_accept,omitempty"`
	// LabelEvent is the id of the label event of a release by the accepted
	// label, and TextSHA256 the hash of the title and text it released:
	// nothing is written for another title either.
	LabelEvent int64  `json:"label_event,omitempty"`
	TextSHA256 string `json:"text_sha256,omitempty"`
}

// What the name of the person who released a text is, see Release.ByKind.
const (
	ByUser   = store.ReleasedByUser
	ByGitHub = store.ReleasedByGitHub
)

// ErrReleaseEnded says that a release can never be written: the issue is no
// longer as it was released.
var ErrReleaseEnded = errors.New("the release has ended")

// ReleaseKey is the key of the first record of a release of a text of an issue,
// which every later one of the same text follows, so it says whether the text
// was ever released. The repository is written in lower case.
func ReleaseKey(repo string, issue int, bodySHA256 string) string {
	return subject(strings.ToLower(repo), issue) + IssueReleased + "/" + bodySHA256
}

// ReleaseAgainKey is the key of a record that follows the record of the same
// text whose outcome is at the position.
func ReleaseAgainKey(repo string, issue int, bodySHA256 string, after int64) string {
	return ReleaseKey(repo, issue, bodySHA256) + "/" + strconv.FormatInt(after, 10)
}

// ReleaseOutcomeKey is the key of the outcome of the record with the key.
func ReleaseOutcomeKey(record string) string { return ReleaseOutcomePrefix + record }

// ReleaseOutcomePrefix comes before the key of the record in that of its
// outcome.
const ReleaseOutcomePrefix = "release_done/"
