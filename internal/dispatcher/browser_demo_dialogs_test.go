// The open dialogs of the web app and the borders of its buttons
// (docs/STYLEGUIDE.md, "Accessibility"), which the check of the pages does not
// see with their dialogs closed. It needs what browser_demo_test.go needs.

package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// demoDialogs are dialogs of the demo: the page one is on, and the button that
// opens it.
var demoDialogs = []struct {
	name, path, button string
}{
	{"Pause", "/", `document.querySelector('hx-topbar button.pause-action')`},
	{"Give back", "/items/acme/field-service-mobile-app/44",
		`[...document.querySelectorAll('app-give-back button')].find((b) => b.textContent.trim() === 'Give back to partition')`},
	{"Hand over to poimen", "/items/acme/shop/111", `document.querySelector('app-hand-over button')`},
	{"Hand over to partition", "/intake?repo=acme%2Fshop",
		`document.querySelector('app-open-issues [aria-label^="Hand over to partition: #"]')`},
}

const openDialog = `document.querySelector('.hx-dialog')`

// openDemoDialog loads the page of a dialog and opens it.
func (b *demoBrowser) openDemoDialog(name, path, button, theme string) {
	b.t.Helper()
	b.open(demoPage{path: path, ready: button + ` != null`}, theme)
	b.Eval(button + `.click()`)
	b.Until("the dialog "+name, openDialog+` !== null && `+openDialog+`.querySelector('button') !== null`, 10*time.Second)
}

// No open dialog has a finding of the levels serious or critical, light and
// dark, wide and narrow.
func TestTheOpenDialogsPassTheAccessibilityCheck(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			for _, d := range demoDialogs {
				b.openDemoDialog(d.name, d.path, d.button, theme)
				b.Screenshot(fmt.Sprintf("dialog-%s-%d-%s.png", d.name, width, theme))
				for _, f := range b.Accessibility(axe, axeOff) {
					text, _ := json.MarshalIndent(f, "", "  ")
					t.Errorf("the dialog %s at %d px, %s: %s", d.name, width, theme, text)
				}
			}
		}
	}
}

// secondaryButton is the filled secondary button of the top bar.
const secondaryButton = `document.querySelector('hx-topbar button.pause-action.hx-button-secondary')`

// borderContrast puts a copy of the filled secondary button of the top bar into
// the element of a selector and gives the contrast of its border to what it
// stands on there; 0 where it has no border.
const borderContrast = `((selector) => {
	const canvas = document.createElement('canvas');
	canvas.width = canvas.height = 1;
	const paint = canvas.getContext('2d', { willReadFrequently: true });
	const mix = (colors) => {
		for (const color of ['white', ...colors]) {
			paint.fillStyle = color;
			paint.fillRect(0, 0, 1, 1);
		}
		return [...paint.getImageData(0, 0, 1, 1).data].slice(0, 3);
	};
	const luminance = (rgb) => rgb.map((c) => c / 255)
		.map((c) => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
		.reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
	const button = ` + secondaryButton + `.cloneNode(true);
	const surface = document.querySelector(selector);
	surface.append(button);
	const under = [];
	for (let n = surface; n; n = n.parentElement) under.unshift(getComputedStyle(n).backgroundColor);
	const style = getComputedStyle(button);
	let ratio = 0;
	if (style.borderTopStyle !== 'none' && parseFloat(style.borderTopWidth) >= 1) {
		const [light, dark] = [mix([...under, style.borderTopColor]), mix(under)].map(luminance).sort((x, y) => y - x);
		ratio = (light + 0.05) / (dark + 0.05);
	}
	button.remove();
	return ratio;
})`

// The border of a filled secondary button has at least 3 to 1 on a card, in a
// dialog and in a popover, light and dark: there it is what shows the button.
func TestASecondaryButtonIsSeenInADialogACardAndAPopover(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		check := func(surface, selector string) {
			t.Helper()
			// It comes with the answer of /v1/me, which may be after the surface.
			b.Until("the secondary button of the top bar", secondaryButton+` !== null`, 10*time.Second)
			got, err := b.Evaluate(fmt.Sprintf(`%s(%q)`, borderContrast, selector))
			if ratio, _ := got.(float64); err != nil || ratio < 3 {
				t.Errorf("%s, %s: the border has %v to 1: %v", surface, theme, got, err)
			}
		}
		b.openDemoDialog(demoDialogs[0].name, demoDialogs[0].path, demoDialogs[0].button, theme)
		check("a dialog", ".hx-dialog form")

		b.open(demoPage{path: "/intake", ready: `document.querySelector('app-intake-page hx-card .command') !== null`}, theme)
		check("a card", "app-intake-page hx-card .command")

		b.open(demoPages[0], theme)
		b.Eval(`document.querySelector('button[aria-label="About lead time"]').click()`)
		b.Until("the popover", `document.querySelector('.hx-popover p') !== null`, 5*time.Second)
		check("a popover", ".hx-popover p")
	}
}
