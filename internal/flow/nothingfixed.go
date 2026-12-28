package flow

import (
	"fmt"
	"strings"
	"unicode"
)

// maxFixSummary bounds, in characters, what of the summary of a fix session
// goes into the reason of a handover.
const maxFixSummary = 500

// beginFix keeps the head a fix session starts from. asked says that a verdict
// changes asked for it; from is then the commit that review looked at.
func (d *decider) beginFix(from string, asked bool) {
	d.st.FixFrom, d.st.FixAsked = from, asked
}

// fix starts a fix that no verdict asks for.
func (d *decider) fix(findings string) Decision {
	d.leaveMerge()
	d.beginFix(d.st.Head, false)
	return d.start(StepFix, RoleFix, d.st.Branch, resultCommits, findings)
}

// fixFindings starts the fix a verdict changes asks for; reviewed is the commit
// it looked at.
func (d *decider) fixFindings(reviewed, findings string) Decision {
	d.leaveMerge()
	if reviewed == "" {
		reviewed = d.st.Head
	}
	d.beginFix(reviewed, true)
	return d.start(StepFix, RoleFix, d.st.Branch, resultCommits, findings)
}

// changedNothing follows the head a fix session ended with and says whether it
// is the second asked for by a review in a row that left the head where it was:
// the next review would ask for the same. A fix with a new head, an approval and
// giving the item back start the count anew. A fix for a red check or a conflict
// does not count.
func (d *decider) changedNothing(head string) bool {
	from, asked := d.st.FixFrom, d.st.FixAsked
	d.st.FixFrom, d.st.FixAsked = "", false
	switch {
	case from == "":
	case head != from:
		d.st.Unchanged = false
	case asked && d.st.Unchanged:
		return true
	case asked:
		d.st.Unchanged = true
	}
	return false
}

// nothingFixed hands over an item whose fix sessions go round. The summary is
// that of the last one.
func (d *decider) nothingFixed(summary string) Decision {
	said := "it gave no summary"
	if text := dataLine(summary, maxFixSummary); text != "" {
		said = "it said: " + text
	}
	return d.handover(CodeNothingFixed, fmt.Sprintf(
		"two fix sessions in a row changed nothing: #%d is still at %s, which the review asked to change; "+
			"read the last finding, decide it, and change the issue or the branch before you give the item back; of the last session %s",
		d.st.Pull, d.st.Head, said))
}

// dataLine writes a text of a session as data: on one line, cut to a number of
// characters and as code, so that in a comment it mentions and links nothing.
// The start of an HTML comment is broken up, as partition finds its marks in a
// text by it. It is empty for a text without a visible character.
func dataLine(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '`':
			return '\''
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, text)
	if text = strings.Join(strings.Fields(text), " "); text == "" {
		return ""
	}
	return "`" + strings.ReplaceAll(cut(text, limit), "<!--", "<\u200b!--") + "`"
}
