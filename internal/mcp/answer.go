// What a tool returns: a JSON object, cut to a size an agent can read, which
// says what it left out.

package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxAnswerBytes bounds the text of an answer.
	maxAnswerBytes = 60 << 10
	// maxEntries bounds each list of an answer.
	maxEntries = 100
	// maxTextRunes bounds each text of an answer.
	maxTextRunes = 2000
)

// answer is the object a tool returns.
type answer struct {
	fields map[string]any
	lists  []*list
	// notes say what a tool left out beside the entries of its lists.
	notes []string
}

// list is a list of an answer that may be cut.
type list struct {
	name    string
	entries []any
	// newest says that the list is the oldest first and its end matters, so a
	// cut drops its start.
	newest bool
	// dropped counts the entries that are not in entries any more.
	dropped int
}

func newAnswer() *answer { return &answer{fields: map[string]any{}} }

func (a *answer) list(name string) *list {
	l := &list{name: name, entries: []any{}}
	a.lists = append(a.lists, l)
	return l
}

func (l *list) add(entry any) { l.entries = append(l.entries, entry) }

// text encodes the answer with at most limit bytes, by dropping entries of the
// longest list. "left_out" says how many entries and characters are missing.
func (a *answer) text(limit int) (string, error) {
	drop := func(l *list, keep int) {
		n := len(l.entries) - keep
		if n <= 0 {
			return
		}
		if l.newest {
			l.entries = l.entries[n:]
		} else {
			l.entries = l.entries[:keep]
		}
		l.dropped += n
	}
	for _, l := range a.lists {
		drop(l, maxEntries)
	}
	for {
		characters := 0
		object := map[string]any{}
		for name, value := range a.fields {
			clean, err := sanitize(value, &characters)
			if err != nil {
				return "", err
			}
			object[name] = clean
		}
		var longest *list
		size := 0
		for _, l := range a.lists {
			clean, err := sanitize(l.entries, &characters)
			if err != nil {
				return "", err
			}
			object[l.name] = clean
			data, err := marshal(clean)
			if err != nil {
				return "", err
			}
			if len(l.entries) > 0 && len(data) > size {
				longest, size = l, len(data)
			}
		}
		left := slices.Clone(a.notes)
		for _, l := range a.lists {
			if n := l.dropped; n > 0 {
				which := "last"
				if l.newest {
					which = "oldest"
				}
				left = append(left, fmt.Sprintf("the %s %d entries of %s", which, n, l.name))
			}
		}
		if characters > 0 {
			left = append(left, fmt.Sprintf("%d characters of long texts", characters))
		}
		if len(left) > 0 {
			object["left_out"] = left
		}
		data, err := marshal(object)
		if err != nil {
			return "", err
		}
		if len(data) <= limit || longest == nil {
			return string(data), nil
		}
		drop(longest, len(longest.entries)/2)
	}
}

// sanitize returns the value as decoded JSON, with each text made printable and
// cut; characters counts what was cut.
func sanitize(value any, characters *int) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	var walk func(any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			text := printable(v)
			cut := cutText(text, maxTextRunes)
			if cut != text {
				*characters += utf8.RuneCountInString(text) - maxTextRunes
			}
			return cut
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
			return v
		case map[string]any:
			out := make(map[string]any, len(v))
			for key, entry := range v {
				out[printable(key)] = walk(entry)
			}
			return out
		}
		return v
	}
	return walk(decoded), nil
}

// printable drops control and invisible characters, which could hide a text
// from a person who reads along; lines and tabs stay.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, text)
}

// cutText keeps the first limit characters and marks the cut.
func cutText(text string, limit int) string {
	n := 0
	for i := range text {
		if n == limit {
			return text[:i] + "…"
		}
		n++
	}
	return text
}
