package browsertest

import (
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"
)

type measured struct {
	Dialog  string `json:"dialog"`
	LowText map[string]struct {
		Text string `json:"text"`
	} `json:"lowText"`
	Borders      map[string]struct{ Ratio float64 } `json:"borders"`
	SmallText    []struct{ Text string }            `json:"smallText"`
	SmallTargets []struct{ Name string }            `json:"smallTargets"`
	CutOff       []struct{ Text string }            `json:"cutOff"`
	Outside      []struct{ Name, Of string }        `json:"outside"`
}

// measure.js of scripts/ui-review.mjs finds each kind of fault on a page that
// has it, and nothing on one without.
func TestUIReviewMeasures(t *testing.T) {
	script, err := os.ReadFile("../../scripts/ui-review/measure.js")
	if err != nil {
		t.Fatal(err)
	}
	b := Start(t, Chrome(t))
	measure := func(body string) measured {
		t.Helper()
		b.Call("Page.navigate", map[string]any{"url": "data:text/html," + url.PathEscape(
			`<!doctype html><meta charset="utf-8"><body style="margin:0;font-size:16px"><h1>Page</h1>`+body)})
		b.Until("the page", `document.readyState === 'complete' && document.querySelector('h1') !== null`, time.Minute)
		value, err := b.Evaluate(`JSON.stringify(` + string(script) + `)`)
		if err != nil {
			t.Fatal(err)
		}
		var m measured
		text, _ := value.(string)
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := measure(`<p style="color:#ccc">faint</p>
		<input style="border:1px solid #eee">
		<div style="transform:scale(0.5);transform-origin:0 0">zoomed</div>
		<button style="width:10px;height:10px;padding:0;border:0;display:block">x</button>
		<div style="width:40px;overflow:hidden;white-space:nowrap">a long line that is cut</div>
		<nav style="width:100px;display:flex"><a href="#" style="margin-left:80px;width:60px">beyond</a></nav>
		<p style="position:absolute;left:100vw;width:50px">off</p>`)
	if len(m.LowText) != 1 {
		t.Errorf("low text: %v", m.LowText)
	}
	if len(m.Borders) != 1 {
		t.Errorf("borders: %v", m.Borders)
	}
	for _, border := range m.Borders {
		if border.Ratio > 1.5 {
			t.Errorf("the contrast of a faint border: %v", border.Ratio)
		}
	}
	if len(m.SmallText) != 1 || m.SmallText[0].Text != "zoomed" {
		t.Errorf("small text: %v", m.SmallText)
	}
	if !slices.ContainsFunc(m.SmallTargets, func(s struct{ Name string }) bool { return s.Name == "x" }) {
		t.Errorf("click targets: %v", m.SmallTargets)
	}
	if len(m.CutOff) != 1 || m.CutOff[0].Text != "a long line that is cut" {
		t.Errorf("cut off: %v", m.CutOff)
	}
	of := map[string]string{}
	for _, o := range m.Outside {
		of[o.Name] = o.Of
	}
	if of["beyond"] == "" || of["off"] != "window" {
		t.Errorf("outside: %v", m.Outside)
	}

	m = measure(`<p>plain</p><button style="min-width:40px;min-height:30px;border:0">fine</button>`)
	if len(m.LowText)+len(m.SmallText)+len(m.SmallTargets)+len(m.CutOff)+len(m.Outside) > 0 || m.Dialog != "" {
		t.Errorf("a page without a fault: %+v", m)
	}
	// With a dialog open only the dialog is measured.
	m = measure(`<p style="color:#ccc">behind</p><div role="dialog"><h2>Ask</h2><p style="color:#ddd">in it</p></div>`)
	if m.Dialog != "Ask" || len(m.LowText) != 1 {
		t.Errorf("a dialog: %+v", m)
	}
}
