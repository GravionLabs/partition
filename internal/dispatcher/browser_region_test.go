package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// The choice of the regional format in the panel of the name works with the
// keyboard, holds over a reload, passes the accessibility check and cuts no
// figure off at 400 px.
func TestRegionalFormatIsChosenByKeyboardAndKept(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	const radios = `[...document.querySelectorAll('[role="dialog"] input[name="region"]')]`
	const chosen = `document.querySelector('[role="dialog"] input[name="region"]:checked')?.value`
	// Every example is inside the window and nothing of the panel is clipped.
	const whole = `[...document.querySelectorAll('[role="dialog"], [role="dialog"] app-account, [role="dialog"] .example')]
		.every((n) => { const r = n.getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth && n.scrollWidth <= n.clientWidth + 1; })`
	// The page of the dashboard, whose figures the choice writes.
	var page demoPage
	for _, p := range demoPages {
		if p.route == "dashboard" {
			page = p
		}
	}
	open := func() {
		b.Eval(`document.querySelector('button.person').click()`)
		b.Until("the panel", radios+`.length === 6`, 30*time.Second)
	}
	b.media("light", "reduce")
	b.viewport(400)
	b.open(page, "light")
	open()

	// Tab from the name reaches the group, the arrows choose in it.
	for range 5 {
		if on, err := b.Evaluate(`document.activeElement.name === 'region'`); err != nil {
			t.Fatal(err)
		} else if on == true {
			break
		}
		b.Press("Tab", 9)
	}
	b.Expect("the group has the focus", `document.activeElement.name === 'region' && document.activeElement.value === 'auto'`)
	b.Press("ArrowDown", 40)
	b.Until("Germany is chosen", chosen+` === 'de-DE'`, 30*time.Second)
	b.Until("the page has its figures", `/\d,\d\d\s\$/.test(document.querySelector('app-dashboard-page').innerText)`, 30*time.Second)

	// No region cuts a figure off.
	for _, region := range []string{"de-DE", "de-CH", "fr-FR", "en-GB", "en-US"} {
		b.Eval(fmt.Sprintf(`%s.find((r) => r.value === %q).click()`, radios, region))
		b.Until(region+" is chosen", fmt.Sprintf(`%s === %q`, chosen, region), 30*time.Second)
		b.Expect("the panel is whole with "+region, whole)
		b.Expect("the page does not scroll sideways with "+region, `document.documentElement.scrollWidth <= innerWidth`)
	}
	for _, f := range b.Accessibility(axe, axeOff) {
		text, _ := json.MarshalIndent(f, "", "  ")
		t.Errorf("the panel: %s", text)
	}

	b.Eval(fmt.Sprintf(`%s.find((r) => r.value === 'fr-FR').click()`, radios))
	b.open(page, "light")
	open()
	b.Expect("the choice is kept over a reload", chosen+` === 'fr-FR'`)
}
