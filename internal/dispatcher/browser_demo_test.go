// The accessibility of the web app (docs/STYLEGUIDE.md, "Accessibility"): every
// route on the data of the demo, in a headless Chrome. It is a test of its own
// package because the demo imports this one. It needs what browser_test.go
// needs, and axe-core in web/node_modules.

package dispatcher_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/demo"
	"github.com/GravionLabs/partition/internal/dispatcher"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/store/storetest"
	"github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
)

// axeOff is what of the rules of axe-core is not reported, each with its
// reason.
var axeOff = []browsertest.Exception{{
	Rule: "label-content-name-mismatch", Selector: ".hx-flow-node",
	// hx-flow of Helix 23 names a step "review, open" and shows its state
	// before its name; the node has no input for the name, and the words of
	// both are the same.
	Reason: "Helix names the steps of a flow diagram",
}}

// demoPage is one address of the app; ready says when it shows its data, and
// route is that of web/src/app/app.routes.ts it is an instance of.
type demoPage struct {
	route, path, ready string
	// wide says that the view is only there in a wide window.
	wide bool
}

const itemReady = `document.querySelectorAll('app-item [data-entry]').length > 3`

// demoPages are every route of the app, and the views of one that a person
// opens by its address.
var demoPages = []demoPage{
	{"", "/", `document.querySelectorAll('app-rows a:not(.poimen)').length > 0 && document.querySelector('app-today dl') !== null`, false},
	{"board", "/board", `document.querySelectorAll('app-board a').length > 0`, false},
	{"board", "/board?group=repo", `document.querySelectorAll('app-board a').length > 0`, false},
	{"workers", "/workers", `document.querySelectorAll('app-workers-page li a.settings').length > 0`, false},
	{"taskPages", "/tasks", `document.querySelectorAll('app-tasks-page li[data-task]').length >= 3`, false},
	// The tasks of a new database are numbered from 1.
	{"taskPages", "/tasks/acme/shop/1", `document.querySelector('app-tasks-page li.opened') !== null`, false},
	{"intake", "/intake", `document.querySelectorAll('app-intake-page [data-repo]').length === 2 && document.querySelector('app-intake-page .command') !== null`, false},
	{"items", "/items", `document.querySelectorAll('app-items-page [data-item]').length > 3`, false},
	{"releases", "/releases", `document.querySelector('app-releases-page .command') !== null`, false},
	{"flows", "/flows", `document.querySelector('app-flows-page a') !== null`, false},
	{"flowPage", "/flows/default", `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null`, false},
	{"flowPage", "/flows/default/1", `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null`, false},
	{"dashboard", "/dashboard", `document.querySelector('app-dashboard-page canvas') !== null && document.querySelector('app-dashboard-page table') !== null`, false},
	{"settingsPages", "/settings", `document.querySelector('app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/repositories", `document.querySelector('app-repository-table [data-repo]') !== null`, false},
	{"settingsPages", "/settings/labels", `document.querySelector('app-settings-page app-label-form, app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/workers", `document.querySelector('app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/cost-limit", `document.querySelector('app-settings-page app-cost-limit-form, app-settings-page hx-settings-view') !== null`, false},
	{"items/:owner/:name/:number", "/items/acme/mobile/44", itemReady + ` && document.querySelector('app-item .needs') !== null`, false},
	{"items/:owner/:name/:number", "/items/acme/shop/103", itemReady, false},
	// The diagram is behind a tab, which is opened as soon as it is there.
	{"items/:owner/:name/:number", "/items/acme/mobile/44", itemReady + ` && (document.querySelector('app-item hx-flow [data-node-id="handover"]') !== null ||
		(document.querySelector('app-item [role="tab"][aria-selected="false"]')?.click(), false))`, true},
}

// Every route of web/src/app/app.routes.ts has a page in demoPages, so that a
// new one is checked too.
func TestEveryRouteOfTheAppIsChecked(t *testing.T) {
	source, err := os.ReadFile("../../web/src/app/app.routes.ts")
	if err != nil {
		t.Fatal(err)
	}
	_, routes, found := strings.Cut(string(source), "export const routes")
	if !found {
		t.Fatal("no routes")
	}
	checked := map[string]bool{"**": true} // it only redirects
	for _, p := range demoPages {
		checked[p.route] = true
	}
	all := regexp.MustCompile(`(?:path: '([^']*)'|matcher: (\w+))`).FindAllStringSubmatch(routes, -1)
	if len(all) < 10 {
		t.Fatalf("%d routes read", len(all))
	}
	for _, m := range all {
		if route := m[1] + m[2]; !checked[route] {
			t.Errorf("the route %q has no page in demoPages", route)
		}
	}
}

// demoBrowser is a browser signed in, as an operator and administrator, to a
// dispatcher that holds the demo.
type demoBrowser struct {
	*browsertest.Browser
	t   *testing.T
	url string
}

func newDemoBrowser(t *testing.T) *demoBrowser {
	t.Helper()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	url := storetest.NewMigratedDatabase(t, store.Migrate)
	pool, err := store.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s, err := store.New(pool, store.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The flows and routes of deploy/demo/partition.yaml.
	path := filepath.Join(t.TempDir(), "partition.yaml")
	if err := os.WriteFile(path, []byte("flows:\n  standard:\n    flow: default\n    steps: { repair: off }\nroutes:\n  - {policy: standard}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	const account = "account-of-demo"
	if err := demo.Load(ctx, pool, settings, demo.Options{Account: account, SinceMidnight: time.Hour}); err != nil {
		t.Fatal(err)
	}
	blocked, err := demo.Blocked(ctx, s)
	if err != nil {
		t.Fatal(err)
	}

	signer := webauthtest.New(t)
	idp := dispatcher.NewBrowserIssuer(t, signer, account, func() string { return "boss hand" }, time.Now)
	verifier, err := webauth.New(webauth.Options{
		Issuer: idp.URL, Audience: webauthtest.Audience, KeysURL: signer.KeysURL, Roots: signer.Roots(),
		RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand",
	})
	if err != nil {
		t.Fatal(err)
	}
	server, err := dispatcher.New(dispatcher.Options{
		Store:          s,
		RepoUsers:      map[string]string{demo.Shop: demo.User, demo.Mobile: demo.User},
		ReleaseRepos:   []string{demo.Shop, demo.Mobile},
		Blocked:        func() ([]store.BlockedIssue, []string) { return blocked, nil },
		Web:            &dispatcher.WebOptions{Verifier: verifier, Issuer: idp.URL, IssuerOrigin: idp.URL, ClientID: "app"},
		WorkerListener: dispatcher.WorkerListener{URL: "https://localhost:8443", Fingerprint: strings.Repeat("0", 64)},
	})
	if err != nil {
		t.Fatal(err)
	}
	go server.RunStream(ctx)
	app := httptest.NewTLSServer(server.WebHandler())
	t.Cleanup(app.Close)

	b := &demoBrowser{Browser: browsertest.Start(t, chrome), t: t, url: app.URL}
	b.viewport(1280)
	return b
}

func (b *demoBrowser) viewport(width int) {
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
}

func (b *demoBrowser) media(theme, motion string) {
	b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []any{
		map[string]any{"name": "prefers-color-scheme", "value": theme},
		map[string]any{"name": "prefers-reduced-motion", "value": motion},
	}})
}

// open loads the page and waits for its data, in the theme that media set.
func (b *demoBrowser) open(p demoPage, theme string) string {
	b.t.Helper()
	path := p.path
	b.Eval(`window.old = true`)
	b.Call("Page.navigate", map[string]any{"url": b.url + path})
	b.Until(path, fmt.Sprintf(`window.old === undefined && location.pathname + location.search === %q
		&& document.documentElement.classList.contains('app-dark') === %t && document.fonts.status === 'loaded'
		&& !document.body.innerText.includes('Reading what happened') && !document.querySelector('.hx-skeleton, hx-skeleton')
		&& (%s)`, path, theme == "dark", p.ready), 30*time.Second)
	return path
}

// No page of the demo has a finding of the levels serious or critical, light
// and dark, wide and narrow.
func TestEveryPagePassesTheAccessibilityCheck(t *testing.T) {
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		// Without motion, so that no color is read halfway through a change.
		b.media(theme, "reduce")
		for _, width := range []int{1280, 400} {
			b.viewport(width)
			for _, p := range demoPages {
				if p.wide && width < 1280 {
					continue
				}
				path := b.open(p, theme)
				b.Screenshot(fmt.Sprintf("a11y-%s-%d-%s.png", strings.NewReplacer("/", "_", "?", "_").Replace(path), width, theme))
				for _, f := range b.Accessibility(axe, axeOff) {
					text, _ := json.MarshalIndent(f, "", "  ")
					t.Errorf("%s at %d px, %s: %s", path, width, theme, text)
				}
			}
		}
	}
}

// keyboard records, in the page, what the focus reaches and whether it shows.
// A control is what a pointer can use: links, buttons, fields, what has such a
// role, and whatever has the pointer as its cursor.
const keyboard = `(() => {
	const selector = 'a[href], button, input:not([type=hidden]), select, textarea, summary, [contenteditable=true], ' +
		'[tabindex]:not([tabindex="-1"]), [role=button], [role=link], [role=tab], [role=checkbox], [role=switch], ' +
		'[role=combobox], [role=menuitem], [role=radio], [role=slider], [role=treeitem]';
	// checkVisibility: what a closed section holds keeps its boxes.
	const shown = (n) => n.getClientRects().length > 0 && n.checkVisibility({ visibilityProperty: true }) &&
		!n.closest('[inert], [aria-hidden=true]');
	const usable = (n) => shown(n) && !n.matches(':disabled') && !n.closest('[aria-disabled=true]');
	const name = (n) => n.tagName.toLowerCase() + (n.id ? '#' + n.id : '') + '.' + [...n.classList].join('.') +
		' "' + (n.getAttribute('aria-label') || n.textContent || n.getAttribute('href') || '').trim().slice(0, 40) + '"';
	const style = (n) => {
		const parts = [];
		for (const [node, pseudo] of [[n], [n, '::before'], [n, '::after'], [n.parentElement], [n.nextElementSibling],
			// A tree shows the focus of an item on what is in it.
			[n.firstElementChild]]) {
			if (!node) continue;
			const s = getComputedStyle(node, pseudo);
			parts.push(s.outlineStyle === 'none' || s.outlineWidth === '0px' ? '' : s.outlineStyle + s.outlineWidth + s.outlineColor,
				s.boxShadow, s.borderColor + s.borderWidth, s.backgroundColor, s.textDecorationLine);
		}
		return parts.join('|');
	};
	// Of a group that the arrows move in, such as tabs or a tree, Tab reaches one.
	const member = '[role=tab], [role=radio], [role=menuitem], [role=treeitem], input[type=radio]';
	const group = (n) => n.closest(member) && (n.closest('[role=tablist], [role=radiogroup], [role=menu], [role=tree], fieldset') ||
		(n.matches('input[type=radio][name]') ? n.name : null));
	let wanted = [];
	const reached = new Set();
	let last, focused;
	const invisible = [];
	// The focus shows if the element looks otherwise once it has moved on.
	const compare = () => {
		if (last && last !== document.activeElement && style(last) === focused) invisible.push(name(last));
		last = undefined;
	};
	window.kb = {
		// Takes the element that has the focus now and says whether it is new.
		step() {
			compare();
			const n = document.activeElement;
			if (!n || n === document.body) return reached.size === 0;
			if (reached.has(n)) return false;
			reached.add(n);
			last = n;
			focused = style(n);
			return true;
		},
		// Gives the focus to what Tab reached of the group at index, and says how
		// many are in it; 0 where there is no such group.
		enter(index) {
			const groups = [...new Set([...reached].map(group).filter(Boolean))];
			const first = [...reached].find((n) => group(n) === groups[index]);
			if (!first) return 0;
			first.focus();
			return typeof groups[index] === 'string'
				? document.getElementsByName(groups[index]).length
				: groups[index].querySelectorAll(member).length;
		},
		// Takes what an arrow gave the focus to.
		arrived() {
			reached.add(document.activeElement);
		},
		// Takes the controls of the page as Tab found it: an arrow may show another view.
		list() {
			compare();
			const controls = [...document.querySelectorAll(selector)].filter(usable);
			const pointer = [...document.querySelectorAll('body *')].filter((n) => usable(n) &&
				getComputedStyle(n).cursor === 'pointer' && !n.closest(selector + ', label') && !n.querySelector(selector) &&
				getComputedStyle(n.parentElement).cursor !== 'pointer');
			wanted = [...controls, ...pointer];
		},
		result() {
			// What is in an item of a tree is reached with its item.
			const missed = wanted.filter((n) => !reached.has(n) &&
				!reached.has(n.closest('[role=treeitem]')));
			return JSON.stringify({ controls: wanted.length, missed: missed.map(name), invisible });
		},
	};
})()`

// Tab alone reaches every control of every page, and the focus shows on each.
func TestEveryControlIsReachedWithTheKeyboard(t *testing.T) {
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		for _, p := range demoPages {
			path := b.open(p, theme)
			// The focus starts at the top, also where a page moved it.
			b.Eval(`document.activeElement.blur(); window.getSelection().removeAllRanges()`)
			b.Eval(keyboard)
			b.Eval(`(() => { const start = document.body; start.tabIndex = -1; start.focus(); start.removeAttribute('tabindex'); })()`)
			cycled := false
			for range 1000 {
				b.Press("Tab", 9)
				// Two frames on, so that the look of the focus has been applied.
				fresh, err := b.Await(`new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(window.kb.step()))))`)
				if err != nil {
					t.Fatal(err)
				}
				if fresh != true {
					cycled = true
					break
				}
			}
			if !cycled {
				t.Errorf("%s: Tab does not come to an end", path)
			}
			b.Eval(`window.kb.list()`)
			// Within a group, the arrows reach the others.
			for group := 0; ; group++ {
				size, err := b.Evaluate(fmt.Sprintf(`window.kb.enter(%d)`, group))
				if err != nil {
					t.Fatal(err)
				}
				n, _ := size.(float64)
				if n == 0 {
					break
				}
				for _, arrow := range []struct {
					key  string
					code int
				}{{"ArrowUp", 38}, {"ArrowDown", 40}, {"ArrowRight", 39}, {"ArrowDown", 40}} {
					for range int(n) {
						b.Press(arrow.key, arrow.code)
						b.Eval(`window.kb.arrived()`)
					}
				}
			}
			value, err := b.Evaluate(`window.kb.result()`)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Controls          int
				Missed, Invisible []string
			}
			if err := json.Unmarshal([]byte(value.(string)), &got); err != nil {
				t.Fatal(err)
			}
			if got.Controls == 0 {
				t.Errorf("%s: no control found", path)
			}
			if len(got.Missed) > 0 {
				t.Errorf("%s, %s: not reached with Tab: %q", path, theme, got.Missed)
			}
			if len(got.Invisible) > 0 {
				t.Errorf("%s, %s: the focus does not show on %q", path, theme, got.Invisible)
			}
		}
	}
}

// moving names the elements of the page that move for longer than a moment.
const moving = `(() => {
	const seconds = (list) => Math.max(...list.split(',').map(parseFloat));
	const found = [];
	for (const n of document.querySelectorAll('*')) {
		for (const pseudo of [undefined, '::before', '::after']) {
			const s = getComputedStyle(n, pseudo);
			if (seconds(s.transitionDuration) > 0.001 || (s.animationName !== 'none' && seconds(s.animationDuration) > 0.001)) {
				found.push(n.tagName.toLowerCase() + '.' + [...n.classList].join('.') + (pseudo || ''));
			}
		}
	}
	return found.slice(0, 10).join(', ');
})()`

// A browser that asks for reduced motion gets none, on any page.
func TestMotionIsReducedWhenTheBrowserAsks(t *testing.T) {
	b := newDemoBrowser(t)
	// The check sees motion where the browser does not ask.
	b.media("light", "no-preference")
	b.open(demoPages[0], "light")
	if got, err := b.Evaluate(moving); err != nil || got == "" {
		t.Errorf("nothing moves without the preference: %v %v", got, err)
	}
	b.media("light", "reduce")
	for _, p := range demoPages {
		path := b.open(p, "light")
		if got, err := b.Evaluate(moving); err != nil || got != "" {
			t.Errorf("%s moves: %v %v", path, got, err)
		}
	}
}
