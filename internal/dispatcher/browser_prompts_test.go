package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// At 400 px a prompt of the settings is a block whose values name their column,
// and nothing scrolls sideways (docs/STYLEGUIDE.md, "A page at 400 px"). Its
// headings have the sizes of the guide, and it passes the accessibility check.
func TestThePromptsFitANarrowPage(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	page := demoPage{path: "/settings/prompts", ready: `document.querySelectorAll('app-prompt-table table').length === 2`}
	const labels = `[...document.querySelectorAll('app-prompt-table td .label')]`
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			b.open(page, theme)
			at := fmt.Sprintf(" at %d px, %s", width, theme)
			b.Eval(`document.querySelector('app-prompt-table button').click()`)
			b.Until("the chosen prompt"+at, `document.querySelector('app-prompts section h4') !== null`, 30*time.Second)
			b.Screenshot(fmt.Sprintf("settings-prompts-%d-%s.png", width, theme))

			b.Eval(`document.querySelectorAll('app-prompt-table')[1].scrollIntoView()`)
			b.Screenshot(fmt.Sprintf("settings-prompts-added-%d-%s.png", width, theme))

			narrow := width == 400
			b.Expect("the columns are named once"+at, fmt.Sprintf(`%s.length > 0
				&& %s.every((n) => (getComputedStyle(n).display !== 'none') === %t)
				&& [...document.querySelectorAll('app-prompt-table thead')].every((n) => (getComputedStyle(n).display === 'none') === %t)
				&& [...document.querySelectorAll('app-prompt-table tbody tr')].every((n) => (getComputedStyle(n).display === 'block') === %t)`,
				labels, labels, narrow, narrow, narrow))
			b.Expect("nothing scrolls sideways"+at, `document.documentElement.scrollWidth <= innerWidth
				&& [...document.querySelectorAll('app-prompt-table, app-prompt-table *')].every((n) =>
					n.getBoundingClientRect().right <= innerWidth + 0.5 && !['auto', 'scroll'].includes(getComputedStyle(n).overflowX))`)
			b.Expect("the headings go down in size"+at, `(() => {
				const size = (n) => parseFloat(getComputedStyle(n).fontSize);
				const rem = size(document.documentElement);
				const all = (s) => [...document.querySelectorAll('app-prompts ' + s)].map(size);
				return all('h3').length === 3 && all('h3').every((n) => n === rem) && all('h4').every((n) => n < rem);
			})()`)
			for _, f := range b.Accessibility(axe, axeOff) {
				text, _ := json.MarshalIndent(f, "", "  ")
				t.Errorf("%s: %s", at, text)
			}
		}
	}
}
