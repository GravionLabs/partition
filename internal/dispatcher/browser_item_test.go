package dispatcher_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// With the tab Flow open, the diagram takes what the window leaves of the
// content panel of the item page, and the flow is fitted to it anew unless the
// person moved the view. It needs what browser_demo_test.go needs.
func TestTheDiagramFillsTheItemPage(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	window := func(width, height int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	until := func(what, script string) {
		t.Helper()
		b.Until(what, script, 10*time.Second)
	}
	// One that needs a person, with a message above the diagram, and one without.
	for _, path := range []string{"/items/acme/mobile/44", "/items/acme/shop/103"} {
		for _, theme := range []string{"light", "dark"} {
			b.media(theme, "reduce")
			window(1440, 900)
			b.open(demoPage{path: path, ready: itemReady + ` && document.querySelectorAll('app-item [role="tab"]').length === 2`}, theme)
			b.Eval(diagramChecks)
			b.Expect("the timeline scrolls with the page", `scrollsPage() && !document.querySelector('app-item.fills')`)
			b.Eval(`window.tabsBefore = tabsAt()`)
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1].click()`)
			until("the tabs stay where they were", `Math.abs(tabsAt() - window.tabsBefore) <= 1`)
			for _, size := range [][2]int{{1440, 900}, {2288, 1247}} {
				window(size[0], size[1])
				until(fmt.Sprintf("%s at %v: the diagram ends where the panel does", path, size), `fillsPanel()`)
				until(fmt.Sprintf("%s at %v: the whole flow is fitted", path, size), `fitted()`)
				b.Expect(fmt.Sprintf("%s at %v: no badge or label covers a name or a state", path, size), `uncovered()`)
				b.Screenshot(fmt.Sprintf("item-flow-%s-%d-%s.png", path[strings.LastIndex(path, "/")+1:], size[0], theme))
			}

			// Opening the tab again fits to the height there is.
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[0].click()`)
			b.Expect("no diagram beside the timeline", `!document.querySelector('app-item hx-flow') && !document.querySelector('app-item.fills')`)
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1].click()`)
			until("the flow is fitted when the tab opens", `fillsPanel() && fitted()`)
		}
	}

	// The last page stays open. A change of the height or of the width, also
	// one by the navigation, fits anew.
	window(1440, 1100)
	until("fitted to a new height", `fillsPanel() && fitted()`)
	// Tall enough that the diagram is above its least height with any font, also
	// where the figures above it take two rows.
	window(1100, 1100)
	until("fitted to a new width", `fillsPanel() && fitted()`)
	b.Eval(`window.wide = frame().width; document.querySelector('.helix-nav-rail-collapse-button').click()`)
	until("fitted beside the other navigation", `frame().width !== window.wide && fillsPanel() && fitted()`)

	// A view the person zoomed is theirs.
	b.Eval(`window.before = transform(); document.querySelector('app-item hx-flow button[aria-label="Zoom in"]').click()`)
	until("zoomed", `transform() !== window.before`)
	until("the zoom came to rest", `(() => { const now = transform(); const same = now === window.last; window.last = now; return same; })()`)
	b.Eval(`window.zoomed = transform()`)
	window(1440, 1247)
	until("a new size", `fillsPanel()`)
	// Time for a fit that must not come.
	if _, err := b.Await(`new Promise((done) => setTimeout(done, 500))`); err != nil {
		t.Fatal(err)
	}
	b.Expect("zoom and position stay", `transform() === window.zoomed`)

	// A low window leaves the diagram its least height, and the page scrolls.
	window(1440, 500)
	until("the least height", `scrollsPage() && Math.abs(frame().height - least()) <= 2`)
	b.Eval(`(() => { const main = document.querySelector('.layout-main'); main.scrollTop = main.scrollHeight; })()`)
	b.Expect("the whole diagram is reached by scrolling", `frame().bottom <= document.querySelector('.layout-main').getBoundingClientRect().bottom + 1`)
	b.Screenshot("item-flow-low.png")
}

// A step the item was in opens a tooltip with its counts when the keyboard or
// the pointer reaches it, and the tooltip itself needs nothing the content
// security policy of the app refuses. It needs what browser_demo_test.go needs.
func TestAStepOfTheDiagramHasATooltip(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	b.viewport(1440)
	b.WatchPolicy()
	b.open(demoPage{path: "/items/acme/mobile/44", ready: itemReady + ` && document.querySelectorAll('app-item [role="tab"]').length === 2`}, "light")
	b.Eval(diagramChecks)
	b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1].click()`)
	b.Until("the flow is drawn", `fitted() && document.querySelector('app-item [data-node-id="review"] hx-badge') !== null`, 10*time.Second)
	const tooltip = `document.querySelector('[role="tooltip"]')`
	shows := tooltip + `?.textContent.trim() === '1 pass, 1 session' && ` + tooltip + `.getClientRects().length > 0`

	// Only what the tooltip does is asked for: the diagram library sets style
	// attributes while it draws, which the policy refuses with or without it.
	if _, err := b.Await(`new Promise((done) => setTimeout(done, 1000))`); err != nil {
		t.Fatal(err)
	}
	b.Eval(`window.refused.length = 0`)

	b.Eval(`document.querySelector('app-item [data-node-id="review"]').focus()`)
	b.Until("the tooltip on focus", shows, 10*time.Second)
	b.NoPolicyViolation()
	b.Screenshot("item-flow-tooltip.png")
	b.Press("Escape", 27)
	b.Until("closed by Escape", tooltip+` === null`, 10*time.Second)

	b.Eval(`document.activeElement.blur()`)
	at, err := b.Evaluate(`(() => { const r = document.querySelector('app-item [data-node-id="review"]').getBoundingClientRect(); return [r.left + 4, r.top + r.height / 2].join(' '); })()`)
	if err != nil {
		t.Fatal(err)
	}
	var x, y float64
	if _, err := fmt.Sscan(at.(string), &x, &y); err != nil {
		t.Fatal(err)
	}
	b.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": x, "y": y})
	b.Until("the tooltip on hover, at the edge of the step too", shows, 10*time.Second)
	b.Call("Input.dispatchMouseEvent", map[string]any{"type": "mouseMoved", "x": 1, "y": 1})
	b.Until("closed when the pointer leaves", tooltip+` === null`, 10*time.Second)
}

// diagramChecks are what the test above asks of the page, as functions in it.
const diagramChecks = `(() => {
	const main = () => document.querySelector('.layout-main');
	// From the top of the page, however far it is scrolled.
	window.tabsAt = () => document.querySelector('app-item [role="tab"]').getBoundingClientRect().top -
		document.querySelector('app-item').getBoundingClientRect().top;
	window.frame = () => document.querySelector('app-item app-flow-diagram hx-flow').getBoundingClientRect();
	window.scrollsPage = () => main().scrollHeight > main().clientHeight;
	window.least = () => 20 * parseFloat(getComputedStyle(document.documentElement).fontSize);
	window.endsAtPadding = () => Math.abs(main().getBoundingClientRect().bottom -
		parseFloat(getComputedStyle(main()).paddingBottom) - frame().bottom) <= 2;
	window.fillsPanel = () => !scrollsPage() && endsAtPadding() && frame().height >= least();
	window.transform = () => getComputedStyle(document.querySelector('app-item hx-flow f-canvas')).transform;
	// No badge covers the name or the state of its step, and no label of a way
	// covers one of any step.
	window.uncovered = () => {
		const all = (selector) => [...document.querySelectorAll('app-item hx-flow ' + selector)];
		const over = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1;
		const texts = all('[data-node-id] :is(.hx-flow-label, .hx-flow-state)').map((n) => {
			// The text itself, not the line it is on.
			const range = document.createRange();
			range.selectNodeContents(n);
			return range.getBoundingClientRect();
		});
		const marks = all('hx-badge, .hx-flow-badge, .f-connection-content').map((n) => n.getBoundingClientRect());
		return texts.length > 0 && marks.length > 0 && !marks.some((m) => texts.some((t) => over(m, t)));
	};
	// Every step is in the frame, and the flow in the middle of it.
	window.fitted = () => {
		const around = frame();
		const steps = [...document.querySelectorAll('app-item hx-flow [data-node-id]')].map((n) => n.getBoundingClientRect());
		if (!steps.length) return false;
		const left = Math.min(...steps.map((s) => s.left)), right = Math.max(...steps.map((s) => s.right));
		const top = Math.min(...steps.map((s) => s.top)), bottom = Math.max(...steps.map((s) => s.bottom));
		// The ways back run below the steps and are of the flow too.
		return left >= around.left && right <= around.right && top >= around.top && bottom <= around.bottom &&
			Math.abs((left + right) - (around.left + around.right)) / 2 <= 24 &&
			Math.abs((top + bottom) - (around.top + around.bottom)) / 2 <= around.height / 4;
	};
})()`
