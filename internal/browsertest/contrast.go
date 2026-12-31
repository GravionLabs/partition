package browsertest

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Contrast returns the script that runs measureControlContrast of
// @gravionlabs/helix-lint/contrast in a page, from the folder of web/. It skips
// the test where npm has not installed it.
func Contrast(t *testing.T, web string) string {
	t.Helper()
	module, err := os.ReadFile(web + "/node_modules/@gravionlabs/helix-lint/contrast.mjs")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("helix-lint is not installed: npm ci in web/")
	}
	if err != nil {
		t.Fatal(err)
	}
	// The module has that one export and no import.
	source := strings.Replace(string(module), "export function", "function", 1)
	return "(() => {\n" + source + "\nreturn JSON.stringify(measureControlContrast());\n})()"
}

// ControlContrast is what measureControlContrast finds on a page: the controls
// below 3 to 1, and those it could not measure, which have not passed.
type ControlContrast struct {
	Failed []struct {
		Selector string  `json:"selector"`
		Color    string  `json:"color"`
		Surface  string  `json:"surface"`
		Ratio    float64 `json:"ratio"`
	} `json:"failed"`
	NotMeasured []struct {
		Selector string `json:"selector"`
		Reason   string `json:"reason"`
	} `json:"notMeasured"`
}

// MeasureContrast runs script, as Contrast returns it, on the page as it is now.
func (b *Browser) MeasureContrast(script string) ControlContrast {
	b.t.Helper()
	value, err := b.Evaluate(script)
	if err != nil {
		b.t.Fatalf("contrast: %v", err)
	}
	text, _ := value.(string)
	var found ControlContrast
	b.decode([]byte(text), &found)
	return found
}

// Stays is one entry of a baseline: why a finding stays, and on which screens
// it is found how often, in the light and in the dark theme.
type Stays struct {
	Reason string            `json:"reason"`
	Found  map[string][2]int `json:"found"`
}

// Contrasts counts the findings of the screens of one run.
type Contrasts struct {
	found map[string]map[string][2]int
	// shown is what one finding of a key looks like, for the message.
	shown map[string]string
}

var positions = regexp.MustCompile(`:nth-of-type\(\d+\)|-\d+$`)

// contrastKey is the last step of a selector without its position and its
// generated numbers, so that it survives a change of the page around the
// control.
func contrastKey(selector string) string {
	steps := strings.Split(selector, " > ")
	return positions.ReplaceAllString(steps[len(steps)-1], "")
}

// Add counts what was found on a screen.
func (c *Contrasts) Add(screen string, dark bool, found ControlContrast) {
	add := func(selector, shown string) {
		key, theme := contrastKey(selector), 0
		if dark {
			theme = 1
		}
		if c.found == nil {
			c.found, c.shown = map[string]map[string][2]int{}, map[string]string{}
		}
		if c.found[key] == nil {
			c.found[key] = map[string][2]int{}
		}
		counts := c.found[key][screen]
		counts[theme]++
		c.found[key][screen] = counts
		c.shown[key] = shown
	}
	for _, f := range found.Failed {
		add(f.Selector, fmt.Sprintf("%s: %s on %s has %v to 1", f.Selector, f.Color, f.Surface, f.Ratio))
	}
	for _, f := range found.NotMeasured {
		add(f.Selector, fmt.Sprintf("%s: not measured, as %s", f.Selector, f.Reason))
	}
}

// Against names every difference to the baseline: a finding it does not list or
// lists less often, an entry that is found less often than it says, and one
// without a reason. So the baseline only shrinks.
func (c *Contrasts) Against(baseline map[string]Stays) []string {
	var differences []string
	keys := slices.Sorted(maps.Keys(c.found))
	for key, entry := range baseline {
		if entry.Reason == "" {
			differences = append(differences, fmt.Sprintf("%s: the entry of the baseline has no reason", key))
		}
		if _, found := c.found[key]; !found {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		screens := map[string]bool{}
		for screen := range c.found[key] {
			screens[screen] = true
		}
		for screen := range baseline[key].Found {
			screens[screen] = true
		}
		for _, screen := range slices.Sorted(maps.Keys(screens)) {
			got, want := c.found[key][screen], baseline[key].Found[screen]
			switch {
			case got == want:
			case got[0] > want[0] || got[1] > want[1]:
				differences = append(differences, fmt.Sprintf("%s on %s: found %v times in light and dark, the baseline has %v, such as %s",
					key, screen, got, want, c.shown[key]))
			default:
				differences = append(differences, fmt.Sprintf("%s on %s: found %v times in light and dark only, the baseline has %v: take the rest out of it",
					key, screen, got, want))
			}
		}
	}
	return differences
}
