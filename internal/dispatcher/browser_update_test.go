package dispatcher_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
	"github.com/GravionLabs/partition/internal/store"
)

// The update of the workers of the demo stops while the page is open: the page
// follows, and the update is started again with the keyboard alone. The page and
// its dialog pass the accessibility check, wide and at 400 px.
func TestTheUpdateOfTheWorkersIsStartedAgainByKeyboard(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	const tag = `document.querySelector('app-update-panel .update hx-tag').textContent.trim()`
	page := demoPage{path: "/workers", ready: `document.querySelector('app-update-panel .line') !== null`}
	b.open(page, "light")
	b.Expect("it goes on, after one that stopped", tag+` === 'Running' && document.querySelector('app-update-panel .before') !== null
		&& document.querySelector('app-update-panel button.start') === null`)

	if _, changed, err := b.store.AdvanceUpdate(context.Background(), func(u store.InstanceUpdate) store.UpdateStep {
		return store.UpdateStep{Turn: u.Turn, Stopped: "partition did not come up"}
	}); err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	const button = `document.querySelector('app-update-panel button.start')`
	b.Until("the page follows the stop", tag+` === 'Stopped' && `+button+` !== null
		&& document.querySelector('app-update-panel .line').textContent.includes('partition did not come up')`, 10*time.Second)

	const dialog = `document.querySelector('[role="dialog"]')`
	enter := func() {
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.Call("Input.dispatchKeyEvent", map[string]any{
				"type": kind, "key": "Enter", "code": "Enter", "text": "\r", "windowsVirtualKeyCode": 13,
			})
		}
	}
	check := func(what string) {
		t.Helper()
		b.Expect(what+": nothing sideways", `document.documentElement.scrollWidth <= innerWidth
			&& [...document.querySelectorAll('app-update-panel *, [role="dialog"] *')].every((n) => n.getBoundingClientRect().right <= innerWidth + 0.5)`)
		for _, f := range b.Accessibility(axe, axeOff) {
			text, _ := json.MarshalIndent(f, "", "  ")
			t.Errorf("%s: %s", what, text)
		}
	}
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			b.open(page, theme)
			b.Until("the button", button+` !== null`, 10*time.Second)
			at := fmt.Sprintf("%d px, %s", width, theme)
			check("stopped, " + at)
			b.Screenshot(fmt.Sprintf("update-stopped-%d-%s.png", width, theme))
			b.Eval(button + `.focus()`)
			enter()
			b.Until("the dialog", dialog+`?.textContent.includes('demo/comet') === true`, 5*time.Second)
			check("the dialog, " + at)
			b.Screenshot(fmt.Sprintf("update-dialog-%d-%s.png", width, theme))
			b.Press("Escape", 27)
			b.Until("Escape closes it", dialog+` === null`, 5*time.Second)
		}
	}

	b.Eval(button + `.focus()`)
	enter()
	b.Until("the dialog", dialog+` !== null && `+dialog+`.contains(document.activeElement)`, 5*time.Second)
	for range 5 {
		if on, _ := b.Evaluate(`document.activeElement.textContent.trim() === 'Start the update'`); on == true {
			break
		}
		b.Press("Tab", 9)
	}
	b.Expect("Tab reaches the start", `document.activeElement.textContent.trim() === 'Start the update'`)
	enter()
	b.Until("it goes on again", tag+` === 'Running' && `+button+` === null
		&& document.querySelector('app-update-panel .answer').textContent.includes('is started')
		&& document.querySelector('app-update-panel .before').textContent.includes('partition did not come up')`, 10*time.Second)
	if u, err := b.store.InstanceUpdate(context.Background()); err != nil || u.Stopped != "" || u.By != "demo" {
		t.Errorf("stored %+v, %v", u, err)
	}
}
