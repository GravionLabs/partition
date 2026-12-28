// The texts every proposal shares: the Touches: line, and the words of a
// session, cut, cleaned and set in a code fence.

package dispatcher

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/GravionLabs/partition/internal/events"
)

// Lengths to which the free text of an entry is cut.
const (
	proposalSubject = 200
	proposalShort   = 100
	proposalText    = 1000
)

var pathForm = regexp.MustCompile(`^[A-Za-z0-9_.\[\]-]+(/[A-Za-z0-9_.\[\]-]+)*/?$`)

// pathSection writes the Touches: line of the files the log knows about.
func pathSection(b *strings.Builder, paths []string, listed ...string) {
	b.WriteString("\n## Paths\n\n")
	if len(paths) == 0 {
		b.WriteString("The log names no file for this evidence, so there is no `Touches:` line. " + touchesNeeded)
	} else {
		var protected []string
		for _, p := range paths {
			if holdsProtected(p, listed) {
				protected = append(protected, events.Code(p))
			}
		}
		fmt.Fprintf(b, "Touches: %s\n\nThese are the files the issues of the evidence named.\n", strings.Join(paths, ", "))
		if len(protected) > 0 {
			fmt.Fprintf(b, "\n**This proposal touches protected paths** (ADR 0009): %s. No session changes them without a person.\n",
				strings.Join(protected, ", "))
		}
	}
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// visible drops what clean drops and the other characters nobody sees, and
// takes the backticks and tildes out, so that no text closes its fence.
func visible(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '`' || r == '~':
			return '\''
		case r == '\u2028' || r == '\u2029':
			return '\n'
		case unicode.Is(unicode.Variation_Selector, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r):
			return -1
		}
		return r
	}, clean(strings.ReplaceAll(text, "\r", "\n")))
}

func quotedText(text string, n int) string { return cut(visible(text), n) }

func quotedLine(text string, n int) string {
	return cut(strings.Join(strings.Fields(visible(text)), " "), n)
}

// fence writes a text as a block of code. The text has no backtick.
func fence(b *strings.Builder, text string) {
	b.WriteString("```text\n" + text + "\n```\n")
}
