// The collecting issue of a refine run (#511): the lines by which the
// dispatcher finds it and its comments again.

package events

import (
	"fmt"
	"strings"
)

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

// FirstLine is the first line of a text, without its line ending.
func FirstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSuffix(line, "\r")
}

// RefinedIssue is an issue of a run as it is now.
type RefinedIssue struct {
	Title, Body string
	Open        bool
	// Gone says that it was deleted or moved to another repository.
	Gone bool
}
