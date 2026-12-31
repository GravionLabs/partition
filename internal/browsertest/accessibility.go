package browsertest

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// Axe returns the script of axe-core, the accessibility engine that web/ names
// as a development dependency, from the folder of web/. It skips the test
// where npm has not installed it.
func Axe(t *testing.T, web string) string {
	t.Helper()
	script, err := os.ReadFile(web + "/node_modules/axe-core/axe.min.js")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("axe-core is not installed: npm ci in web/")
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(script)
}

// Await runs the script, waits for the promise it returns and gives its value.
func (b *Browser) Await(script string) (any, error) {
	b.t.Helper()
	return b.evaluate(script, true)
}

// Finding is one rule of axe-core that a page breaks.
type Finding struct {
	Rule    string   `json:"id"`
	Impact  string   `json:"impact"`
	Help    string   `json:"help"`
	Targets []string `json:"targets"`
}

// Exception is what of one rule is not reported, with the reason.
type Exception struct {
	Rule string `json:"rule"`
	// Selector names the elements the rule is off for; empty switches the
	// whole rule off.
	Selector string `json:"selector"`
	Reason   string `json:"-"`
}

// Accessibility runs axe, the script Axe returns, on the page as it is now and
// returns what it finds with the impact serious or critical, but for the
// exceptions; each needs its reason.
func (b *Browser) Accessibility(axe string, except []Exception) []Finding {
	b.t.Helper()
	rules, partly := map[string]any{}, []Exception{}
	for _, e := range except {
		switch {
		case e.Reason == "":
			b.t.Fatalf("rule %s is off without a reason", e.Rule)
		case e.Selector == "":
			rules[e.Rule] = map[string]bool{"enabled": false}
		default:
			partly = append(partly, e)
		}
	}
	excepted, err := json.Marshal(partly)
	if err != nil {
		b.t.Fatal(err)
	}
	options, err := json.Marshal(map[string]any{"rules": rules, "resultTypes": []string{"violations"}})
	if err != nil {
		b.t.Fatal(err)
	}
	// DevTools runs the script, so the content security policy does not apply.
	if loaded, err := b.Evaluate(`typeof window.axe === 'object'`); err != nil || loaded != true {
		b.Eval(axe + "\n;true")
	}
	value, err := b.Await(`axe.run(document, ` + string(options) + `).then((r) => JSON.stringify(r.violations
		.filter((v) => v.impact === 'serious' || v.impact === 'critical')
		.map((v) => ({ ...v, nodes: v.nodes.filter((n) => !` + string(excepted) + `.some((e) =>
			e.rule === v.id && document.querySelector(n.target[0]).matches(e.selector))) }))
		.filter((v) => v.nodes.length > 0)
		.map((v) => ({ id: v.id, impact: v.impact, help: v.help,
			targets: v.nodes.slice(0, 5).map((n) => n.target.join(' ') + ' | ' + n.failureSummary) }))))`)
	if err != nil {
		b.t.Fatalf("axe: %v", err)
	}
	text, _ := value.(string)
	var findings []Finding
	b.decode([]byte(text), &findings)
	return findings
}

// Press presses and releases one key, such as Tab or ArrowDown, whose virtual
// key code is code. A key that types a character, such as Enter, which clicks
// a button, sends that character with its press: Chrome clicks no button on a
// key press without it.
func (b *Browser) Press(key string, code int) {
	b.t.Helper()
	text := map[string]string{"Enter": "\r"}[key]
	for _, kind := range []string{"keyDown", "keyUp"} {
		ev := map[string]any{"type": kind, "key": key, "code": key, "windowsVirtualKeyCode": code}
		if kind == "keyDown" && text != "" {
			ev["text"] = text
		}
		b.Call("Input.dispatchKeyEvent", ev)
	}
}
