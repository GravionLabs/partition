package update

import (
	"cmp"
	"strings"
)

// A withdrawn release is one whose text starts with WithdrawnMark, the only
// thing partition update needs to refuse it. partition release withdraw writes
// a note below the mark and ends it with WithdrawnEnd.
const (
	WithdrawnMark = "<!-- partition: withdrawn -->"
	WithdrawnEnd  = "<!-- partition: end of the withdrawal -->"
	// ReasonHeading stands before the block of code that holds the reason.
	ReasonHeading = "Reason:"
)

// Withdrawal reports whether the text of a release marks it as withdrawn, and
// the reason it gives, empty when it gives none. The reason is text from the
// server: the caller makes it safe before it prints it.
func Withdrawal(body string) (reason string, withdrawn bool) {
	if !strings.HasPrefix(body, WithdrawnMark) {
		return "", false
	}
	note, _, _ := strings.Cut(strings.ReplaceAll(body, "\r\n", "\n"), WithdrawnEnd)
	_, after, ok := strings.Cut(note, "\n"+ReasonHeading+"\n\n")
	if !ok {
		return "", true
	}
	fence, block, ok := strings.Cut(after, "\n")
	if !ok || !strings.HasPrefix(fence, "```") {
		return "", true
	}
	reason, _, _ = strings.Cut(block, "\n"+fence)
	// The zero-width spaces that keep it from linking are not part of it.
	return strings.ReplaceAll(reason, "\u200b", ""), true
}

// Compare orders two versions as ParseVersion returns them, by the precedence
// of semantic versioning: -1 when a is older than b, 1 when it is newer.
func Compare(a, b string) int {
	coreA, preA, isPreA := strings.Cut(a, "-")
	coreB, preB, isPreB := strings.Cut(b, "-")
	if c := compareParts(coreA, coreB); c != 0 {
		return c
	}
	switch {
	case isPreA && isPreB:
		return compareParts(preA, preB)
	case isPreA:
		return -1
	case isPreB:
		return 1
	}
	return 0
}

// compareParts compares dot-separated identifiers: numbers by their value and
// before words, and the shorter list first when it begins the other.
func compareParts(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		numberX, numberY := isNumber(x), isNumber(y)
		var c int
		switch {
		case numberX && numberY:
			// As digits, so that no number is too big.
			x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			c = cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y))
		case numberX:
			c = -1
		case numberY:
			c = 1
		default:
			c = strings.Compare(x, y)
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}

func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
