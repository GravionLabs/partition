package dispatcher_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// settled says that the item 44 of the demo is at its final height: the choice
// of its priority comes with the answer of /v1/me, which may be the last, and
// moves all below it. It has both tabs, as a wide page does.
const settled = itemReady + ` && document.querySelectorAll('app-item [role="tab"]').length === 2
	&& document.querySelector('app-item app-priority hx-select-button') !== null`

// With the tab Flow, which the page opens with, the diagram takes what the window leaves of the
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
	for _, page := range []demoPage{
		{path: "/items/acme/field-service-mobile-app/44", ready: settled},
		// A merged one offers no choice of its priority, so nothing comes late.
		{path: "/items/acme/shop/103", ready: itemReady + ` && document.querySelectorAll('app-item [role="tab"]').length === 2`},
	} {
		path := page.path
		for _, theme := range []string{"light", "dark"} {
			b.media(theme, "reduce")
			window(1440, 900)
			b.open(page, theme)
			b.Eval(diagramChecks)
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1].click()`)
			b.Expect("the timeline scrolls with the page", `scrollsPage() && !document.querySelector('app-item.fills')`)
			b.Eval(`window.tabsBefore = tabsAt()`)
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[0].click()`)
			until("the tabs stay where they were", `Math.abs(tabsAt() - window.tabsBefore) <= 1`)
			for _, size := range [][2]int{{1440, 900}, {2288, 1247}} {
				window(size[0], size[1])
				until(fmt.Sprintf("%s at %v: the diagram ends where the panel does", path, size), `fillsPanel()`)
				until(fmt.Sprintf("%s at %v: the whole flow is fitted", path, size), `fitted()`)
				b.Expect(fmt.Sprintf("%s at %v: no badge or label covers a name or a state", path, size), `uncovered()`)
				b.Screenshot(fmt.Sprintf("item-flow-%s-%d-%s.png", path[strings.LastIndex(path, "/")+1:], size[0], theme))
			}

			// Opening the tab again fits to the height there is.
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1].click()`)
			b.Expect("no diagram beside the timeline", `!document.querySelector('app-item hx-flow') && !document.querySelector('app-item.fills')`)
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[0].click()`)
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
	b.open(demoPage{path: "/items/acme/field-service-mobile-app/44", ready: settled}, "light")
	b.Eval(diagramChecks)
	b.Eval(`document.querySelectorAll('app-item [role="tab"]')[0].click()`)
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

// On a wide page the timeline is a panel beside the diagram: it scrolls by
// itself, leaves the diagram its height and at least 400 px, and passes the
// accessibility check. It needs what browser_demo_test.go needs.
func TestTheTimelineStandsBesideTheDiagram(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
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
	const press = `document.querySelector('app-item button[aria-label$=" timeline"]').click()`
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		window(1440, 900)
		b.open(demoPage{path: "/items/acme/field-service-mobile-app/44", ready: settled}, theme)
		b.Eval(`localStorage.removeItem('partition.item.timeline-panel')`)
		b.open(demoPage{path: "/items/acme/field-service-mobile-app/44", ready: settled}, theme)
		b.Eval(diagramChecks)
		b.Eval(panelChecks)
		until("the diagram alone", `fillsPanel() && fitted() && !panel()`)
		b.Expect("the strip with the button is at the right of the diagram", `strip()`)
		for _, f := range b.Accessibility(axe, axeOff) {
			text, _ := json.MarshalIndent(f, "", "  ")
			t.Errorf("with the strip, %s: %s", theme, text)
		}
		b.Screenshot(fmt.Sprintf("item-strip-%s.png", theme))
		b.Eval(`window.alone = frame().height`)
		b.Eval(press)
		until("the panel", `panel() && panelWidth() === 400`)
		until("the diagram keeps its height and is fitted to its new width",
			`fillsPanel() && Math.abs(frame().height - window.alone) <= 1 && fitted()`)
		b.Expect("the panel scrolls by itself", `panel().scrollHeight > panel().clientHeight && !scrollsPage()`)
		b.Expect("the panel is right of the edge, the edge right of the diagram", `inOrder()`)
		b.Expect("the button is at the top right, in the line of the first day, and covers no text", `buttonInLine()`)
		if got, _ := b.Evaluate(`twice()`); got != "" {
			t.Errorf("twice in the page: %v", got)
		}
		b.Screenshot(fmt.Sprintf("item-panel-%s.png", theme))
		for _, f := range b.Accessibility(axe, axeOff) {
			text, _ := json.MarshalIndent(f, "", "  ")
			t.Errorf("with the panel, %s: %s", theme, text)
		}

		// What a person reads at stays where it is when an entry arrives above.
		b.Eval(`panel().scrollTop = 200`)
		if _, err := b.Await(`new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))`); err != nil {
			t.Fatal(err)
		}
		b.Eval(`window.read = [...panel().querySelectorAll('[data-entry]')].find((e) => e.getBoundingClientRect().top > panel().getBoundingClientRect().top);
			window.at = window.read.getBoundingClientRect().top;
			window.diagramAt = frame().top;
			const added = document.createElement('li'); added.style.height = '120px';
			panel().querySelector('[data-entry]').before(added)`)
		until("the place a person reads at stays", `Math.abs(window.read.getBoundingClientRect().top - window.at) <= 1 && frame().top === window.diagramAt`)

		b.Expect("the button does not scroll with the panel", `(() => {
			const before = fold().getBoundingClientRect().top;
			panel().scrollTop += 100;
			return fold().getBoundingClientRect().top === before;
		})()`)

		// Choosing a step brings its newest session into view.
		b.Eval(`panel().scrollTop = panel().scrollHeight; document.querySelector('app-item [data-node-id="implement"]').click()`)
		until("the marked session is in sight", `(() => {
			const marked = panel().querySelector('[data-entry].target');
			if (!marked) return false;
			const at = marked.getBoundingClientRect(), around = panel().getBoundingClientRect();
			return at.top < around.bottom && at.bottom > around.top;
		})()`)

		// The widest panel leaves the diagram 400 px, also in a narrower window.
		b.Eval(`document.querySelector('app-item hx-splitter').focus()`)
		b.Press("End", 35)
		until("the widest panel", `panelWidth() > 400 && Math.abs(diagramWidth() - 400) <= 1`)
		for _, width := range []int{1200, 1024} {
			window(width, 900)
			until(fmt.Sprintf("the room of %d px is shared", width),
				`panelWidth() >= 320 && diagramWidth() >= 399 && !sideways()`)
		}
		b.Screenshot(fmt.Sprintf("item-panel-1024-%s.png", theme))
		window(1023, 900)
		until("no panel and no strip in a narrower window", `!panel() && !document.querySelector('app-item hx-splitter') && !fold()`)
		window(400, 2400)
		b.open(demoPage{path: "/items/acme/field-service-mobile-app/44", ready: itemReady}, theme)
		b.Screenshot(fmt.Sprintf("item-panel-400-%s.png", theme))
	}
}

// A session of the timeline is closed at first and opens by keyboard, an event
// is one line, and closed and open the page passes the accessibility check and
// nothing scrolls sideways, at 400 px and in the narrowest panel. It needs what
// browser_demo_test.go needs.
func TestASessionOfTheTimelineOpensItsDetails(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	item := demoPage{path: "/items/acme/field-service-mobile-app/44", ready: itemReady}
	const (
		review  = `[...document.querySelectorAll('app-item details.session')].find((d) => d.closest('li').textContent.includes('Review on'))`
		openAll = `document.querySelectorAll('app-item [data-entry] details').forEach((d) => d.open = true)`
		fits    = `[document.documentElement, document.querySelector('.layout-main')].every((n) => n.scrollWidth <= n.clientWidth)`
	)
	check := func(at string) {
		t.Helper()
		b.Expect("nothing sideways, "+at, fits)
		// The review is in the picture.
		b.Eval(review + `.closest('li').scrollIntoView({ block: 'start' })`)
		b.Screenshot("item-timeline-" + strings.ReplaceAll(at, " ", "-") + ".png")
		for _, f := range b.Accessibility(axe, axeOff) {
			text, _ := json.MarshalIndent(f, "", "  ")
			t.Errorf("%s: %s", at, text)
		}
	}
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, width := range []int{1440, 400} {
			b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
				"width": width, "height": 1600, "deviceScaleFactor": 1, "mobile": false,
			})
			b.open(item, theme)
			// A wide page opens with the diagram; a narrow one has the timeline alone.
			b.Eval(`document.querySelectorAll('app-item [role="tab"]')[1]?.click()`)
			b.Expect("every session is closed", `!document.querySelector('app-item [data-entry] details[open]')`)
			if width == 1440 {
				b.Expect("an event is one line", `[...document.querySelectorAll('app-item li.event')].some((li) =>
					li.querySelector('.text').getBoundingClientRect().top < li.querySelector('.when').getBoundingClientRect().bottom)`)
			}
			check(fmt.Sprintf("closed %d %s", width, theme))
			b.Eval(review + `.querySelector('summary').focus()`)
			key(b, "Enter", "Enter", "\r", 13)
			b.Until("opened by Enter", review+`.open`, 10*time.Second)
			key(b, " ", "Space", " ", 32)
			b.Until("closed by Space", `!`+review+`.open`, 10*time.Second)
			b.Eval(openAll)
			check(fmt.Sprintf("open %d %s", width, theme))
		}
	}
	// The panel at its least width, with everything open.
	b.viewport(1440)
	b.Eval(`localStorage.setItem('partition.item.timeline-panel', JSON.stringify({open: true, width: 1}))`)
	b.open(demoPage{path: item.path, ready: itemReady + ` && document.querySelectorAll('app-item [role="tab"]').length === 2`}, "dark")
	b.Eval(`document.querySelectorAll('app-item [role="tab"]')[0].click()`)
	b.Until("the panel", `document.querySelector('app-item section.panel') !== null`, 10*time.Second)
	b.Eval(openAll)
	b.Expect("nothing sideways in the narrowest panel", `(() => {
		const panel = document.querySelector('app-item section.panel');
		return panel.getBoundingClientRect().width <= 330 && panel.scrollWidth <= panel.clientWidth;
	})()`)
	b.Screenshot("item-timeline-panel.png")
}

// key presses a key with its character, which makes a control act on it.
func key(b *demoBrowser, name, code, text string, number int) {
	for _, kind := range []string{"keyDown", "keyUp"} {
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": name, "code": code, "windowsVirtualKeyCode": number, "text": text})
	}
}

// panelChecks are what the test above asks of the panel.
const panelChecks = `(() => {
	window.panel = () => document.querySelector('app-item section.panel');
	window.fold = () => document.querySelector('app-item button[aria-label$=" timeline"]');
	// Button and panel, whose width the person chooses.
	window.panelWidth = () => Math.round(document.querySelector('app-item .side').getBoundingClientRect().width);
	window.strip = () => {
		const button = fold().getBoundingClientRect(), side = document.querySelector('app-item .side').getBoundingClientRect();
		return frame().right <= side.left && side.width <= button.width + 1;
	};
	window.buttonInLine = () => {
		const button = fold().getBoundingClientRect(), day = panel().querySelector('h3').getBoundingClientRect();
		const around = document.querySelector('app-item .side').getBoundingClientRect();
		return Math.abs(button.right - around.right) <= 1 && Math.abs(button.top - around.top) <= 1 &&
			Math.abs((button.top + button.bottom) - (day.top + day.bottom)) / 2 <= 2 &&
			panel().getBoundingClientRect().right <= button.left + 1;
	};
	window.diagramWidth = () => document.querySelector('app-item app-flow-diagram').getBoundingClientRect().width;
	window.sideways = () => {
		const main = document.querySelector('.layout-main');
		return main.scrollWidth > main.clientWidth;
	};
	window.inOrder = () => {
		const edge = document.querySelector('app-item hx-splitter').getBoundingClientRect();
		return frame().right <= edge.left + 1 && edge.right <= panel().getBoundingClientRect().left + 1;
	};
	// The first event of a transition shares the address of its entry, so ids,
	// entries and folded events are counted apart.
	window.twice = () => ['id', 'data-entry', 'data-detail'].flatMap((name) => {
		const all = [...document.querySelectorAll('[' + name + ']')].map((n) => n.getAttribute(name));
		return all.filter((v, i) => all.indexOf(v) !== i);
	}).join(', ');
})()`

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
	// Every step is in the frame, and the flow in the middle of it. A flow too wide
	// for that at a scale it can be read at fills the frame and shows the step the
	// item is in.
	window.fitted = () => {
		const around = frame();
		const steps = [...document.querySelectorAll('app-item hx-flow [data-node-id]')].map((n) => n.getBoundingClientRect());
		if (!steps.length) return false;
		const left = Math.min(...steps.map((s) => s.left)), right = Math.max(...steps.map((s) => s.right));
		const top = Math.min(...steps.map((s) => s.top)), bottom = Math.max(...steps.map((s) => s.bottom));
		if (left < around.left || right > around.right) {
			const current = document.querySelector('app-item hx-flow [data-node-id][data-state="current"]')?.getBoundingClientRect();
			return Math.abs(new DOMMatrix(transform()).a - 0.75) < 0.01 &&
				left <= around.left + 48 && right >= around.right - 48 &&
				(!current || (current.left >= around.left - 1 && current.right <= around.right + 1));
		}
		// The ways back run below the steps and are of the flow too.
		return left >= around.left && right <= around.right && top >= around.top && bottom <= around.bottom &&
			Math.abs((left + right) - (around.left + around.right)) / 2 <= 24 &&
			Math.abs((top + bottom) - (around.top + around.bottom)) / 2 <= around.height / 4;
	};
})()`
