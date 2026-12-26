package deploy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
)

// The widths of the pictures in CSS pixels, their lowest height and their pixels
// per CSS pixel.
const (
	pictureWidth  = 1280
	narrowWidth   = 400
	pictureHeight = 800
	pictureScale  = 2
)

// countRequests counts the reads of a page that are under way, up to their
// parsed body. The stream of events counts until it answers, not while it lasts.
const countRequests = `(() => {
	window.__pending = 0;
	const counted = (promise) => {
		window.__pending++;
		return promise.finally(() => setTimeout(() => window.__pending--));
	};
	const fetch = window.fetch;
	window.fetch = (...args) => counted(fetch.apply(window, args));
	const json = Response.prototype.json;
	Response.prototype.json = function () { return counted(json.call(this)); };
})()`

// pageState is "ready" when the page has its data and its fonts, "error: …" when
// it shows an error and "" while it loads. %s says when the data of the page is
// shown.
const pageState = `(() => {
	const text = document.body.innerText;
	const gate = document.querySelector('app-gate h1')?.textContent.trim();
	if (gate && gate !== 'partition') return 'error: ' + gate;
	for (const message of ['Connection lost', 'Not up to date', 'could not be read', 'cannot be read', 'No such item']) {
		if (text.includes(message)) return 'error: ' + message;
	}
	const ready = window.__pending === 0 && document.fonts.status === 'loaded'
		&& !text.includes('Reading what happened') && (%s);
	return ready ? 'ready' : '';
})()`

// waitFor waits until the page is ready, two frames after it, and says what
// error it shows instead. Its error names the requests of the browser first and
// ends with the cause, which the end of the output of a run is to show.
func waitFor(b *browsertest.Browser, data string, within time.Duration) error {
	deadline := time.Now().Add(within)
	for ready := 0; ; time.Sleep(50 * time.Millisecond) {
		state, err := b.Evaluate(fmt.Sprintf(pageState, data))
		switch text, _ := state.(string); {
		case err == nil && text == "ready":
			// Twice in a row, with the page painted in between.
			if ready++; ready == 2 {
				b.Call("Runtime.evaluate", map[string]any{"awaitPromise": true, "expression": `document.fonts.ready.then(
					() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))`})
				return nil
			}
			continue
		case err == nil && text != "":
			return fmt.Errorf("%s\nthe page shows an %s", b.Requests(), text)
		}
		ready = 0
		if time.Now().After(deadline) {
			page := b.Page()
			return fmt.Errorf("%s\n%v\nnot ready after %s (%v)", b.Requests(), page, within, err)
		}
	}
}

// fullHeight is the height of a viewport in which nothing of the page scrolls.
const fullHeight = `Math.ceil(Math.max(document.documentElement.scrollHeight,
	...[...document.querySelectorAll('body *')]
		.filter((n) => ['auto', 'scroll'].includes(getComputedStyle(n).overflowY) && n.clientHeight > 0)
		.map((n) => innerHeight + n.scrollHeight - n.clientHeight)))`

// emptyInstance makes the page of the address ?empty=1 that of an instance that
// is new: the demo is filled, so the state and the settings it reads are emptied
// in the browser.
const emptyInstance = `(() => {
	const fetch = window.fetch;
	window.fetch = async (input, init) => {
		// Asked at the read: a sign-in loads the page under another address first.
		const emptied = new URLSearchParams(location.search).has('empty');
		const response = await fetch.call(window, input, init);
		const path = new URL(input instanceof Request ? input.url : input, location.href).pathname;
		if (!emptied || !response.ok || (init?.method ?? 'GET') !== 'GET' || (path !== '/v1/state' && path !== '/v1/settings')) return response;
		const body = await response.json();
		const empty = path === '/v1/settings' ? { version: body.version, settings: [] } : {
			version: body.version, position: body.position, read_at: body.read_at,
			dispatcher_version: body.dispatcher_version,
			workers: [], items: [], waiting_jobs: [], leases: [],
		};
		return new Response(JSON.stringify(empty), { status: response.status, headers: { 'Content-Type': 'application/json' } });
	};
})()`

// What the pictures are taken with, so that the fields of the browser and the
// day are the same on every machine.
const (
	pictureLocale = "en-US"
	pictureZone   = "UTC"
)

// fixLocale gives the pages of the tab the locale and the time zone of the
// pictures in place of those of the machine.
func fixLocale(t *testing.T, b *browsertest.Browser) {
	t.Helper()
	agent, err := b.Evaluate(`navigator.userAgent`)
	if err != nil {
		t.Fatal(err)
	}
	// What the browser writes itself follows the accepted language, such as the field for a date
	// and time, and so does the regional format of the app, which is Automatic in a fresh browser.
	b.Call("Network.setUserAgentOverride", map[string]any{"userAgent": agent, "acceptLanguage": pictureLocale})
	b.Call("Emulation.setLocaleOverride", map[string]any{"locale": pictureLocale})
	b.Call("Emulation.setTimezoneOverride", map[string]any{"timezoneId": pictureZone})
}

func viewport(b *browsertest.Browser, width, height int) {
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": width, "height": height, "deviceScaleFactor": pictureScale, "mobile": false})
}

// What says that a page shows its data.
const (
	roomData = `document.querySelectorAll('app-rows li > a:not(.poimen)').length > 0 && document.querySelector('app-today dl') !== null`
	// The marks are done once the person and the settings are read.
	emptyData      = `document.querySelectorAll('app-checklist li').length === 6 && document.querySelector('app-checklist [data-mark="reading"]') === null`
	boardData      = `document.querySelectorAll('app-board a').length > 0`
	itemsData      = `document.querySelectorAll('app-items-page [data-item]').length > 3`
	itemData       = `document.querySelectorAll('app-item [data-entry]').length > 3`
	intakeData     = `document.querySelectorAll('app-intake-page [data-repo]').length === 2 && document.querySelector('app-intake-page .command') !== null`
	openIssuesData = `document.querySelector('app-open-issues [data-open]') !== null`
	// The dialog is opened as soon as its button is there, once.
	handoverData = `(document.querySelector('[role="dialog"]') ? document.querySelector('[role="dialog"] pre') !== null : (document.querySelector('app-open-issues button.hand-over')?.click(), false))`
	// The diagram is behind a tab, which is opened as soon as it is there. A
	// narrow page has neither: the app draws the diagram from 48rem on.
	flowData = `(!matchMedia('(min-width: 48rem)').matches || document.querySelector('app-item hx-flow [data-node-id="handover"]') !== null || (document.querySelector('app-item [role="tab"][aria-selected="false"]')?.click(), false))`
	// The commands come with the state, the repository without an open release with the settings.
	releasesData = `document.querySelectorAll('app-releases-page [data-repo]').length === 2 && document.querySelector('app-releases-page .command') !== null`
	// The diagram is drawn and a route is named once the flows are read.
	flowsData = `document.querySelector('app-flow-page hx-flow [data-node-id]') !== null && document.querySelector('app-flow-page .route') !== null`
	// The link to the settings comes with the answer of who is signed in.
	workersData = `document.querySelectorAll('app-workers-page li a.settings').length > 0`
	tasksData   = `document.querySelectorAll('app-tasks-page li[data-task]').length >= 3`
	// The sections of the report and the charts are read apart.
	dashboardData       = `document.querySelectorAll('app-dashboard-page hx-stat-card').length > 3 && document.querySelectorAll('app-dashboard-page app-figure-section').length === 3 && document.querySelector('app-dashboard-page app-release-section li') !== null && document.querySelector('app-dashboard-page app-trend-chart canvas') !== null`
	flowListData        = `document.querySelectorAll('app-flows-page li[data-flow]').length > 0`
	settingsWorkersData = `document.querySelector('app-settings-page app-worker-table tbody tr') !== null`
)

// picturePages are the pages scripts/screenshots.sh takes; it names them too.
// Every route of the web app has one of them.
var picturePages = []struct {
	name, path, data string
}{
	{"control-room", "/", roomData},
	{"control-room-empty", "/?empty=1", emptyData},
	{"first-steps", "/first-steps", emptyData},
	{"board", "/board", boardData},
	{"items", "/items", itemsData},
	{"releases", "/releases", releasesData},
	{"intake", "/intake", intakeData},
	{"intake-open", "/intake?repo=acme%2Fshop", openIssuesData},
	{"intake-handover", "/intake?repo=acme%2Fshop", handoverData},
	{"flow-list", "/flows", flowListData},
	{"flows", "/flows/default", flowsData},
	{"workers", "/workers", workersData},
	{"tasks", "/tasks", tasksData},
	{"dashboard", "/dashboard", dashboardData},
	{"settings", "/settings/repositories", `document.querySelector('app-settings-page app-repository-table [data-repo]') !== null`},
	{"settings-workers", "/settings/all-workers", settingsWorkersData},
	{"settings-worker", "/settings/workers/demo/atlas/schedule", `document.querySelector('app-worker-slots .heartbeat app-ago') !== null`},
	{"item-handed-over", "/items/acme/mobile/44", itemData + ` && document.querySelector('app-item .needs') !== null`},
	{"item-flow", "/items/acme/mobile/44", itemData + " && " + flowData},
	{"item-merged-by-person", "/items/acme/shop/103",
		itemData + ` && document.querySelector('app-item').textContent.includes('A person merged it after the handover.')`},
}

// picture is one file to take.
type picture struct {
	file, path, data, theme string
	width                   int
}

// picturesOf lists the pictures of the named pages, of all pages without a name:
// each theme and width, a theme after the other.
func picturesOf(names []string) ([]picture, error) {
	known := map[string]bool{}
	for _, p := range picturePages {
		known[p.name] = true
	}
	for _, name := range names {
		if !known[name] {
			return nil, fmt.Errorf("no page %q", name)
		}
	}
	var pictures []picture
	for _, theme := range []string{"light", "dark"} {
		for _, p := range picturePages {
			if len(names) > 0 && !slices.Contains(names, p.name) {
				continue
			}
			pictures = append(pictures, picture{p.name + "-" + theme + ".png", p.path, p.data, theme, pictureWidth},
				picture{p.name + "-narrow-" + theme + ".png", p.path, p.data, theme, narrowWidth})
		}
	}
	return pictures, nil
}

// TestTakeScreenshots takes the pictures for scripts/screenshots.sh, which
// starts the demo it needs; go test alone skips it.
func TestTakeScreenshots(t *testing.T) {
	address := os.Getenv("PARTITION_PICTURES_ADDRESS")
	if address == "" {
		t.Skip("run scripts/screenshots.sh to take pictures")
	}
	chrome, dir := browsertest.Find(), os.Getenv("PARTITION_PICTURES_DIR")
	if chrome == "" || dir == "" {
		t.Fatal("no Chrome or no directory for the pictures")
	}
	clock, err := time.Parse(time.RFC3339, os.Getenv("PARTITION_PICTURES_CLOCK"))
	if err != nil {
		t.Fatalf("PARTITION_PICTURES_CLOCK: %v", err)
	}
	pictures, err := picturesOf(strings.Fields(os.Getenv("PARTITION_PICTURES_PAGES")))
	if err != nil {
		t.Fatal(err)
	}
	b := browsertest.StartFor(t, chrome, 25*time.Minute)
	b.Call("Page.enable", map[string]any{})
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": countRequests})
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": emptyInstance})
	b.Call("Emulation.setScrollbarsHidden", map[string]any{"hidden": true})
	viewport(b, pictureWidth, pictureHeight)
	fixLocale(t, b)
	signInDemo(b, address, os.Getenv("PARTITION_PICTURES_USER"), os.Getenv("PARTITION_PICTURES_PASSWORD"))

	if err := waitFor(b, roomData, time.Minute); err != nil {
		t.Fatal(err)
	}
	fixClock(b, clock)
	for _, p := range pictures {
		b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []any{
			map[string]any{"name": "prefers-color-scheme", "value": p.theme}}})
		viewport(b, p.width, pictureHeight)
		b.Call("Page.navigate", map[string]any{"url": address + p.path})
		// The page before is gone once the address and a new count are there.
		b.Until(p.file, fmt.Sprintf(`location.pathname + location.search === '%s' && window.__pending !== undefined && document.readyState === 'complete'`, p.path), time.Minute)
		data := fmt.Sprintf(`document.documentElement.classList.contains('app-dark') === %t && %s`, p.theme == "dark", p.data)
		if err := waitFor(b, data, time.Minute); err != nil {
			t.Fatalf("%v\n%s: no picture", err, p.file)
		}
		height, err := b.Evaluate(fullHeight)
		if err != nil {
			t.Fatal(err)
		}
		if full, ok := height.(float64); ok && int(full) > pictureHeight {
			viewport(b, p.width, int(full))
			if err := waitFor(b, data, time.Minute); err != nil {
				t.Fatalf("%v\n%s: no picture", err, p.file)
			}
		}
		shot, err := shrink(b.Capture())
		if err != nil {
			t.Fatal(err)
		}
		if len(shot) >= maxPicture {
			t.Errorf("%s: %d bytes, not below %d", p.file, len(shot), maxPicture)
		}
		if err := os.WriteFile(filepath.Join(dir, p.file), shot, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// fixClock gives the pages loaded from now on, from their first read of the API
// on, a clock that starts at the time and goes on, so that what moves on a page
// still ends. Until then the clock is that of the machine: a page signs in anew
// when it loads, and the sign-in refuses a token of another time.
func fixClock(b *browsertest.Browser, at time.Time) {
	source := fmt.Sprintf(`(() => {
		const Real = Date, start = %d;
		const now = () => start + Math.floor(performance.now());
		class Fixed extends Real {
			constructor(...args) { if (args.length) super(...args); else super(now()); }
			static now() { return now(); }
		}
		const fetch = window.fetch;
		window.fetch = (...args) => {
			if (String(args[0]?.url ?? args[0]).includes('/v1/')) window.Date = Fixed;
			return fetch.apply(window, args);
		};
	})()`, at.UnixMilli())
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": source})
}

// The pictures do not change with the locale and time zone of the machine.
func TestPicturesHaveAFixedLocaleAndTimeZone(t *testing.T) {
	chrome := browsertest.Chrome(t)
	t.Setenv("TZ", "Asia/Tokyo")
	t.Setenv("LANGUAGE", "de_DE")
	t.Setenv("LANG", "de_DE.UTF-8")
	b := browsertest.Start(t, chrome)
	b.Call("Page.enable", map[string]any{})
	fixLocale(t, b)
	b.Call("Page.navigate", map[string]any{"url": "data:text/html,<body>fixed</body>"})
	b.Until("the page", `document.readyState === 'complete' && document.body.innerText === 'fixed'`, time.Minute)
	got, err := b.Evaluate(`[navigator.languages.join(), Intl.DateTimeFormat().resolvedOptions().timeZone,
		new Date(Date.UTC(2026, 11, 24, 21)).toLocaleString()].join(' | ')`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "en-US | UTC | 12/24/2026, 9:00:00 PM"; got != want {
		t.Errorf("the page sees %q, want %q", got, want)
	}
}

// A picture waits for the data of its page, and a page that shows an error is
// none to take.
func TestPictureWaitsForDataAndRefusesAnError(t *testing.T) {
	b := browsertest.Start(t, browsertest.Chrome(t))
	open := func(body string) {
		b.Call("Page.navigate", map[string]any{"url": "data:text/html," + url.PathEscape("<body>"+body+"</body>")})
		b.Until("the page", `document.readyState === 'complete' && document.body.innerHTML !== ''`, time.Minute)
		b.Eval(`window.__pending = 0`)
	}
	data := `document.querySelector('li') !== null`
	open(`<ul><li>one</li></ul>`)
	if err := waitFor(b, data, time.Minute); err != nil {
		t.Errorf("a page with its data: %v", err)
	}
	for what, body := range map[string]string{
		"no data yet":    `<ul></ul>`,
		"the history":    `<ul><li>one</li></ul><p>Reading what happened …</p>`,
		"the first view": `<app-gate><h1>partition</h1></app-gate>`,
	} {
		open(body)
		if err := waitFor(b, data, 200*time.Millisecond); err == nil {
			t.Errorf("%s: taken", what)
		}
	}
	for _, body := range []string{
		`<app-gate><h1>The dispatcher cannot be reached</h1></app-gate>`,
		`<ul><li>one</li></ul><p>The figures could not be read.</p>`,
		`<ul><li>one</li></ul><p>The settings cannot be read.</p>`,
		`<span>Connection lost</span><ul><li>one</li></ul>`,
		`<span>Not up to date</span><ul><li>one</li></ul>`,
		`<h1>No such item</h1>`,
	} {
		open(body)
		if err := waitFor(b, data, time.Minute); err == nil || !strings.Contains(err.Error(), "error") {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// The error of a wait holds the failed and the open requests of the browser
// with their times, and no query.
func TestAFailedWaitNamesTheRequests(t *testing.T) {
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open":
			<-released
		case "/lost":
			// The connection ends without an answer.
			panic(http.ErrAbortHandler)
		case "/bad":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<body><p>here</p></body>`)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(released) })
	b := browsertest.Start(t, browsertest.Chrome(t))
	b.Call("Page.navigate", map[string]any{"url": server.URL + "/?code=hunter2"})
	b.Until("the page", `document.readyState === 'complete' && document.querySelector('p') !== null`, time.Minute)
	b.Eval(`window.__pending = 0; fetch('/open?token=hunter3'); void 0`)
	if _, err := b.Await(`Promise.allSettled([fetch('/lost?token=hunter4'), fetch('/bad?token=hunter5')]).then(() => true)`); err != nil {
		t.Fatal(err)
	}
	check := func(cause string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: no error", cause)
		}
		got := err.Error()
		at := `\n\d\d:\d\d:\d\d\.\d{3} GET ` + regexp.QuoteMeta(server.URL)
		for _, want := range []string{at + `/open: no answer for `, at + `/lost: net::ERR_\w+`, at + `/bad: HTTP 502`, cause + `[^\n]*$`} {
			if !regexp.MustCompile(want).MatchString(got) {
				t.Errorf("no %s in %s", want, got)
			}
		}
		if strings.Contains(got, "hunter") {
			t.Errorf("a secret: %s", got)
		}
	}
	check("not ready after ", waitFor(b, `false`, 200*time.Millisecond))
	b.Eval(`document.body.innerHTML = '<app-gate><h1>The dispatcher cannot be reached</h1></app-gate>'`)
	check("the page shows an error: The dispatcher cannot be reached", waitFor(b, `false`, time.Minute))
}

// A page goes by the clock of the machine until it reads the API, and then by
// one that starts at the fixed time, goes on, and leaves a given time alone.
func TestPicturesHaveAFixedClock(t *testing.T) {
	b := browsertest.Start(t, browsertest.Chrome(t))
	b.Call("Page.enable", map[string]any{})
	at := time.Date(2026, 1, 15, 14, 0, 0, 0, time.UTC)
	fixClock(b, at)
	b.Call("Page.navigate", map[string]any{"url": "data:text/html,<body>clock</body>"})
	b.Until("the page", `document.readyState === 'complete' && document.body.innerText === 'clock'`, time.Minute)
	machine := fmt.Sprintf(`Math.abs(Date.now() - %d) < 3600000`, time.Now().UnixMilli())
	b.Expect("the clock of the machine before a read", machine)
	b.Eval(`fetch('data:text/plain,/config.json')`)
	b.Expect("the clock of the machine after another read", machine)
	b.Eval(`fetch('data:text/plain,/v1/state')`)
	b.Expect("the clock starts at the time", fmt.Sprintf(`[Date.now(), new Date().getTime()].every((t) => t >= %d && t < %d)`,
		at.UnixMilli(), at.Add(time.Minute).UnixMilli()))
	b.Until("the clock goes on", fmt.Sprintf(`Date.now() > %d`, at.UnixMilli()+100), time.Minute)
	b.Expect("a given time stays", `new Date(0).getTime() === 0 && Date.parse('1970-01-01T00:00:01Z') === 1000`)
}
