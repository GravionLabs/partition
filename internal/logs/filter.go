package logs

import (
	"cmp"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The course of a session, its texts and tool calls, is more likely to hold a
// secret than a log line, so it has a filter of its own: it also finds a secret
// that a line break splits.

const (
	// filterWindow bounds what Cut looks at, so a huge output does not hold up
	// the reading of a session. filterMargin of its end is not sent: a secret
	// the window cuts in two is not recognized there.
	filterWindow = 64 << 10
	filterMargin = 8 << 10
	// minSecret is the shortest known value that is replaced: a shorter one
	// would blank words that have nothing to do with it.
	minSecret = 6
)

// Session returns a logger whose lines go to the viewer of log only, not to
// the terminal, with the attributes of log, and a filter that knows the
// secrets of the viewer and those given. ok is false when log has no viewer.
func Session(log *slog.Logger, secrets ...string) (viewer *slog.Logger, filter *Filter, ok bool) {
	h, ok := log.Handler().(*handler)
	if !ok {
		return nil, nil, false
	}
	next := *h
	next.quiet = true
	h.shipper.mu.Lock()
	defer h.shipper.mu.Unlock()
	return slog.New(&next), NewFilter(slices.Concat(h.shipper.secrets, secrets)...), true
}

// Filter replaces secrets in a text.
type Filter struct {
	secrets []string // without line breaks
}

// NewFilter returns a filter for the known values and the shapes of
// credentials.
func NewFilter(secrets ...string) *Filter {
	f := &Filter{}
	for _, s := range secrets {
		if s, _ = joinLines(strings.TrimSpace(s)); len(s) >= minSecret {
			f.secrets = append(f.secrets, s)
		}
	}
	return f
}

// split is the pattern of any of the words, also with line breaks and the
// indentation after them between its characters.
func split(words ...string) string {
	for i, word := range words {
		chars := strings.Split(word, "")
		for j, c := range chars {
			chars[j] = regexp.QuoteMeta(c)
		}
		words[i] = strings.Join(chars, `(?:[\r\n]\s*)?`)
	}
	return "(?:" + strings.Join(words, "|") + ")"
}

// keyMarker is the pattern of the line that begins or ends a private key. A
// line break may also stand for a space of it.
func keyMarker(word string) string {
	return split("-----"+word) + `[A-Z\s]*` + split("PRIVATE") + `\s*` + split("KEY") + `[A-Z\s]*` + split("-----")
}

// Shapes that may run over several lines as they are.
var blockShapes = []*regexp.Regexp{
	regexp.MustCompile(`(?s)` + keyMarker("BEGIN") + `.*?(?:` + keyMarker("END") + `|$)`),
	// The end of a block whose beginning is missing.
	regexp.MustCompile(`(?s)^.*` + keyMarker("END")),
}

// A header with its value, also when that is on the next line, and a token
// after its scheme. The quote after a header name may be escaped, as in JSON
// within JSON. A line break may split the name and the scheme, and both values
// may go on in the next lines, see continued.
var (
	headerShape = regexp.MustCompile(`(?i)` + split("authorization", "x-seq-apikey", "x-api-key") + `\s*(?:\\*["'])?\s*[:=]\s*` +
		`(?:\\*["'])?(?:` + split("token", "bearer", "basic", "digest", "negotiate") + `\s+)?[^\r\n]*`)
	schemeShape = regexp.MustCompile(`(?i)\b` + split("bearer", "basic") + `\s+([A-Za-z0-9._~+/=-]+)`)
)

// endsValue says that a text ends within a value: a quote or the like closes it.
var endsValue = regexp.MustCompile(`[A-Za-z0-9._~+/=-]$`)

// nextPart is what may be the rest of a value in the line after it.
var nextPart = regexp.MustCompile(`^[ \t]*\r?\n[ \t]*[A-Za-z0-9._~+/=-]+`)

// continued returns where the value that ends at end really ends: a line break
// may split it. The first word of a following line is taken as its rest, unless
// it names a header. That may replace a word too many, never one too few.
func continued(text string, end int) int {
	for endsValue.MatchString(strings.TrimRight(text[max(end-64, 0):end], " \t")) {
		m := nextPart.FindStringIndex(text[end:])
		if m == nil {
			return end
		}
		if rest := text[end+m[1]:]; rest == ":" || len(rest) > 1 && rest[0] == ':' && strings.IndexByte(" \t\r\n", rest[1]) >= 0 {
			return end
		}
		end += m[1]
	}
	return end
}

// Shapes of one word, looked for also with the line breaks removed. They have
// no \b: joining lines takes the boundary before them away.
var wordShapes = []*regexp.Regexp{
	regexp.MustCompile(`(gh[a-z]_|github_pat_|ptn_|sk-ant-)[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`),
}

// userinfoShape is the user and password of a URL, up to the last @.
var userinfoShape = regexp.MustCompile(`://([^/\s"'?#]+)@`)

// Clean returns text with every secret it finds replaced by [redacted].
func (f *Filter) Clean(text string) string {
	var found [][2]int
	find := func(in string, at func(start, end int) [2]int) {
		for _, secret := range f.secrets {
			for from := 0; ; {
				i := strings.Index(in[from:], secret)
				if i < 0 {
					break
				}
				found = append(found, at(from+i, from+i+len(secret)))
				from += i + 1
			}
		}
		for _, shape := range wordShapes {
			for _, m := range shape.FindAllStringIndex(in, -1) {
				found = append(found, at(m[0], m[1]))
			}
		}
		for _, m := range userinfoShape.FindAllStringSubmatchIndex(in, -1) {
			found = append(found, at(m[2], m[3]))
		}
	}
	same := func(start, end int) [2]int { return [2]int{start, end} }
	find(text, same)
	for _, shape := range blockShapes {
		for _, m := range shape.FindAllStringIndex(text, -1) {
			found = append(found, same(m[0], m[1]))
		}
	}
	// A match that ends within the value before it is replaced with that value:
	// walking on from it again would take quadratic time. One that only starts
	// there is not skipped, its token may stand behind that value.
	end := 0
	for _, m := range headerShape.FindAllStringIndex(text, -1) {
		if m[1] <= end {
			continue
		}
		end = continued(text, m[1])
		found = append(found, same(m[0], end))
	}
	end = 0
	for _, m := range schemeShape.FindAllStringSubmatchIndex(text, -1) {
		if m[1] <= end {
			continue
		}
		// A shorter word is no token.
		if end = continued(text, m[1]); end-m[2] >= 8 {
			found = append(found, same(m[0], end))
		}
	}
	if joined, at := joinLines(text); at != nil {
		find(joined, func(start, end int) [2]int { return [2]int{at[start], at[end-1] + 1} })
	}
	if len(found) == 0 {
		return text
	}
	slices.SortFunc(found, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	var out strings.Builder
	done := 0
	for i := 0; i < len(found); {
		start, end := found[i][0], found[i][1]
		for i++; i < len(found) && found[i][0] <= end; i++ {
			end = max(end, found[i][1])
		}
		out.WriteString(text[done:start])
		out.WriteString(redacted)
		done = end
	}
	out.WriteString(text[done:])
	return out.String()
}

// Cut filters text and then cuts it at limit characters, with a note.
func (f *Filter) Cut(text string, limit int) string {
	long := len(text) > filterWindow
	if long {
		text = strings.ToValidUTF8(text[:filterWindow], "")
	}
	text = f.Clean(text)
	if long {
		text = strings.ToValidUTF8(text[:max(len(text)-filterMargin, 0)], "")
	}
	if utf8.RuneCountInString(text) > limit {
		n := 0
		for i := range text {
			if n == limit {
				text, long = text[:i], true
				break
			}
			n++
		}
	}
	if long {
		text += " [cut]"
	}
	return text
}

// joinLines removes the line breaks and the indentation after them, and says
// for each byte that is left where it was. at is nil without a line break.
func joinLines(text string) (joined string, at []int) {
	if !strings.ContainsAny(text, "\r\n") {
		return text, nil
	}
	out := make([]byte, 0, len(text))
	at = make([]int, 0, len(text))
	broken := false
	for i := range len(text) {
		switch c := text[i]; {
		case c == '\r' || c == '\n':
			broken = true
		case broken && (c == ' ' || c == '\t'):
		default:
			broken = false
			out, at = append(out, c), append(at, i)
		}
	}
	return string(out), at
}
