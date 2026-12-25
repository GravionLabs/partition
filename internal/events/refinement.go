// The collecting issue of a refine run (#511): the lines by which the
// dispatcher finds it and its comments again.

package events

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// RefineCommented is the event of a comment of an author with write access in
// an open collecting issue.
const RefineCommented = "refine.commented"

// RefineCommentKey is one per comment: a later edit appends nothing.
func RefineCommentKey(repo string, issue int, comment int64) string {
	return fmt.Sprintf("%s#%d/%s/%d", repo, issue, RefineCommented, comment)
}

// RefineComment is the payload of RefineCommented.
type RefineComment struct {
	Repo string `json:"repo"`
	// Issue is the collecting issue.
	Issue  int       `json:"issue"`
	ID     int64     `json:"id"`
	Author string    `json:"author"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	// Edited says that the comment was edited before it was first read; it
	// releases nothing.
	Edited bool `json:"edited,omitempty"`
}

// RefinementMark is the first line of the collecting issue of a run. of tells
// runs of one number apart, for example those of two instances.
func RefinementMark(run int, of string) string {
	return fmt.Sprintf("<!-- partition:refinement run=%d of=%s -->", run, of)
}

// RefinementCommentMark is the first line of a comment of a collecting issue;
// what names its content, part and parts count from 1.
func RefinementCommentMark(run int, what string, part, parts int) string {
	return fmt.Sprintf("<!-- partition:refinement-comment run=%d %s part=%d of=%d -->", run, what, part, parts)
}

// RefinedWrite is what a release writes to an issue of a run.
type RefinedWrite struct {
	// FromSHA256 is the hash of the title and text the version was made from
	// (protocol.TextSHA256). The title and text are written only over these.
	FromSHA256 string
	Title      string
	Body       string
	// Blockers are issues as #<n> or <owner>/<repo>#<n> that are to block it.
	Blockers []string
}

// ErrRefineRefused says that a release of an issue of a run can never be
// written; what follows it names why.
var ErrRefineRefused = errors.New("not released")

// Refused is an ErrRefineRefused with its reason.
func Refused(reason string) error { return fmt.Errorf("%w: %s", ErrRefineRefused, reason) }

// RefusedReason is the reason of an ErrRefineRefused.
func RefusedReason(err error) string {
	return strings.TrimPrefix(err.Error(), ErrRefineRefused.Error()+": ")
}

// FirstLine is the first line of a text, without its line ending.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSuffix(line, "\r")
}

// RefinedIssue is an issue of a run as it is now.
type RefinedIssue struct {
	Title, Body string
	Open        bool
	Labels      []string
	// Gone says that it was deleted or moved to another repository.
	Gone bool
}
