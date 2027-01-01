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
	"slices"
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

// axeOffForced is axeOff and what is a false report in forced colors. There
// Chrome paints text in the colors of the person, but its computed
// -webkit-text-fill-color stays that of the theme, and axe reads that one: in
// dark it finds near black on black where white or yellow is painted.
var axeOffForced = append(slices.Clip(axeOff), browsertest.Exception{
	Rule: "color-contrast", Selector: "app-flow-diagram .step hx-badge",
	Reason: "the passes of a step are painted white",
}, browsertest.Exception{
	Rule: "color-contrast", Selector: "app-item a.hx-button:not(.hx-button-secondary)",
	Reason: "the primary link of an item, there before the diagram, is painted in the color of a link",
})

// demoPage is one address of the app; ready says when it shows its data, and
// route is that of web/src/app/app.routes.ts it is an instance of.
type demoPage struct {
	route, path, ready string
	// wide says that the view is only there in a wide window.
	wide bool
}

const itemReady = `document.querySelectorAll('app-item [data-entry]').length > 3`

// demoWorker is the address of a worker of the demo, which its tab follows.
const demoWorker = "/settings/workers/demo/atlas/"

const repositoryReady = `document.querySelector('app-repository-settings [role="tabpanel"]') !== null`

const dashboardReady = `document.querySelector('app-dashboard-page canvas') !== null && document.querySelector('app-dashboard-page table') !== null
	&& document.querySelectorAll('app-dashboard-page app-figure-section hx-stat-card').length > 12`

// demoPrompt is a prompt newDemoBrowser stores two versions of.
const demoPrompt = flow.RoleImplement

const promptReady = `document.querySelector('app-prompt-text .cm-content .prompt-placeholder') !== null`

// promptVersionsReady opens what one version changed. It opens no second one
// while that is still drawn, as the contrast baseline counts the editors.
const promptVersionsReady = promptReady + ` && (document.querySelector('app-prompt-versions details[open] .cm-deletedChunk, app-prompt-versions details[open] .cm-mergeView') !== null ||
	(document.querySelector('app-prompts [role="tab"][aria-selected="false"]:last-of-type')?.click(),
	document.querySelector('app-prompt-versions details[open]') || document.querySelector('app-prompt-versions details summary')?.click(), false))`

const roomReady = `document.querySelectorAll('app-rows a:not(.poimen)').length > 0 && document.querySelector('app-today dl') !== null
	&& document.querySelector('app-activity-grid .frame:not(.reading)') !== null`

// demoPages are every route of the app, and the views of one that a person
// opens by its address.
var demoPages = []demoPage{
	{"", "/", roomReady, false},
	{"activity", "/activity", `document.querySelectorAll('app-activity-page [role="gridcell"]').length > 0`, false},
	{"first-steps", "/first-steps", `document.querySelectorAll('app-checklist li').length === 6 && document.querySelector('app-checklist [data-mark="reading"]') === null`, false},
	{"board", "/board", `document.querySelectorAll('app-board a').length > 0`, false},
	{"board", "/board?group=repo", `document.querySelectorAll('app-board a').length > 0`, false},
	{"workers", "/workers", `document.querySelectorAll('app-workers-page li a.settings').length > 0`, false},
	{"taskPages", "/tasks", `document.querySelectorAll('app-tasks-page li[data-task]').length >= 3`, false},
	// The tasks of a new database are numbered from 1.
	{"taskPages", "/tasks/acme/shop/1", `document.querySelector('app-tasks-page li.opened') !== null`, false},
	// With the card of the refine run that waits for two answers.
	{"intake", "/intake", `document.querySelectorAll('app-intake-page [data-repo]').length === 2 && document.querySelector('app-intake-page .command') !== null
		&& document.querySelectorAll('app-refine-questions [data-run] [data-question] textarea').length === 2`, false},
	{"intake", "/intake?repo=acme%2Fshop", `document.querySelector('app-open-issues [data-open]') !== null && document.querySelector('app-intake-page .command .hand-over') !== null`, false},
	{"items", "/items", `document.querySelectorAll('app-items-page [data-item]').length > 3`, false},
	{"items", demoPeriod(time.Now()), `document.querySelectorAll('app-period-items [data-item]').length > 3`, false},
	{"releases", "/releases", `document.querySelector('app-releases-page .command') !== null`, false},
	{"releases/all", "/releases/all", `document.querySelectorAll('app-all-releases-page [data-release]').length >= 4`, false},
	{"flows", "/flows", `document.querySelector('app-flows-page a') !== null`, false},
	{"flowPage", "/flows/default", `document.querySelector('app-flow-page hx-flow [data-node-id] .running') !== null`, false},
	{"flowPage", "/flows/default/20", `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null`, false},
	// The properties of a step, one of them with its items, and of a transition, in the panel.
	{"flowPage", "/flows/default?step=implement", `document.querySelector('app-flow-page [data-part="items"] a') !== null`, false},
	{"flowPage", "/flows/default?step=review", `document.querySelector('app-flow-page [data-part="step"] [data-part="out"] a') !== null`, false},
	{"flowPage", "/flows/default?from=*&to=handover", `document.querySelector('app-flow-page [data-part="transition"]') !== null`, false},
	{"flowPage", "/flows/default?from=new&to=implement", `document.querySelector('app-flow-page [data-part="transition"]') !== null
		&& document.querySelector('app-flow-page .hx-flow-connection[aria-current="true"]') !== null`, false},
	// With the switch Details off and on; the browser keeps the choice.
	{"dashboard", "/dashboard", dashboardReady + ` && (!document.querySelector('app-dashboard-page input[name="details"]').checked ||
		(document.querySelector('app-dashboard-page input[name="details"]').click(), false))`, false},
	{"dashboard", "/dashboard", dashboardReady + ` && (document.querySelector('app-dashboard-page input[name="details"]').checked ||
		(document.querySelector('app-dashboard-page input[name="details"]').click(), false))
		&& document.querySelector('app-dashboard-page app-figure-section .counts') !== null`, false},
	{"dashboard/setting-figures", demoSettingFigures(time.Now()), `document.querySelectorAll('app-setting-figures-page tbody tr').length > 1`, false},
	{"settingsPages", "/settings", `document.querySelector('app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/repositories", `document.querySelector('app-repository-table [data-repo]') !== null`, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/settings", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/intake", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/merge", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/disturbances", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/planning", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/release", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/review", repositoryReady, false},
	{"settingsPages", "/settings/repositories/" + demo.Shop + "/remove", repositoryReady, false},
	{"settingsPages", "/settings/labels", `document.querySelector('app-settings-page app-label-form, app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/workers", `document.querySelector('app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/all-workers", `document.querySelector('app-worker-defaults form') !== null`, false},
	{"settingsPages", demoWorker + "slots", `document.querySelector('app-worker-slots') !== null`, false},
	{"settingsPages", demoWorker + "settings", `document.querySelector('app-worker-settings form') !== null`, false},
	{"settingsPages", demoWorker + "models", `document.querySelector('app-worker-tiers') !== null`, false},
	{"settingsPages", demoWorker + "schedule", `document.querySelector('app-schedule-form') !== null`, false},
	{"settingsPages", demoWorker + "token", `document.querySelector('app-worker-page .worker-actions') !== null`, false},
	{"settingsPages", "/settings/cost-limit", `document.querySelector('app-settings-page app-cost-limit-form, app-settings-page hx-settings-view') !== null`, false},
	{"settingsPages", "/settings/prompts/" + demoPrompt, promptReady, false},
	// Its versions are behind a tab, and what one changed behind a line; both are opened as soon as they are there.
	{"settingsPages", "/settings/prompts/" + demoPrompt, promptVersionsReady, false},
	{"settingsPages", "/settings/flows", `document.querySelector('app-limits-page form hx-input-number') !== null`, false},
	{"settingsPages", "/settings/tasks", `document.querySelector('app-limits-page form hx-input-number') !== null`, false},
	{"items/:owner/:name/:number", "/items/acme/field-service-mobile-app/44", itemReady + ` && document.querySelector('app-item .needs') !== null`, false},
	// The tab Timeline, which only a wide page has.
	{"items/:owner/:name/:number", "/items/acme/shop/103", itemReady + ` && (document.querySelector('app-item [role="tab"][aria-selected="true"]')?.textContent.trim() !== 'Flow' ||
		(document.querySelector('app-item [role="tab"][aria-selected="false"]')?.click(), false))`, false},
	// The page opens with the diagram.
	{"items/:owner/:name/:number", "/items/acme/field-service-mobile-app/44", itemReady + ` && document.querySelector('app-item hx-flow [data-node-id="handover"]') !== null`, true},
}

// demoPeriod is the address of the items of a period that covers the demo: the
// 30 days up to the end of tomorrow, as a report is of 31 days at most.
func demoPeriod(now time.Time) string {
	until := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 2)
	return "/items?since=" + until.AddDate(0, 0, -30).Format(time.RFC3339) + "&until=" + until.Format(time.RFC3339)
}

// demoSettingFigures is the address of the figures by a setting over the 90
// days up to the end of tomorrow, which cover the demo.
func demoSettingFigures(now time.Time) string {
	until := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 2)
	return "/dashboard/setting-figures?setting=repeat_review&start=" + until.AddDate(0, 0, -90).Format(time.RFC3339) +
		"&end=" + until.Format(time.RFC3339)
}

// Every route of web/src/app/app.routes.ts has a page in demoPages, so that a
// new one is checked too.
func TestEveryRouteOfTheAppIsChecked(t *testing.T) {
	t.Parallel()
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

// demoBrowser is a browser signed in, as an operator, administrator and editor
// of the prompts, to a dispatcher that holds the demo.
type demoBrowser struct {
	*browsertest.Browser
	t     *testing.T
	url   string
	store *store.Store
}

func newDemoBrowser(t *testing.T, change ...func(*dispatcher.Options)) *demoBrowser {
	t.Helper()
	return newDemoBrowserOf(t, demo.Options{}, change...)
}

// newDemoBrowserOf is newDemoBrowser with the demo of variant: what it leaves
// out, such as a red base or a worker of another version.
func newDemoBrowserOf(t *testing.T, variant demo.Options, change ...func(*dispatcher.Options)) *demoBrowser {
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
	if err := os.WriteFile(path, []byte("flows:\n  standard:\n    flow: default\nroutes:\n  - {policy: standard}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := config.Load(path, flow.Builtin())
	if err != nil {
		t.Fatal(err)
	}
	const account = "account-of-demo"
	variant.Account, variant.SinceMidnight = account, time.Hour
	if err := demo.Load(ctx, pool, settings, variant); err != nil {
		t.Fatal(err)
	}
	blocked, err := demo.Blocked(ctx, s)
	if err != nil {
		t.Fatal(err)
	}

	intake, err := demo.LoadIntake(ctx, s)
	if err != nil {
		t.Fatal(err)
	}

	builtIn := flow.BuiltInPrompt(demoPrompt)
	for _, text := range []string{
		builtIn + "\nWrite the tests first.\n",
		strings.Replace(builtIn, "\n\n", "\n\nKeep the change small, and leave {this} and `{repo}` as they are.\n\n", 1),
	} {
		if err := s.SetPrompt(ctx, demoPrompt, &text, "", demo.User, nil); err != nil {
			t.Fatal(err)
		}
	}

	// The policies of the pages of the limits come from the file.
	repositories, err := dispatcher.NewStoredRepositories(ctx, s, settings, nil)
	if err != nil {
		t.Fatal(err)
	}

	signer := webauthtest.New(t)
	idp := dispatcher.NewBrowserIssuer(t, signer, account, func() string { return "boss hand pen" }, time.Now)
	verifier, err := webauth.New(webauth.Options{
		Issuer: idp.URL, Audience: webauthtest.Audience, KeysURL: signer.KeysURL, Roots: signer.Roots(),
		RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand", PromptEditorRole: "pen",
	})
	if err != nil {
		t.Fatal(err)
	}
	options := dispatcher.Options{
		Store:          s,
		Version:        demo.Version,
		Releases:       dispatcher.NewReleases(demo.FindRelease),
		Repositories:   func() dispatcher.ReadRepositories { return repositories.Current() },
		RepoUsers:      map[string]string{demo.Shop: demo.User, demo.Mobile: demo.User},
		ReleaseRepos:   []string{demo.Shop, demo.Mobile},
		OpenIssues:     intake,
		Blocked:        func() ([]store.BlockedIssue, []string) { return blocked, nil },
		Web:            &dispatcher.WebOptions{Verifier: verifier, Issuer: idp.URL, IssuerOrigin: idp.URL, ClientID: "app"},
		WorkerListener: dispatcher.WorkerListener{URL: "https://localhost:8443", Fingerprint: strings.Repeat("0", 64)},
	}
	for _, f := range change {
		f(&options)
	}
	server, err := dispatcher.New(options)
	if err != nil {
		t.Fatal(err)
	}
	go server.RunStream(ctx)
	if options.SelfUpdate != nil {
		if err := server.ReadReleases(ctx); err != nil {
			t.Fatal(err)
		}
	}
	app := httptest.NewTLSServer(server.WebHandler())
	t.Cleanup(app.Close)

	b := &demoBrowser{Browser: browsertest.Start(t, chrome), t: t, url: app.URL, store: s}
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
// It also waits for the end of the transitions: with reduced motion everything
// has one of 0.01 ms, and until its first frame a box may have another border,
// which moves all below it.
func (b *demoBrowser) open(p demoPage, theme string) string {
	b.t.Helper()
	path := p.path
	b.Eval(`window.old = true`)
	b.Call("Page.navigate", map[string]any{"url": b.url + path})
	b.Until(path, fmt.Sprintf(`window.old === undefined && location.pathname + location.search === %q
		&& document.documentElement.classList.contains('app-dark') === %t && document.fonts.status === 'loaded'
		&& !document.body.innerText.includes('Reading what happened') && !document.querySelector('.hx-skeleton, hx-skeleton')
		&& !document.getAnimations().some((a) => a instanceof CSSTransition && a.playState === 'running')
		&& (%s)`, path, theme == "dark", p.ready), 30*time.Second)
	return path
}

// demoMenus are menus of the demo, and a list of choices: the page one is on,
// what opens it and what is there once it is open.
var demoMenus = []struct {
	name, path, button, open string
}{
	{"your account", "/", `document.querySelector('hx-topbar button.person')`, `.hx-popover`},
	{"a priority", "/", `document.querySelector('app-priority button[aria-haspopup="menu"]')`, `[role="menu"]`},
	{"the repositories", "/items", `document.querySelector('app-items-page button[data-filter="repo"]')`, `:is(.ag-filter-menu, app-items-page .panel) [role="radiogroup"]`},
	{"the number filter", "/items", `document.querySelector('app-items-page button[data-filter="number"]')`, `:is(.ag-filter-menu, app-items-page .panel) input`},
}

// contrastStays reads the baseline of the contrast of the controls.
func contrastStays(t *testing.T) map[string]browsertest.Stays {
	t.Helper()
	data, err := os.ReadFile("testdata/contrast-baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	var stays map[string]browsertest.Stays
	if err := json.Unmarshal(data, &stays); err != nil {
		t.Fatal(err)
	}
	return stays
}

// No page of the demo has a finding of the levels serious or critical, light
// and dark, wide and narrow. There, and in the open dialogs and menus, every
// control is seen too: its border or background has 3 to 1 to what is around
// it, but for what testdata/contrast-baseline.json lists.
func TestEveryPagePassesTheAccessibilityCheck(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	measure := browsertest.Contrast(t, "../../web")
	b := newDemoBrowser(t)
	var contrasts browsertest.Contrasts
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
				// The period of the items and of the figures by a setting goes with the day.
				screen, _, _ := strings.Cut(path, "?since=")
				screen, _, _ = strings.Cut(screen, "&start=")
				contrasts.Add(fmt.Sprintf("%s at %d px", screen, width), theme == "dark", b.MeasureContrast(measure))
			}
			for _, d := range demoDialogs {
				b.openDemoDialog(d.name, d.path, d.button, theme)
				contrasts.Add(fmt.Sprintf("the dialog %s at %d px", d.name, width), theme == "dark", b.MeasureContrast(measure))
			}
			for _, m := range demoMenus {
				b.open(demoPage{path: m.path, ready: m.button + ` != null`}, theme)
				b.Eval(m.button + `.click()`)
				b.Until("the menu of "+m.name, fmt.Sprintf(`document.querySelector(%q) !== null`, m.open), 10*time.Second)
				b.Screenshot(fmt.Sprintf("menu-%s-%d-%s.png", m.name, width, theme))
				contrasts.Add(fmt.Sprintf("the menu of %s at %d px", m.name, width), theme == "dark", b.MeasureContrast(measure))
			}
		}
	}
	for _, difference := range contrasts.Against(contrastStays(t)) {
		t.Error(difference)
	}
}

// In a narrow window the activity by repository has one line of the last 12
// hours per repository, nothing scrolls sideways and a column is chosen with
// the keyboard.
func TestTheActivityByRepositoryInANarrowWindow(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	b.viewport(400)
	b.open(demoPage{"activity", "/activity", `document.querySelectorAll('app-activity-page [role="gridcell"]').length > 0`, false}, "light")
	b.Expect("one line of 12 hours per repository", `(() => {
		const rows = [...document.querySelectorAll('app-activity-page [role="row"]')];
		const names = new Set(rows.map((r) => r.querySelector('[role="rowheader"]').getAttribute('aria-label')));
		return names.size === rows.length
			&& rows.every((r) => r.querySelectorAll('[role="gridcell"]').length === 48);
	})()`)
	b.Expect("no sideways scrolling at 400 px", `(() => {
		const main = document.querySelector('.layout-main');
		return document.documentElement.scrollWidth <= 400 && main.scrollWidth <= main.clientWidth;
	})()`)
	b.Eval(`document.querySelector('app-activity-page [role="gridcell"][tabindex="0"]').focus()`)
	b.Press("ArrowLeft", 37)
	b.Press("Enter", 13)
	b.Until("what happened in the column", `document.querySelector('app-activity-page h3') !== null`, 5*time.Second)
}

// The control room starts with what needs a person, and under Next why an item
// waits is shown whole, on a line of its own, while the columns of Running, Next
// and Blocked stay aligned.
func TestTheControlRoomStartsWithNeedsYouAndShowsWhyAnItemWaits(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	const needsFirst = `document.querySelector('app-control-room .needs').getBoundingClientRect().bottom
		<= document.querySelector('app-activity-grid').getBoundingClientRect().top`
	for _, width := range []int{1440, 400} {
		b.viewport(width)
		b.open(demoPages[0], "light")
		b.Expect(fmt.Sprintf("Needs you above the time grid at %d px", width), needsFirst)
	}
	b.viewport(1440)
	b.open(demoPages[0], "light")
	b.Expect("every reason under Next is whole, below the title", `(() => {
		const rows = [...document.querySelectorAll('section[aria-labelledby="next"] li')];
		return rows.length > 0 && rows.every((li) => {
			const line = li.querySelector('.line');
			return line.scrollWidth <= line.clientWidth && line.scrollHeight <= line.clientHeight
				&& line.getBoundingClientRect().top >= li.querySelector('strong').getBoundingClientRect().bottom;
		});
	})()`)
	// A blocked issue has no age.
	b.Expect("number, title, tag and age are aligned in Running, Next and Blocked", `['.number', '.main', '.step', 'app-ago'].every((part) => {
		const lists = part === 'app-ago' ? ['running', 'next'] : ['running', 'next', 'blocked'];
		const lefts = lists.map((list) => {
			const found = [...document.querySelectorAll('section[aria-labelledby="' + list + '"] li:not(.nested) ' + part)];
			return new Set(found.map((e) => Math.round(part === 'app-ago' ? e.getBoundingClientRect().right : e.getBoundingClientRect().left)));
		});
		return lefts.every((l) => l.size > 0) && new Set(lefts.flatMap((l) => [...l])).size === 1;
	})`)
	b.Screenshot("room-1440.png")
}

// barInWindow holds when every shown entry of the status bar lies in the bar and
// the window, and the bar lies in the window at its bottom.
const barInWindow = `(() => {
	const bar = document.querySelector('hx-status-bar').getBoundingClientRect();
	const entries = [...document.querySelectorAll('hx-status-bar hx-status-item, hx-status-bar button')]
		.filter((e) => getComputedStyle(e).display !== 'none' && e.getBoundingClientRect().width > 0);
	return bar.bottom <= innerHeight && entries.length > 1 && entries.every((e) => {
		const r = e.getBoundingClientRect();
		return r.left >= 0 && r.right <= innerWidth && r.top >= bar.top && r.bottom <= bar.bottom;
	});
})()`

// In a narrow window the status bar has one line: the connection, the slots and
// the number of warnings. The brand is not in it. Every entry stays in the
// window, the page ends above the bar, and the number opens the list of all
// warnings, also by the keyboard, in light and dark.
func TestTheStatusBarIsOneLineInANarrowWindow(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.viewport(400)
	for _, theme := range []string{"light", "dark"} {
		b.media(theme, "reduce")
		b.open(demoPage{"control room", "/", `document.querySelector('hx-status-bar button.warnings-count') !== null`, false}, theme)
		b.Expect("every entry of the bar is in the bar and the window, on one line, "+theme, barInWindow)
		b.Expect("the brand is not in the bar, "+theme, `[...document.querySelectorAll('hx-status-bar hx-status-item')]
			.filter((e) => getComputedStyle(e).display !== 'none' && e.getBoundingClientRect().width > 0)
			.every((e) => !e.querySelector('strong'))`)
		b.Expect("the page ends above the bar, "+theme, `document.querySelector('.layout-main').getBoundingClientRect().bottom
			<= document.querySelector('hx-status-bar').getBoundingClientRect().top`)
		b.Eval(`document.querySelector('hx-status-bar button.warnings-count').focus()`)
		b.Press("Enter", 13)
		b.Until("the list of the warnings opens by the keyboard, "+theme, `document.querySelector('.warnings-list') !== null`, 5*time.Second)
		b.Press("Escape", 27)
	}
}

// The status bar warns of a red base and of a worker of another version: each
// has its item in a wide window and is counted in a narrow one. Each alone
// shows alone, and neither shows no warning.
func TestTheStatusBarWarnsOfEachCauseAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name           string
		variant        demo.Options
		red, differing int
	}{
		{"both", demo.Options{}, 1, 1},
		{"a red base alone", demo.Options{SameVersions: true}, 1, 0},
		{"a worker of another version alone", demo.Options{NoRedBase: true}, 0, 1},
		{"neither", demo.Options{NoRedBase: true, SameVersions: true}, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			b := newDemoBrowserOf(t, c.variant)
			b.media("light", "reduce")
			b.viewport(400)
			b.open(demoPage{"control room", "/", "true", false}, "light")
			b.Until("the warnings of the state", fmt.Sprintf(`document.querySelector('hx-status-bar') !== null
				&& document.querySelectorAll('hx-status-bar hx-status-item.wide[tone="error"]').length === %d
				&& document.querySelectorAll('hx-status-bar hx-status-item.wide[tone="warn"]').length === %d`, c.red, c.differing), 10*time.Second)
			b.Expect("every entry of the bar is in the bar and the window, "+c.name, barInWindow)
			b.Expect("the number counts both, "+c.name, fmt.Sprintf(`(document.querySelector('hx-status-bar button.warnings-count')?.textContent.trim() ?? '0') === '%d'`, c.red+c.differing))
		})
	}
}

// Pause stands in the top bar of every page, left of the theme button, takes no
// line above the header of a page, and at 400 px has its icon alone.
func TestPauseIsAButtonOfTheTopBar(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	const button = `document.querySelector('hx-topbar button.pause-action')`
	for _, width := range []int{1280, 400} {
		b.viewport(width)
		for _, theme := range []string{"light", "dark"} {
			b.media(theme, "reduce")
			for _, p := range demoPages {
				if p.path != "/" && p.path != "/dashboard" {
					continue
				}
				path := b.open(p, theme)
				at := fmt.Sprintf("%s at %d px, %s", path, width, theme)
				b.Until(at+": the button", button+` !== null`, 5*time.Second)
				b.Screenshot(fmt.Sprintf("pause-%s-%d-%s.png", map[string]string{"/": "room", "/dashboard": "dashboard"}[p.path], width, theme))
				b.Expect(at+": left of the theme button", button+`.getBoundingClientRect().right
					<= document.querySelector('hx-topbar hx-dark-mode-action').getBoundingClientRect().left`)
				// The demo holds a pause of one repository or none: only the
				// banners and the answer may take room.
				b.Expect(at+": no line of its own", `document.querySelector('app-pause hx-message') !== null
					|| document.querySelector('app-pause').getBoundingClientRect().height === 0`)
				b.Expect(at+": one line, nothing sideways", `(() => {
					const bar = document.querySelector('.layout-topbar');
					const box = bar.getBoundingClientRect();
					return document.documentElement.scrollWidth <= window.innerWidth && bar.scrollWidth <= bar.clientWidth
						&& [...bar.querySelectorAll('button')].every((c) => {
							const r = c.getBoundingClientRect();
							// A button that is not shown, such as that of the menu when
							// wide, has no size.
							return r.width === 0 || r.top >= box.top && r.bottom <= box.bottom && r.right <= box.right;
						});
				})()`)
				if width > 400 {
					b.Expect(at+": the word", button+`.textContent.trim() === 'Pause'`)
					continue
				}
				b.Expect(at+": the icon alone, with a name", button+`.textContent.trim() === ''
					&& `+button+`.querySelector('i.pi-pause') !== null
					&& `+button+`.getAttribute('aria-label') === 'Pause'`)
				b.Eval(button + `.focus()`)
				b.Until(at+": the tooltip", `document.querySelector('.hx-tooltip-overlay')?.textContent.trim() === 'Pause'`, 5*time.Second)
				b.Eval(button + `.blur()`)
			}
		}
	}
}

// The help button of a figure opens with Enter and with Space, as the keys of a
// browser press it, and Escape gives it the focus back.
func TestTheHelpOfAFigureOpensByKeyboard(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	for _, p := range demoPages {
		if p.path != "/" && p.path != "/dashboard" {
			continue
		}
		path := b.open(p, "light")
		for _, press := range []struct {
			key, code, text string
			virtual         int
		}{{"Enter", "Enter", "\r", 13}, {" ", "Space", " ", 32}} {
			b.Eval(`document.querySelector('button[aria-label="About lead time"]').focus()`)
			for _, kind := range []string{"keyDown", "keyUp"} {
				b.Call("Input.dispatchKeyEvent", map[string]any{
					"type": kind, "key": press.key, "code": press.code, "text": press.text, "windowsVirtualKeyCode": press.virtual,
				})
			}
			b.Until(path+": the popover opens with "+press.code, `document.querySelector('.hx-popover p') !== null`, 5*time.Second)
			b.Press("Escape", 27)
			// The panel is gone before the app has drawn that it is closed: a key in between would
			// be faster than a person.
			b.Until(path+": Escape gives the focus back", `document.querySelector('.hx-popover') === null
				&& document.activeElement.getAttribute('aria-label') === 'About lead time'
				&& document.activeElement.getAttribute('aria-expanded') === 'false'`, 5*time.Second)
		}
	}
}

// A linked figure in a table of the dashboard is told from a plain one by more
// than its color.
func TestLinksInTheTablesOfTheDashboardAreUnderlined(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	for _, p := range demoPages {
		if p.route != "dashboard" {
			continue
		}
		path := b.open(p, "light")
		for _, cells := range []string{"app-trend-chart th", "app-trend-chart td", "app-repo-table .ag-cell"} {
			got, err := b.Evaluate(fmt.Sprintf(`(() => {
				const links = [...document.querySelectorAll('%s a')];
				const plain = links.filter((a) => getComputedStyle(a).textDecorationLine !== 'underline');
				return links.length + ' links, ' + plain.length + ' not underlined';
			})()`, cells))
			if text, _ := got.(string); err != nil || strings.HasPrefix(text, "0 links") || !strings.HasSuffix(text, " 0 not underlined") {
				t.Errorf("%s, %s: %v %v", path, cells, got, err)
			}
		}
	}
}

// uncovered is true where no control of the diagram of a flow covers a step:
// neither the switches nor the buttons for zoom and fit.
const uncovered = `(() => {
	const steps = [...document.querySelectorAll('app-flow-page hx-flow [data-node-id]')];
	const controls = [...document.querySelectorAll('app-flow-controls :is(label, hx-select), app-flow-page .hx-flow-tools button')];
	return steps.length > 0 && controls.length >= 6 && controls.every((c) => {
		const a = c.getBoundingClientRect();
		return steps.every((n) => {
			const b = n.getBoundingClientRect();
			return a.right <= b.left || a.left >= b.right || a.bottom <= b.top || a.top >= b.bottom;
		});
	});
})()`

// uncoveredAlways checks uncovered as the page was opened, after Fit, and both
// again with every disturbance drawn.
func (b *demoBrowser) uncoveredAlways(at string) {
	for _, drawn := range []string{"the normal way", "all disturbances"} {
		if drawn == "all disturbances" {
			b.Eval(`window.steps = document.querySelectorAll('app-flow-page hx-flow [data-node-id]').length;
				document.querySelector('app-flow-controls input[role="switch"]').click()`)
			b.Until(at+": the disturbances drawn",
				`document.querySelectorAll('app-flow-page hx-flow [data-node-id]').length > window.steps`, 5*time.Second)
		}
		b.Until(at+": no control covers a step of "+drawn, uncovered, 5*time.Second)
		b.Eval(`document.querySelector('app-flow-page .hx-flow-tools button[aria-label="Fit"]').click()`)
		b.Until(at+": no control covers a step after Fit of "+drawn, uncovered, 5*time.Second)
	}
}

// The graph of a flow takes what the header and the controls leave of the
// window, and the panel on its right scrolls by itself. Narrower than 640 px the
// panel stands below the graph, and the page scrolls.
func TestTheGraphOfAFlowFillsThePage(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	page := demoPage{path: "/flows/default", ready: `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null
		&& document.querySelector('app-flow-panel [data-part="steps"] li') !== null`}
	b.open(page, "light")
	b.Eval(`window.box = (s) => document.querySelector(s).getBoundingClientRect();
		window.main = () => document.querySelector('.layout-main');
		window.filled = () => {
			const main = window.main();
			const left = main.getBoundingClientRect().bottom - window.box('app-flow-page .graph').bottom;
			return main.scrollHeight <= main.clientHeight && left >= 0
				&& left <= parseFloat(getComputedStyle(main).paddingBottom) + 2
				&& window.box('app-flow-page .graph').height >= 320;
		};
		// Every step is drawn within the graph, or, where the flow is too wide for
		// that at a scale it can be read at, from its first step on across the graph.
		window.fitted = () => {
			const graph = window.box('app-flow-page hx-flow');
			const steps = [...document.querySelectorAll('app-flow-page hx-flow [data-node-id]')].map((n) => n.getBoundingClientRect());
			const left = Math.min(...steps.map((s) => s.left)), right = Math.max(...steps.map((s) => s.right));
			if (left >= graph.left - 1 && right <= graph.right + 1) return true;
			const scale = new DOMMatrix(getComputedStyle(document.querySelector('app-flow-page hx-flow f-canvas')).transform).a;
			return Math.abs(scale - 0.75) < 0.01 && left >= graph.left && left <= graph.left + 48 && right >= graph.right - 48;
		}`)
	b.Until("the graph to the end of the window", `window.filled()`, 5*time.Second)
	b.Expect("the panel is on the right", `window.box('#flow-panel').left >= window.box('app-flow-page .graph').right
		&& window.box('#flow-panel').height <= window.box('app-flow-page .graph').height + 1`)
	b.Expect("the panel has the frame of the diagram", `(() => {
		const [graph, side] = ['.graph', '.side'].map((s) => document.querySelector('app-flow-page ' + s));
		const [a, c] = [graph, side].map((n) => n.getBoundingClientRect());
		const frame = (n) => ['borderTopWidth', 'borderRightWidth', 'borderBottomWidth', 'borderLeftWidth',
			'borderTopStyle', 'borderTopColor', 'borderTopLeftRadius', 'borderBottomRightRadius']
			.map((p) => getComputedStyle(n)[p]).join();
		return frame(graph) === frame(side) && parseFloat(getComputedStyle(side).borderTopWidth) >= 1
			&& Math.abs(a.top - c.top) < 1 && Math.abs(a.bottom - c.bottom) < 1;
	})()`)
	b.Expect("the controls are at the top left of the diagram, the zoom at its top right", `(() => {
		const graph = window.box('app-flow-page .graph');
		const controls = window.box('app-flow-controls');
		const tools = window.box('app-flow-page .hx-flow-tools');
		return controls.top - graph.top < 2 && controls.left - graph.left < 2
			&& graph.right - tools.right < 12 && tools.top >= controls.bottom - 1 && tools.top - controls.bottom < 12;
	})()`)
	// The button is at the top right of the panel, also when the panel is scrolled.
	b.Eval(`window.atTheTopRight = () => {
		const side = window.box('app-flow-page .side');
		const button = window.box('[aria-controls="flow-panel"]');
		return side.right - button.right < 12 && button.top - side.top < 12;
	}`)
	b.Expect("the button is at the top right of the panel", `window.atTheTopRight()`)
	b.Expect("the panel scrolls by itself", `(() => {
		const panel = document.querySelector('#flow-panel');
		panel.scrollTop = 1e6;
		return panel.scrollTop > 0 && window.main().scrollTop === 0;
	})()`)
	b.Expect("the button stays in reach", `window.atTheTopRight()`)
	b.Screenshot("flow-page.png")

	// Without the panel the graph has the width, and is fitted to it.
	b.Eval(`window.before = window.box('app-flow-page .graph').width;
		document.querySelector('[aria-controls="flow-panel"]').click()`)
	b.Until("the wider graph", `window.box('app-flow-page .graph').width > window.before + 200 && window.filled() && window.fitted()`, 5*time.Second)
	b.Expect("a narrow strip is left of the panel", `window.box('app-flow-page .side').width <= 64 && window.atTheTopRight()
		&& Math.abs(window.box('app-flow-page .side').right - window.box('app-flow-page .body').right) < 1`)
	b.Screenshot("flow-page-folded.png")
	b.Eval(`document.querySelector('[aria-controls="flow-panel"]').click()`)
	b.Until("the graph fitted beside the panel", `window.box('app-flow-page .graph').width === window.before && window.fitted()`, 5*time.Second)
	b.uncoveredAlways("wide")

	for _, width := range []int{639, 400} {
		b.viewport(width)
		b.open(page, "light")
		b.Eval(`window.box = (s) => document.querySelector(s).getBoundingClientRect()`)
		b.Until(fmt.Sprintf("the panel below the graph at %d px", width), `(() => {
			const main = document.querySelector('.layout-main');
			const panel = document.querySelector('#flow-panel');
			return window.box('app-flow-page .side').top >= window.box('app-flow-page .graph').bottom
				&& parseFloat(getComputedStyle(document.querySelector('app-flow-page .side')).borderLeftWidth) >= 1
				&& window.box('app-flow-page .graph').height >= 320
				&& panel.scrollHeight <= panel.clientHeight + 1
				&& Math.max(main.scrollHeight - main.clientHeight, document.documentElement.scrollHeight - innerHeight) > 100
				&& document.documentElement.scrollWidth <= innerWidth && main.scrollWidth <= main.clientWidth
				&& [...document.querySelectorAll('app-flow-panel *')].every((n) => n.getBoundingClientRect().right <= innerWidth + 0.5);
		})()`, 5*time.Second)
		b.Screenshot(fmt.Sprintf("flow-page-%d.png", width))
		b.Eval(`document.querySelector('[aria-controls="flow-panel"]').click()`)
		b.Until(fmt.Sprintf("the panel folded below the graph at %d px", width), `document.querySelector('#flow-panel').hidden
			&& window.box('app-flow-page .side').top >= window.box('app-flow-page .graph').bottom
			&& window.box('app-flow-page .side').height <= 64
			&& document.documentElement.scrollWidth <= innerWidth`, 5*time.Second)
		b.Screenshot(fmt.Sprintf("flow-page-%d-folded.png", width))
		b.uncoveredAlways(fmt.Sprintf("at %d px", width))
	}
}

// A line of the graph is chosen with the pointer, and a click on the background
// closes what it opened. A drag from the background moves the view and chooses
// nothing.
func TestALineOfAFlowIsChosenWithThePointer(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	b.media("light", "reduce")
	b.open(demoPage{path: "/flows/default", ready: `document.querySelector('app-flow-page hx-flow .hx-flow-connection') !== null
		&& document.querySelector('app-flow-panel [data-part="steps"] li') !== null`}, "light")
	mouse := func(kind string, x, y float64, buttons int) {
		b.Call("Input.dispatchMouseEvent", map[string]any{
			"type": kind, "x": x, "y": y, "button": "left", "buttons": buttons, "clickCount": 1,
		})
	}
	// point is where a script finds something in the window.
	point := func(script string) (float64, float64) {
		t.Helper()
		got, err := b.Evaluate(script)
		if err != nil {
			t.Fatal(err)
		}
		var x, y float64
		if text, _ := got.(string); text == "" {
			t.Fatalf("no point: %v", got)
		} else if _, err := fmt.Sscan(text, &x, &y); err != nil {
			t.Fatal(err)
		}
		return x, y
	}
	// The middle of the line, along it: its box may be empty there.
	line := `(() => {
		const path = document.querySelector('app-flow-page .hx-flow-connection[aria-label="new to implement"] .f-connection-path');
		const at = path.getPointAtLength(path.getTotalLength() / 2).matrixTransform(path.getScreenCTM());
		return at.x + ' ' + at.y;
	})()`
	// A corner of the graph that holds neither a step nor a line.
	background := `(() => {
		const box = document.querySelector('app-flow-page .hx-flow-viewport').getBoundingClientRect();
		return (box.left + 8) + ' ' + (box.bottom - 8);
	})()`
	click := func(x, y float64) {
		mouse("mousePressed", x, y, 1)
		mouse("mouseReleased", x, y, 0)
	}

	// The connection is in the page before its path is drawn, and the graph is
	// fitted after that: wait until the line has a length and keeps its place.
	b.Until("the line drawn and at rest", `(() => {
		const path = document.querySelector('app-flow-page .hx-flow-connection[aria-label="new to implement"] .f-connection-path');
		if (!path || !(path.getTotalLength() > 0)) return false;
		const at = `+line+`;
		if (window.lineAt !== at) {
			window.lineAt = at;
			window.lineSince = performance.now();
		}
		return performance.now() - window.lineSince >= 500;
	})()`, 30*time.Second)

	click(point(line))
	b.Until("the transition of the line", `location.search === '?from=new&to=implement'
		&& document.querySelector('app-flow-page [data-part="transition"]') !== null
		&& document.querySelector('app-flow-page .hx-flow-connection[aria-current="true"]') !== null`, 5*time.Second)

	x, y := point(background)
	mouse("mousePressed", x, y, 1)
	mouse("mouseMoved", x+60, y-30, 1)
	mouse("mouseReleased", x+60, y-30, 0)
	// A click that follows the drag closes: had the drag chosen, the lists
	// would be there before it.
	b.Expect("the drag chose nothing", `location.search === '?from=new&to=implement'`)

	click(point(background))
	b.Until("the lists", `location.search === ''
		&& document.querySelector('app-flow-panel [data-part="steps"]') !== null
		&& document.querySelector('app-flow-page [aria-current="true"].hx-flow-connection') === null`, 5*time.Second)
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
	// A color as the screen mixes it, painted over what is below it.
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
	const contrast = (a, b) => {
		const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
		return (light + 0.05) / (dark + 0.05);
	};
	// The backgrounds of the element and of what holds it, the outermost first.
	const behind = (n) => {
		const found = [];
		for (; n; n = n.parentElement) found.unshift(getComputedStyle(n).backgroundColor);
		return found;
	};
	const colors = (value) => value.match(/(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)/g) || [];
	// What the element and those next to it paint, by the place it is painted at.
	const look = (n) => {
		const found = new Map();
		for (const [at, node, pseudo] of [['self', n], ['before', n, '::before'], ['after', n, '::after'],
			['parent', n.parentElement],
			// A tree shows the focus of an item on what is in it.
			['child', n.firstElementChild]]) {
			if (!node) continue;
			const s = getComputedStyle(node, pseudo);
			if (pseudo && s.content === 'none') continue;
			const under = behind(node.parentElement);
			const own = [...under, s.backgroundColor];
			const put = (what, backdrop, color) => found.set(at + ' ' + what, { rgb: mix([...backdrop, color]), under: mix(backdrop) });
			if (s.outlineStyle !== 'none' && parseFloat(s.outlineWidth) >= 1) put('outline', under, s.outlineColor);
			// A shadow of no size paints nothing.
			s.boxShadow.split(/,(?![^(]*\))/).forEach((shadow, i) => {
				const color = colors(shadow)[0];
				if (color && /[1-9]/.test(shadow.replace(color, ''))) put('shadow ' + i, under, color);
			});
			for (const side of ['Top', 'Right', 'Bottom', 'Left']) {
				if (parseFloat(s['border' + side + 'Width']) >= 1) put('border ' + side, under, s['border' + side + 'Color']);
			}
			put('background', under, s.backgroundColor);
			if (s.textDecorationLine !== 'none') put('line', own, s.textDecorationColor);
		}
		// A line of a graph shows its focus in the stroke of a path; a faint one is not seen.
		n.querySelectorAll('svg path').forEach((path, i) => {
			const s = getComputedStyle(path);
			const color = colors(s.stroke)[0];
			if (color && parseFloat(s.strokeOpacity) === 1) {
				found.set('stroke ' + i, { rgb: mix([...behind(n), color]), under: mix(behind(n)) });
			}
		});
		return found;
	};
	// A focus is seen where something is painted in a color that contrasts with
	// what was there before by 3 to 1 (WCAG 2.2, 2.4.13). A fainter change, such
	// as a border that turns from one gray into another, is not seen.
	const seen = (focused, rest) => [...focused].some(([at, now]) => contrast(now.rgb, rest.get(at)?.rgb ?? now.under) >= 3);
	// Of a group that the arrows move in, such as tabs, a tree or a list of the library, Tab reaches one.
	const member = '[role=tab], [role=radio], [role=menuitem], [role=treeitem], input[type=radio], .hx-list-row';
	const group = (n) => n.closest(member) && (n.closest('[role=tablist], [role=radiogroup], [role=menu], [role=tree], hx-list, fieldset') ||
		(n.matches('input[type=radio][name]') ? n.name : null));
	let wanted = [];
	const reached = new Set();
	const looked = new Set();
	const invisible = [];
	// The filter of the navigation has a ring of its own (accessibility.css):
	// the 1px border that Helix colors around it is too little on the rail.
	const unringed = (n) => {
		const box = n.closest('.helix-nav-rail-search');
		if (!box) return false;
		const s = getComputedStyle(box);
		return s.outlineStyle === 'none' || parseFloat(s.outlineWidth) < 2;
	};
	// The focus shows if the element looks otherwise with nothing focused. It
	// gets the focus back, so that the keys go on from it.
	const check = (n) => {
		if (looked.has(n)) return;
		looked.add(n);
		const focused = look(n);
		const bare = unringed(n);
		n.blur();
		const rest = look(n);
		n.focus({ preventScroll: true });
		if (bare || !seen(focused, rest)) invisible.push(name(n));
	};
	// No change of the look is read halfway. A sheet made here, since the app
	// allows no style element of another.
	const still = new CSSStyleSheet();
	still.replaceSync('*, *::before, *::after { transition: none !important; }');
	document.adoptedStyleSheets = [...document.adoptedStyleSheets, still];
	let last;
	window.kb = {
		// Takes the element that has the focus now and says whether it is new.
		step() {
			const n = document.activeElement;
			// A field of date and time keeps the focus while Tab goes through its parts.
			const within = n === last && n.type === 'datetime-local';
			last = n;
			if (within) return true;
			if (!n || n === document.body) return reached.size === 0;
			if (reached.has(n)) return false;
			reached.add(n);
			check(n);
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
			const n = document.activeElement;
			if (!n || n === document.body) return;
			reached.add(n);
			check(n);
		},
		// Takes the controls of the page as Tab found it: an arrow may show another view.
		list() {
			const controls = [...document.querySelectorAll(selector)].filter(usable);
			const pointer = [...document.querySelectorAll('body *')].filter((n) => usable(n) &&
				getComputedStyle(n).cursor === 'pointer' && !n.closest(selector + ', label') && !n.querySelector(selector) &&
				getComputedStyle(n.parentElement).cursor !== 'pointer');
			wanted = [...controls, ...pointer];
		},
		result() {
			// What is in an item of a tree is reached with its item.
			// The time grid is reached by one column, from which the arrows move:
			// TestTheControlRoomInABrowser moves in it.
			const inGrid = (n) => n.matches('app-activity-lines [role=gridcell]') &&
				[...reached].some((r) => n.closest('[role=grid]').contains(r));
			const missed = wanted.filter((n) => !reached.has(n) && !inGrid(n) &&
				!reached.has(n.closest('[role=treeitem]')));
			return JSON.stringify({ controls: wanted.length, missed: missed.map(name), invisible });
		},
	};
})()`

// Tab alone reaches every control of every page, and the focus shows on each.
func TestEveryControlIsReachedWithTheKeyboard(t *testing.T) {
	t.Parallel()
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			t.Parallel()
			b := newDemoBrowser(t)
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
							// Two frames on, as after Tab.
							if _, err := b.Await(`new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(window.kb.arrived()))))`); err != nil {
								t.Fatal(err)
							}
						}
					}
					// The action of a row of a list, such as a link to GitHub, is reached from its row.
					if _, err := b.Evaluate(fmt.Sprintf(`window.kb.enter(%d)`, group)); err != nil {
						t.Fatal(err)
					}
					for range int(n) {
						for _, arrow := range []struct {
							key  string
							code int
						}{{"ArrowRight", 39}, {"ArrowLeft", 37}, {"ArrowDown", 40}} {
							b.Press(arrow.key, arrow.code)
							if _, err := b.Await(`new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(() => done(window.kb.arrived()))))`); err != nil {
								t.Fatal(err)
							}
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
		})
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
	t.Parallel()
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

// runningSign is the circle of the first row under Running of the control room:
// whether it turns, and what tells the state beside it.
const runningSign = `(() => {
	const tag = document.querySelector('section[aria-labelledby="running"] li hx-tag.step');
	const icon = tag.querySelector('.pi-spinner.pi-spin');
	const s = getComputedStyle(icon);
	const turns = s.animationName !== 'none' && (s.animationIterationCount === 'infinite' || parseFloat(s.animationDuration) > 0.001);
	return [turns ? 'turns' : 'still', tag.classList.contains('hx-tag-info') ? 'info' : tag.className,
		tag.closest('li').querySelector('.told')?.textContent.trim(), tag.textContent.trim() !== ''].join(' ');
})()`

// The circle of what runs turns, and stands still where the browser asks for
// reduced motion; color and text tell the state either way.
func TestTheSignOfRunningStandsStillWithReducedMotion(t *testing.T) {
	t.Parallel()
	b := newDemoBrowser(t)
	for _, theme := range []string{"light", "dark"} {
		for motion, want := range map[string]string{"no-preference": "turns", "reduce": "still"} {
			b.media(theme, motion)
			b.open(demoPages[0], theme)
			b.Expect(motion+", "+theme, runningSign+` === '`+want+` info Running. true'`)
		}
	}
}

// The graphs of a flow have no finding in forced colors either, in which the
// browser paints with the colors of the person, light or dark: the pages of a
// flow, and the tab Flow of an item.
func TestTheFlowGraphsPassTheAccessibilityCheckInForcedColors(t *testing.T) {
	t.Parallel()
	axe := browsertest.Axe(t, "../../web")
	b := newDemoBrowser(t)
	check := func(at string) {
		b.Screenshot(fmt.Sprintf("forced-%s.png", strings.NewReplacer("/", "_", "?", "_", " ", "_", ",", "").Replace(at)))
		for _, f := range b.Accessibility(axe, axeOffForced) {
			text, _ := json.MarshalIndent(f, "", "  ")
			t.Errorf("%s in forced colors: %s", at, text)
		}
	}
	const tab = `[...document.querySelectorAll('app-item [role="tab"]')].find((t) => t.textContent.trim() === 'Flow')`
	for _, theme := range []string{"light", "dark"} {
		b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []any{
			map[string]any{"name": "prefers-color-scheme", "value": theme},
			map[string]any{"name": "prefers-reduced-motion", "value": "reduce"},
			map[string]any{"name": "forced-colors", "value": "active"},
		}})
		for _, p := range demoPages {
			if p.route == "flowPage" {
				check(b.open(p, theme) + ", " + theme)
			}
		}
		b.open(demoPage{path: "/items/acme/field-service-mobile-app/44", ready: itemReady + ` && ` + tab + ` !== undefined`}, theme)
		b.Expect("forced colors", `matchMedia('(forced-colors: active)').matches`)
		b.Eval(tab + `.click()`)
		b.Until("the tab Flow", `document.querySelector('app-flow-diagram hx-badge') !== null`, 30*time.Second)
		check("the tab Flow, " + theme)
		b.Eval(`document.querySelector('app-flow-diagram input[role="switch"]').click()`)
		check("the tab Flow with all disturbances, " + theme)
	}
}
