package browsertest

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestContrastsAgainstTheBaseline(t *testing.T) {
	t.Parallel()
	var found ControlContrast
	if err := json.Unmarshal([]byte(`{
		"failed": [{"selector": "#list-12 > button.plain:nth-of-type(3)", "color": "rgb(1, 1, 1)", "surface": "rgb(0, 0, 0)", "ratio": 1.2}],
		"notMeasured": [{"selector": "main > input.range", "reason": "a range is drawn in pseudo-elements"}]}`), &found); err != nil {
		t.Fatal(err)
	}
	entries := func(plain [2]int) map[string]Stays {
		return map[string]Stays{
			"button.plain": {Reason: "why", Found: map[string][2]int{"/a": plain}},
			"input.range":  {Reason: "why", Found: map[string][2]int{"/a": {1, 0}}},
		}
	}
	for _, c := range []struct {
		name     string
		baseline map[string]Stays
		want     []string
	}{
		{"all listed", entries([2]int{1, 0}), nil},
		{"none listed", nil, []string{"button.plain on /a: found [1 0]", "input.range on /a: found [1 0]"}},
		{"listed less often", entries([2]int{0, 1}), []string{"button.plain on /a: found [1 0] times in light and dark, the baseline has [0 1]"}},
		{"listed more often", entries([2]int{2, 0}), []string{"take the rest out"}},
		{"a stale entry", map[string]Stays{
			"button.plain": entries([2]int{1, 0})["button.plain"],
			"input.range":  entries([2]int{1, 0})["input.range"],
			"a.gone":       {Reason: "why", Found: map[string][2]int{"/b": {1, 1}}},
		}, []string{"a.gone on /b: found [0 0]"}},
		{"no reason", map[string]Stays{
			"button.plain": {Found: map[string][2]int{"/a": {1, 0}}},
			"input.range":  entries([2]int{1, 0})["input.range"],
		}, []string{"button.plain: the entry of the baseline has no reason"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var contrasts Contrasts
			contrasts.Add("/a", false, found)
			got := contrasts.Against(c.baseline)
			if len(got) != len(c.want) {
				t.Fatalf("got %q, want %q", got, c.want)
			}
			for i, want := range c.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("got %q, want %q", got[i], want)
				}
			}
		})
	}
}

// The function of Helix, sent as a script, finds a control with a faint border
// and passes one with a strong one.
func TestContrastInABrowser(t *testing.T) {
	t.Parallel()
	script := Contrast(t, "../../web")
	b := Start(t, Chrome(t))
	b.Eval(`document.body.innerHTML = '<button style="border: 1px solid #eee; background: #fff">faint</button>' +
		'<button style="border: 1px solid #000; background: #fff">strong</button>'`)
	found := b.MeasureContrast(script)
	if len(found.Failed) != 1 || !strings.HasSuffix(found.Failed[0].Selector, "button:nth-of-type(1)") || len(found.NotMeasured) != 0 {
		t.Errorf("found %+v", found)
	}
}
