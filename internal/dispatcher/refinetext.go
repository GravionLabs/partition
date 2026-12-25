// The texts of the collecting issue of a refine run and of its comments
// (#511). Whatever a session or a person wrote stands in a code block that it
// cannot end, where GitHub mentions nobody and renders nothing, and with no mark
// and no release line that would have an effect.

package dispatcher

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/GravionLabs/partition/internal/events"
)

const (
	// githubLimit is the number of characters GitHub takes in a body or a
	// comment.
	githubLimit = 65536
	// partHead is the room kept for the first lines of a comment.
	partHead = 300
	// diffCells bounds the table of the line difference; beyond it the changed
	// middle of the two texts is shown as removed and added as a whole.
	diffCells = 4_000_000
	// diffContext is the number of unchanged lines around a change.
	diffContext = 3
)

var (
	effectMark = regexp.MustCompile(`(?i)<!--(\s*(?:ready:|partition\b))`)
	effectLine = regexp.MustCompile(`(?m)^([ \t]*)(/release)`)
)

// asShown is a text as it is shown in a code block: with control and invisible
// characters made visible, and with a mark and a release line broken.
func asShown(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	for _, r := range text {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' ||
			unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r)) {
			b.WriteString("<U+" + strings.ToUpper(strconv.FormatInt(int64(r), 16)) + ">")
			continue
		}
		b.WriteRune(r)
	}
	out := effectMark.ReplaceAllString(b.String(), "<!- -$1")
	return effectLine.ReplaceAllString(out, "$1· $2")
}

// backticks is a fence that no line of the text can end.
func backticks(text string) string {
	longest, run := 2, 0
	for _, r := range text {
		if r != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return strings.Repeat("`", longest+1)
}

// block is a piece of a comment: lines of the dispatcher, or with code the text
// of a session or a person, which is shown in a code block, folded under the
// summary when it has one.
type block struct {
	text    string
	code    string
	summary string
}

func plain(text string) block       { return block{text: text} }
func code(lang, text string) block  { return block{code: lang, text: asShown(text)} }
func folded(sum, text string) block { return block{code: "text", summary: sum, text: asShown(text)} }
func (b block) frame() (string, string) {
	if b.code == "" {
		return "", "\n"
	}
	fence := backticks(b.text)
	open, end := fence+b.code+"\n", "\n"+fence+"\n\n"
	if b.summary != "" {
		open, end = "<details><summary>"+b.summary+"</summary>\n\n"+open, end+"</details>\n\n"
	}
	return open, end
}

func (b block) String() string {
	open, end := b.frame()
	return open + b.text + end
}

func length(s string) int { return utf8.RuneCountInString(s) }

// pack writes the blocks into as few texts of at most room characters as they
// need. A block that does not fit goes on in the next text, inside a code block
// of its own; no character is left out. A line longer than a text is broken.
func pack(blocks []block, room int) []string {
	var parts []string
	var b strings.Builder
	used := 0
	flush := func() {
		if used > 0 {
			parts = append(parts, b.String())
			b.Reset()
			used = 0
		}
	}
	for _, bl := range blocks {
		open, end := bl.frame()
		frame := length(open) + length(end)
		if n := frame + length(bl.text); used+n <= room {
			b.WriteString(bl.String())
			used += n
			continue
		} else if n <= room {
			flush()
			b.WriteString(bl.String())
			used = n
			continue
		}
		var held []string
		size := 0
		emit := func() {
			if len(held) > 0 {
				b.WriteString(open + strings.Join(held, "\n") + end)
				used += frame + size
				held, size = nil, 0
			}
		}
		for _, line := range strings.Split(bl.text, "\n") {
			for {
				n := length(line)
				if len(held) > 0 {
					n++
				}
				if used+frame+size+n <= room {
					held, size = append(held, line), size+n
					break
				}
				if used > 0 || len(held) > 0 {
					// A line that fits into an empty text goes there whole.
					emit()
					flush()
					continue
				}
				runes := []rune(line)
				cut := max(1, room-frame)
				held, size = []string{string(runes[:cut])}, cut
				line = string(runes[cut:])
				emit()
				flush()
			}
		}
		emit()
	}
	flush()
	return parts
}

// refinementComments are the comments of the blocks: each starts with its mark
// and the title, with its part when there are several.
func refinementComments(run int, what, title string, blocks []block) []string {
	parts := pack(blocks, githubLimit-partHead)
	out := make([]string, len(parts))
	for i, p := range parts {
		head := "**" + title + "**"
		if len(parts) > 1 {
			head += " (part " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(parts)) + ")"
		}
		out[i] = events.RefinementCommentMark(run, what, i+1, len(parts)) + "\n" + head + "\n\n" + p
	}
	return out
}

// lineDiff is the difference of two texts line by line, with "-", "+" and " "
// before each line and a line "@@" where unchanged lines are left out; empty
// when the texts are equal.
func lineDiff(old, new string) string {
	a, b := strings.Split(old, "\n"), strings.Split(new, "\n")
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	var lines []string
	for _, l := range a[:head] {
		lines = append(lines, " "+l)
	}
	x, y := a[head:len(a)-tail], b[head:len(b)-tail]
	i, j := 0, 0
	if len(x)*len(y) <= diffCells {
		// common[i][j] is the length of the longest common lines of x[i:] and
		// y[j:].
		common := make([][]int32, len(x)+1)
		for i := range common {
			common[i] = make([]int32, len(y)+1)
		}
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					common[i][j] = common[i+1][j+1] + 1
				} else {
					common[i][j] = max(common[i+1][j], common[i][j+1])
				}
			}
		}
		for i < len(x) && j < len(y) {
			switch {
			case x[i] == y[j]:
				lines = append(lines, " "+x[i])
				i, j = i+1, j+1
			case common[i+1][j] >= common[i][j+1]:
				lines = append(lines, "-"+x[i])
				i++
			default:
				lines = append(lines, "+"+y[j])
				j++
			}
		}
	}
	for _, l := range x[i:] {
		lines = append(lines, "-"+l)
	}
	for _, l := range y[j:] {
		lines = append(lines, "+"+l)
	}
	for _, l := range a[len(a)-tail:] {
		lines = append(lines, " "+l)
	}
	shown := make([]bool, len(lines))
	for i, l := range lines {
		if l[0] == ' ' {
			continue
		}
		for j := max(0, i-diffContext); j < min(len(lines), i+diffContext+1); j++ {
			shown[j] = true
		}
	}
	var out []string
	gap := false
	for i, l := range lines {
		if !shown[i] {
			gap = true
			continue
		}
		if gap {
			out, gap = append(out, "@@"), false
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
