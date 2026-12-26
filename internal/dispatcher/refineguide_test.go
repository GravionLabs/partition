// The example of the guide to the refinement (#523).

package dispatcher

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

func TestTheExampleOfTheRefinementGuideIsReadAsItSays(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile("../../docs/refinement.md")
	if err != nil {
		t.Fatal(err)
	}
	// A comment of the example is the block after the line that names what it
	// is.
	comments := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)<!-- example: ([^\n]+) -->\n\n```text\n(.*?\n)```").FindAllStringSubmatch(string(page), -1) {
		comments[m[1]] = m[2]
	}
	for _, c := range []struct {
		name    string
		answer  bool
		all     bool
		numbers []int
	}{
		{name: "answer", answer: true},
		{name: "release all", all: true},
		{name: "release #12", numbers: []int{12}},
	} {
		text, ok := comments[c.name]
		if !ok {
			t.Errorf("the page has no example %q", c.name)
			continue
		}
		if got := isAnswer(text); got != c.answer {
			t.Errorf("%q: answer %v, want %v", c.name, got, c.answer)
		}
		if all, numbers := releaseAsked(text); all != c.all || !slices.Equal(numbers, c.numbers) {
			t.Errorf("%q: releases all %v and %v, want %v and %v", c.name, all, numbers, c.all, c.numbers)
		}
	}
}
