package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Verdicts of a refinement.
const (
	// RefinementFine says that the issue is fine as it is.
	RefinementFine = "fine"
	// RefinementChanged comes with a new text.
	RefinementChanged = "changed"
	// RefinementQuestions comes with a new text and questions.
	RefinementQuestions = "questions"
	// RefinementClosed says that the issue is not open, so it was not refined.
	// It comes with the title and text as read, which may lack any part.
	RefinementClosed = "closed"
)

// MaxRefinementParts is the number of parts a split has at most, as the
// schemas of the results say.
const MaxRefinementParts = 6

// Refinement is the result shape refinement: what the session of a refine task
// says about one issue. The limits are those of result-refinement.schema.json;
// ValidateResult holds the rules a JSON Schema cannot express.
type Refinement struct {
	Verdict string `json:"verdict"`
	// TextSHA256 is the hash of the title and text the session read, see
	// TextSHA256.
	TextSHA256 string `json:"text_sha256"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	// Blockers are issues as #<n> or <owner>/<repo>#<n>.
	Blockers []string `json:"blockers"`
	Size     string   `json:"size"`
	// SameFiles are the open issues that will change the same files.
	SameFiles []string             `json:"same_files"`
	Parts     []RefinementPart     `json:"parts,omitempty"`
	Questions []RefinementQuestion `json:"questions"`
}

// RefinementPart is one part of a split issue.
type RefinementPart struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// Blockers are issues, or earlier parts as "part <n>", counted from 1.
	Blockers []string `json:"blockers"`
}

// RefinementQuestion is what a person has to decide.
type RefinementQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	// Recommendation is the number of the recommended option, from 1.
	Recommendation int    `json:"recommendation"`
	Reason         string `json:"reason"`
}

// TextSHA256 is the hash of the title and text of an issue: the SHA-256 of the
// title, a line feed and the body, with LF line endings.
func TextSHA256(title, body string) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(title+"\n"+body, "\r\n", "\n")))
	return hex.EncodeToString(sum[:])
}

var (
	// partitionMark is a ready mark or a mark of partition.
	partitionMark = regexp.MustCompile(`(?i)<!--\s*(ready:|partition\b)`)
	releaseLine   = regexp.MustCompile(`^\s*/release`)
	lineEnd       = regexp.MustCompile(`\r\n|\r|\n`)

	// hidden is what a person does not read as text of the issue.
	hidden      = regexp.MustCompile("(?m)<!--[\\s\\S]*?-->|^[ \t]*```[\\s\\S]*?^[ \t]*```")
	touchesPath = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Touches:[ \t]*\S`)
	testsLine   = regexp.MustCompile(`(?m)^[ \t]*(?:[-*][ \t]+)?Tests:[ \t]*\S`)
	criteria    = regexp.MustCompile(`(?i)^#{1,6}[ \t]+acceptance criteria[ \t]*:?[ \t]*$`)
	listEntry   = regexp.MustCompile(`^[ \t]*(?:[-*+]|\d+[.)])[ \t]+\S`)
	// headingLine tells a heading from a line that begins with an issue number.
	headingLine = regexp.MustCompile(`^#{1,6}(?:\s|$)`)
)

// under returns the lines below the heading at i, up to the next heading of
// its level or above.
func under(lines []string, i int) []string {
	level := func(line string) int { return strings.Count(headingLine.FindString(line), "#") }
	rest := lines[i+1:]
	if end := slices.IndexFunc(rest, func(next string) bool {
		return level(next) > 0 && level(next) <= level(lines[i])
	}); end >= 0 {
		return rest[:end]
	}
	return rest
}

// section reports whether the lines hold a heading of the name with text below
// it, or a line "name: text".
func section(lines []string, name string) bool {
	heading := regexp.MustCompile(`(?i)^#{1,6}[ \t]+` + name + `[ \t]*:?[ \t]*$`)
	inline := regexp.MustCompile(`(?i)^(?:[-*][ \t]+)?(?:\*\*)?` + name + `:(?:\*\*)?[ \t]*\S`)
	for i, line := range lines {
		if inline.MatchString(line) {
			return true
		}
		if heading.MatchString(line) && slices.ContainsFunc(under(lines, i), func(next string) bool {
			return strings.TrimSpace(next) != "" && !headingLine.MatchString(next)
		}) {
			return true
		}
	}
	return false
}

// visibleText is the body with LF line endings, without comments and code
// fences.
func visibleText(body string) string {
	return hidden.ReplaceAllString(lineEnd.ReplaceAllString(body, "\n"), "")
}

// hasCriteria reports whether a heading of acceptance criteria has a list.
func hasCriteria(lines []string) bool {
	for i := range lines {
		if criteria.MatchString(lines[i]) && slices.ContainsFunc(under(lines, i), listEntry.MatchString) {
			return true
		}
	}
	return false
}

// missingFromBody names what the body of an issue lacks.
func missingFromBody(body string) string {
	text := visibleText(body)
	lines := strings.Split(text, "\n")
	switch {
	case !hasCriteria(lines):
		return "acceptance criteria, a heading with a list"
	case !testsLine.MatchString(text):
		return "a `Tests:` line"
	case !touchesPath.MatchString(text):
		return "a `Touches:` line"
	case !section(lines, "risks?"):
		return "the risk"
	case !section(lines, "out of scope"):
		return "what is out of scope"
	}
	return ""
}

// checkText refuses a ready mark, a release line and a mark of partition in a
// returned text.
func checkText(field, text string) error {
	if partitionMark.MatchString(text) {
		return fmt.Errorf("%s: holds a ready mark or a mark of partition", field)
	}
	if slices.ContainsFunc(lineEnd.Split(text, -1), releaseLine.MatchString) {
		return fmt.Errorf("%s: a line begins with /release", field)
	}
	return nil
}

// checkRefinement holds the rules of a refinement that its schema cannot
// express. Every error names the field.
func checkRefinement(data []byte) error {
	var r Refinement
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	texts := [][2]string{{"title", r.Title}, {"body", r.Body}}
	bodies := [][2]string{{"body", r.Body}}
	for i, p := range r.Parts {
		at := "parts/" + strconv.Itoa(i) + "/"
		texts = append(texts, [2]string{at + "title", p.Title}, [2]string{at + "body", p.Body})
		bodies = append(bodies, [2]string{at + "body", p.Body})
		if err := checkPartBlockers(at, i, p.Blockers); err != nil {
			return err
		}
	}
	for i, q := range r.Questions {
		at := "questions/" + strconv.Itoa(i) + "/"
		texts = append(texts, [2]string{at + "question", q.Question}, [2]string{at + "reason", q.Reason})
		for j, o := range q.Options {
			texts = append(texts, [2]string{at + "options/" + strconv.Itoa(j), o})
		}
		if q.Recommendation > len(q.Options) {
			return fmt.Errorf("%srecommendation: there is no option %d", at, q.Recommendation)
		}
	}
	for _, t := range texts {
		if err := checkText(t[0], t[1]); err != nil {
			return err
		}
	}
	unchanged := r.Verdict == RefinementFine || r.Verdict == RefinementClosed
	switch {
	case unchanged && TextSHA256(r.Title, r.Body) != r.TextSHA256:
		return fmt.Errorf("verdict: %s, but title or body is not the text of text_sha256", r.Verdict)
	case unchanged && len(r.Parts) > 0:
		return fmt.Errorf("parts: the verdict %s has no split", r.Verdict)
	case r.Verdict == RefinementQuestions && len(r.Questions) == 0:
		return errors.New("questions: the verdict questions needs at least one")
	case r.Verdict != RefinementQuestions && len(r.Questions) > 0:
		return fmt.Errorf("questions: the verdict %s has none", r.Verdict)
	case r.Verdict == RefinementClosed:
		return nil
	}
	for _, b := range bodies {
		if missing := missingFromBody(b[1]); missing != "" {
			return fmt.Errorf("%s: lacks %s", b[0], missing)
		}
	}
	return nil
}

// checkPartBlockers refuses a part that waits for itself or a later one; i
// counts the part from 0, at is its field.
func checkPartBlockers(at string, i int, blockers []string) error {
	for _, b := range blockers {
		if n, ok := strings.CutPrefix(b, "part "); ok {
			if number, err := strconv.Atoi(n); err != nil || number > i {
				return fmt.Errorf("%sblockers: %q is not an earlier part", at, b)
			}
		}
	}
	return nil
}
