// The end-to-end runs of the web app: a headless Chrome signs in at an issuer of
// the test and reads the pages of a dispatcher with a store. They need
// Postgres, a binary with the app (npm run build in web/) and Chrome, and are
// skipped without one of them. PARTITION_CHROME names another Chrome;
// PARTITION_SCREENSHOTS a directory for pictures of the page.

package dispatcher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/browsertest"
	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
	"github.com/go-jose/go-jose/v4"
)

func TestTheControlRoomInABrowser(t *testing.T) {
	t.Parallel()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)

	// An issue that waits for a blocker, from the moment the test asks for it.
	var blocked atomic.Bool
	e, app, role := newBrowserApp(t, func() ([]store.BlockedIssue, []string) {
		if !blocked.Load() {
			return nil, nil
		}
		return []store.BlockedIssue{{Ref: store.ItemRef{Repo: repo, Number: 300}, Title: "Held back",
			Blockers: []string{repo + "#1", otherRepo + "#2", otherRepo + "#3", otherRepo + "#4"}, ReadAt: time.Unix(0, 0)}}, nil
	})

	worker := e.worker("owner", "mac", 2, repo, otherRepo)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}
	// 199 items wait, the last one in another repository; one needs a person,
	// with markup in its title and in its reason.
	put := func(ref store.ItemRef, step, title, reason string) {
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			if err := e.store.PutItem(ctx, tx, store.Item{
				Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: step,
			}); err != nil {
				return err
			}
			accepted, _ := json.Marshal(map[string]string{"title": title})
			if _, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceGitHub, Key: "accepted:" + ref.String(), Type: store.EventItemAccepted,
				Item: &ref, Payload: accepted,
			}); err != nil {
				return err
			}
			if reason == "" {
				return nil
			}
			write, _ := json.Marshal(map[string]any{"action": map[string]string{"kind": "handover", "reason": reason}})
			_, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceDispatcher, Key: "handover:" + ref.String(), Type: "tracker.write",
				Item: &ref, Payload: write,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	put(store.ItemRef{Repo: repo, Number: 1}, "handover", "Title <img src=x>", "Checks are <b>red</b>.")
	for n := 2; n <= 199; n++ {
		put(store.ItemRef{Repo: repo, Number: n}, "implement", fmt.Sprintf("Item %d", n), "")
		e.enqueue(n)
	}
	put(store.ItemRef{Repo: otherRepo, Number: 200}, "implement", "Elsewhere", "")

	b := browsertest.Start(t, chrome)
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/"})
	b.Until("the lists", `document.querySelectorAll('app-rows li > a:not(.poimen)').length === 200`, 2*time.Minute)
	b.Screenshot("control-room-narrow.png")

	b.Expect("markup of others is text", `(() => {
		const room = document.querySelector('app-control-room');
		return room.textContent.includes('Title <img src=x>') && room.textContent.includes('Checks are <b>red</b>.')
			&& !room.querySelector('img, b');
	})()`)
	b.Expect("no sideways scrolling at 400 px", `document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-control-room, app-control-room *:not(.read)')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`)

	// Tab reaches Needs you, its heading that closes the list first, then the time grid.
	tab := func() {
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
	}
	b.Until("the time grid", `document.querySelector('app-activity-grid .frame:not(.reading)') !== null`, 30*time.Second)
	b.Expect("the last 12 hours in one line, with columns to tell apart", `(() => {
		const cells = [...document.querySelectorAll('app-activity-grid [role=gridcell]')];
		const boxes = cells.map((c) => c.getBoundingClientRect());
		return document.querySelectorAll('app-activity-grid [role=row]').length === 1 && cells.length === 48
			&& boxes.every((box, i) => box.width >= 4 && (i === 0 || box.left >= boxes[i - 1].right + 0.5));
	})()`)
	b.Eval(`document.querySelector('#repo').focus()`)
	tab()
	b.Expect("the keyboard reaches the heading", `document.activeElement === document.querySelector('#needs button')`)
	tab()
	b.Expect("the keyboard reaches the first row", `document.activeElement.dataset.key === '`+repo+`#1'`)
	tab()
	b.Expect("the keyboard reaches the button that solves it", `document.activeElement.textContent.trim() === 'Give back to partition'`)
	tab()
	b.Expect("the keyboard reaches the guide of the handover", `document.activeElement.getAttribute('href') === 'https://docs.example/partition/handover'`)
	tab()
	b.Expect("the keyboard reaches the link to poimen", `document.activeElement.getAttribute('href') === 'poimen://task?repo=`+repo+`&issue=1'`)
	tab()
	b.Expect("the keyboard reaches the button that tries to solve it", `document.activeElement.textContent.trim() === 'Try to solve'`)
	tab()
	b.Expect("the keyboard reaches a column of the time grid", `document.activeElement.matches('app-activity-grid [role=gridcell]')`)
	b.Eval(`window.column = document.activeElement`)
	b.Press("ArrowLeft", 37)
	b.Expect("the arrows move between columns", `document.activeElement === window.column.previousElementSibling`)
	b.Press("Enter", 13)
	b.Until("what happened in the column", `document.querySelector('app-activity-grid .details h3') !== null`, 5*time.Second)
	tab()
	b.Expect("the keyboard reaches the link to the activity by repository", `document.activeElement.getAttribute('href') === '/activity'`)

	// A person reads far down; then a worker takes a job.
	b.Eval(`(() => {
		const row = document.querySelector('[data-key="` + repo + `#150"]');
		row.scrollIntoView({ block: 'center' });
		row.focus({ preventScroll: true });
		window.top150 = row.getBoundingClientRect().top;
	})()`)
	if job := e.pull(worker, 2); job == nil {
		t.Fatal("no job to take")
	}
	b.Until("the event without a reload", `document.querySelector('section[aria-labelledby="running"] [data-key="`+repo+`#2"]') !== null`, 5*time.Second)
	b.Expect("the focus stays", `document.activeElement.dataset.key === '`+repo+`#150'`)
	b.Expect("what is read stays in place",
		`Math.abs(document.activeElement.getBoundingClientRect().top - window.top150) <= 2`)

	// The filter is in the address.
	b.Eval(`document.querySelector('#repo').click()`)
	b.Until("the options of the filter", `document.querySelector('[role="option"]') !== null`, 5*time.Second)
	b.Eval(`[...document.querySelectorAll('[role="option"]')].find((o) => o.textContent.trim() === '` + otherRepo + `').click()`)
	b.Until("the filter", `new URL(location.href).searchParams.get('repo') === '`+otherRepo+`'
		&& document.querySelectorAll('app-rows li > a:not(.poimen)').length === 1`, 5*time.Second)

	b.Eval(`document.querySelector('#repo').click()`)
	b.Until("the options of the filter", `document.querySelector('[role="option"]') !== null`, 5*time.Second)
	b.Eval(`[...document.querySelectorAll('[role="option"]')].find((o) => o.textContent.trim() === 'All repositories').click()`)
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Until("the lists again", `document.querySelectorAll('app-rows li > a:not(.poimen)').length === 200`, 5*time.Second)
	// The workers stay in view at the end of the lists.
	b.Eval(`(() => { const main = document.querySelector('.layout-main'); main.scrollTop = main.scrollHeight; })()`)
	b.Expect("the workers stay in view", `(() => {
		const main = document.querySelector('.layout-main');
		const box = document.querySelector('app-control-room aside').getBoundingClientRect();
		const page = main.getBoundingClientRect();
		return main.scrollTop > 1000 && box.top >= page.top && box.bottom <= page.bottom;
	})()`)
	b.Screenshot("control-room-end.png")
	b.Eval(`document.querySelector('#next button').click()`)
	b.Until("the closed list", `document.querySelector('#next-list').getBoundingClientRect().height === 0`, 5*time.Second)
	b.Screenshot("control-room-closed.png")
	b.Eval(`document.querySelector('#next button').click()`)
	b.Eval(`document.querySelector('app-control-room h2').scrollIntoView({ block: 'center' })`)
	b.Screenshot("control-room.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	b.Screenshot("control-room-dark.png")

	// The board and the workers, narrow.
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	for path, ready := range map[string]string{
		"/board": `document.querySelectorAll('app-board li').length === 200`,
		"/workers": `document.querySelectorAll('app-workers-page li').length === 1
			&& document.querySelector('app-workers-page li hx-tag').textContent.trim() !== ''`,
	} {
		b.Call("Page.navigate", map[string]any{"url": app.URL + path})
		b.Until(path, ready, 30*time.Second)
		b.Expect("no sideways scrolling of "+path+" at 400 px", `document.documentElement.scrollWidth <= 400`)
		b.Eval(`document.getElementById([...document.querySelectorAll('app-filter-select label')].pop().htmlFor).focus()`)
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.Expect("the keyboard goes on into "+path, `document.activeElement !== document.body && !document.activeElement.closest('app-filter-select')`)
		b.Screenshot(path[1:] + "-narrow.png")
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
		})
		if path == "/workers" {
			b.Expect("the cards of the workers use the width of the page", `(() => {
				const card = document.querySelector('app-workers-page li').getBoundingClientRect();
				return card.width > 0.9 * document.querySelector('app-workers-page').getBoundingClientRect().width
					&& card.width > 800;
			})()`)
		}
		b.Screenshot(path[1:] + ".png")
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
		})
	}

	// Below 640 px the board is one list per step, without sideways scrolling,
	// also grouped; from 640 px on it has its columns.
	widen := func(width int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": 800, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	lists := `(() => {
		const page = document.querySelector('app-board');
		const main = document.querySelector('.layout-main');
		return !page.querySelector('.board')
			&& [...page.querySelectorAll('hx-list')].map((list) => list.getAttribute('aria-label')).join() === 'implement,handover'
			&& document.documentElement.scrollWidth <= innerWidth && main.scrollWidth <= main.clientWidth
			&& [page, ...page.querySelectorAll('*')].every((n) => !['auto', 'scroll'].includes(getComputedStyle(n).overflowX) || n.scrollWidth <= n.clientWidth)
			&& [...page.querySelectorAll('li, h2, select')].every((n) => n.getBoundingClientRect().right <= innerWidth + 0.5);
	})()`
	for _, width := range []int{375, 639} {
		widen(width)
		b.Call("Page.navigate", map[string]any{"url": app.URL + "/board"})
		b.Until(fmt.Sprintf("the board at %d px", width), `innerWidth === `+strconv.Itoa(width)+` && document.querySelectorAll('app-board li').length === 200`, 30*time.Second)
		b.Expect(fmt.Sprintf("one list per step at %d px", width), lists)
	}
	// The arrows go from a card to its link to GitHub, back and on to the next card.
	b.Eval(`document.querySelector('app-board a[data-key="` + repo + `#2"]').focus()`)
	b.Press("ArrowRight", 39)
	b.Expect("the keyboard reaches the link to GitHub", `document.activeElement.matches('app-board li > a.github')`)
	b.Press("ArrowLeft", 37)
	b.Press("ArrowDown", 40)
	b.Expect("the keyboard reaches the next card", `document.activeElement.matches('app-board li:nth-child(2) > a')`)
	widen(640)
	b.Until("the columns at 640 px", `document.querySelector('app-board .board') !== null`, 5*time.Second)
	b.Expect("the focus stays when the width changes", `document.activeElement.matches('app-board .board li > a[data-key]')`)
	widen(400)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/board?group=repo"})
	b.Until("the groups", `document.querySelectorAll('app-board section.group-list > h2').length === 2`, 30*time.Second)
	b.Expect("no sideways scrolling of the groups", `document.documentElement.scrollWidth <= 400`)
	b.Screenshot("board-grouped-narrow.png")

	// Without a grouping the board is one column per step, without lanes. Grouped,
	// a cell without a card is a thin line, however high its lane is.
	widen(1280)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/board"})
	b.Until("the whole board", `document.querySelectorAll('app-board li').length === 200`, 30*time.Second)
	b.Expect("a column per step and no lanes", `(() => {
		const headings = [...document.querySelectorAll('app-board .board > h2')];
		const cells = [...document.querySelectorAll('app-board .board > .cell')];
		return !document.querySelector('app-board .lane') && headings.length === 2 && cells.length === 2
			&& cells.every((c, i) => Math.abs(c.getBoundingClientRect().left - headings[i].getBoundingClientRect().left) < 1);
	})()`)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/board?group=repo"})
	b.Until("the lanes", `document.querySelectorAll('app-board .lane').length === 2
		&& document.querySelectorAll('app-board li').length === 200`, 30*time.Second)
	b.Expect("an empty cell beside a high one is thin", `(() => {
		const cells = [...document.querySelectorAll('app-board .cell.empty')];
		return cells.length > 0 && cells.every((c) => c.getBoundingClientRect().height <= 2 && c.getBoundingClientRect().width > 100);
	})()`)
	b.Screenshot("board-grouped.png")

	// The address of an item opens it, also after a reload that signs in anew.
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/items/" + repo + "/1"})
	b.Until("the item", `document.querySelector('app-item [data-entry]') !== null`, 30*time.Second)
	b.Expect("the reason of the handover, as text", `(() => {
		const page = document.querySelector('app-item');
		return page.textContent.includes('Checks are <b>red</b>.') && !page.querySelector('img, b')
			&& location.pathname === '/items/`+repo+`/1';
	})()`)
	b.Expect("the title names the item", `document.title.endsWith('#1 Title <img src=x> · `+repo+`')`)
	b.Screenshot("item-handover.png")

	// An item in work is taken over from its page, narrow and dark.
	put(store.ItemRef{Repo: repo, Number: 201}, "implement", "Take me", "")
	// With a pull request, so that the header has more actions than fit one line.
	taken := store.ItemRef{Repo: repo, Number: 201}
	inStep := func(step string) {
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			if err := e.store.PutItem(ctx, tx, store.Item{
				Ref: taken, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: step,
				State: json.RawMessage(`{"pull":7}`),
			}); err != nil {
				return err
			}
			// The app reads the state anew for this event; the row alone tells it nothing.
			_, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceDispatcher, Key: step + ":" + taken.String(), Type: "item.step_changed",
				Item: &taken, Payload: json.RawMessage(`{"to":"` + step + `"}`),
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	inStep("implement")
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/items/" + repo + "/201"})
	button := `document.querySelector('app-hand-over button')`
	b.Until("the button", button+` !== null`, 30*time.Second)
	// The header and then the notice Needs you have these actions, each inside the window, and neither the page nor
	// an element of it scrolls sideways: the layout scrolls in an element of its own.
	reachable := func(actions string) string {
		return `(() => {
			const page = document.querySelector('app-item');
			const main = document.querySelector('.layout-main');
			const found = [...page.querySelectorAll('.actions :is(a, button), app-item-handover .solve :is(a, button)')];
			const tags = [...page.querySelectorAll('.facts hx-tag')];
			return found.map((n) => n.textContent.trim()).join() === '` + actions + `' && tags.length === 5
				&& document.documentElement.scrollWidth <= innerWidth && main.scrollWidth <= main.clientWidth
				&& [page, ...page.querySelectorAll('*')].every((n) => !['auto', 'scroll'].includes(getComputedStyle(n).overflowX) || n.scrollWidth <= n.clientWidth)
				&& [...found, ...tags].every((n) => {
					const box = n.getBoundingClientRect();
					return box.width > 0 && box.left >= 0 && box.right <= innerWidth + 0.5;
				});
		})()`
	}
	b.Expect("the actions of an item in work at 400 px", reachable("Hand over to poimen,Open pull request #7,Open issue"))
	key := func(name string, code int) {
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": name, "code": name, "windowsVirtualKeyCode": code})
		}
	}
	ask := func() {
		b.Eval(button + `.focus()`)
		b.Eval(button + `.click()`)
		b.Until("the focus on Cancel", `document.activeElement.textContent.trim() === 'Cancel'`, 5*time.Second)
	}
	ask()
	b.Expect("the dialog fits 400 px", `(() => {
		const box = document.querySelector('[role="dialog"]').getBoundingClientRect();
		return box.width > 200 && box.left >= 0 && box.right <= 400 && box.top >= 0 && box.bottom <= 800;
	})()`)
	b.Screenshot("hand-over.png")
	key("Escape", 27)
	b.Until("closed by Escape", `document.querySelector('[role="dialog"]') === null`, 5*time.Second)
	b.Expect("the focus is back", `document.activeElement === `+button)
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	ask()
	b.Screenshot("hand-over-other-theme.png")
	tab()
	b.Expect("the keyboard reaches Hand over", `document.activeElement.textContent.trim() === 'Hand over'`)
	b.Eval(`document.activeElement.click()`)
	b.Until("the handover", `document.querySelector('app-item a[href^="poimen:"]') !== null && `+button+` === null`, 10*time.Second)
	// The flow of the test does not run: the step the take-over leads to is written here.
	inStep("handover")
	b.Until("the give-back", `document.querySelector('app-give-back button') !== null`, 10*time.Second)
	b.Expect("the actions of a handed-over item at 400 px", reachable("Give back to partition,Open pull request #7,Open issue,Open in poimen,Try to solve"))
	b.Expect("the main action stands with the reason", `document.querySelector('app-item-handover .solve a[href^="poimen:"]') !== null`)
	b.Screenshot("hand-over-done.png")

	// The priority of an issue that waits for a blocker is set from its row,
	// narrow and with the keyboard: it has the mark then, and keeps the focus.
	blocked.Store(true)
	enter := func() {
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"})
		}
	}
	option := func(number int, at int) string {
		return fmt.Sprintf(`document.querySelectorAll('[aria-label="Priority of %s #%d"] button')[%d]`, repo, number, at)
	}
	// In the control room the choice is behind the menu of the row.
	menu := fmt.Sprintf(`document.querySelector('button[aria-label="Priority of %s #%d"]')`, repo, 300)
	fitsPage := `document.documentElement.scrollWidth <= 400`
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/"})
	b.Until("the menu of the blocked issue", menu+` !== null`, 30*time.Second)
	b.Eval(menu + `.focus()`)
	enter()
	b.Until("the focus in the menu", `document.activeElement.getAttribute('role') === 'menuitem'
		&& document.activeElement.textContent.trim() === 'High'`, 5*time.Second)
	enter()
	b.Until("the mark of the blocked issue",
		menu+`?.closest('li').textContent.includes('High priority') === true`, 10*time.Second)
	b.Expect("the focus stays on the control", `document.activeElement === `+menu)
	b.Expect("the jobs with a place come first", `document.querySelector('#next-list li .line').textContent.trim().startsWith('Place 1 ')`)
	b.Expect("no sideways scrolling with the menu at 400 px", fitsPage)
	// Narrow, an entry is a block: what else it says follows below the title.
	b.Expect("an entry is a block at 400 px", `(() => {
		const row = document.querySelector('#next-list li a');
		const title = row.querySelector('strong').getBoundingClientRect();
		return [...row.querySelectorAll('.step, .line')]
			.every((n) => n.getBoundingClientRect().top >= title.bottom - 1);
	})()`)
	b.Eval(menu + `.scrollIntoView({ block: 'center' })`)
	b.Screenshot("priority-blocked-narrow.png")

	// Wide, an entry is one line, under Next with why it waits on a second one, and
	// the columns of both lists are aligned.
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Expect("one line, and why it waits below", `(() => {
		const row = [...document.querySelectorAll('#next-list li a')][0];
		const middle = (n) => { const box = n.getBoundingClientRect(); return (box.top + box.bottom) / 2; };
		const parts = [...row.querySelectorAll('.number, strong, .step, app-ago')];
		return parts.length === 4 && parts.every((n) => Math.abs(middle(n) - middle(parts[0])) < 6)
			&& row.querySelector('.line').getBoundingClientRect().top >= row.querySelector('strong').getBoundingClientRect().bottom - 1;
	})()`)
	b.Expect("the columns of both lists are aligned", `['.number', 'strong', '.step'].every((part) => {
		const left = (list) => document.querySelector('#' + list + '-list li a ' + part).getBoundingClientRect().left;
		return Math.abs(left('running') - left('next')) < 1;
	})`)
	long := `document.querySelector('#next-list li a strong')`
	b.Eval(long + `.textContent = 'A very long title '.repeat(20)`)
	b.Expect("a long title is cut off", `getComputedStyle(`+long+`).textOverflow === 'ellipsis'
		&& `+long+`.scrollWidth > `+long+`.clientWidth && `+fitsPage[:len(fitsPage)-6]+` <= 1280`)
	// The keyboard reads it in the row it is on.
	b.Eval(`document.querySelector('#next button').focus()`)
	tab()
	b.Expect("the focused row shows its whole title", `document.activeElement.contains(`+long+`)
		&& `+long+`.scrollWidth <= `+long+`.clientWidth + 1`)
	b.Screenshot("control-room-lines.png")

	// Also the reason of a blocked issue: its blockers are cut off, and all of
	// them are read by the pointer and in the row the keyboard is on.
	waits := `document.querySelector('#blocked-list app-waits-for')`
	cut := `(() => {
		const reason = ` + waits + `;
		return reason.getBoundingClientRect().height < 1.8 * parseFloat(getComputedStyle(reason).fontSize)
			&& reason.scrollWidth > reason.clientWidth && getComputedStyle(reason).textOverflow === 'ellipsis';
	})()`
	b.Expect("one line with several blockers", cut)
	b.Expect("the pointer reads every blocker", waits+`.title === 'also waits for #1, `+otherRepo+`#3, `+otherRepo+`#4.'`)
	b.Eval(waits + `.closest('li').querySelector('a').focus({ focusVisible: true })`)
	whole := waits + `.scrollWidth <= ` + waits + `.clientWidth + 1`
	b.Expect("the focused row shows every blocker", whole)
	tab()
	b.Expect("the keyboard is on a blocker, shown whole", `document.activeElement.closest('app-waits-for') !== null && `+whole)

	// On the page of an item, narrow again.
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/items/" + repo + "/150"})
	b.Until("the choice of the item", option(150, 2)+` !== undefined`, 30*time.Second)
	b.Eval(option(150, 2) + `.focus()`)
	enter()
	b.Until("low", option(150, 2)+`.getAttribute('aria-pressed') === 'true'`, 10*time.Second)
	b.Expect("the focus stays", `document.activeElement === `+option(150, 2))
	b.Expect("no sideways scrolling of the item at 400 px", fitsPage)
	b.Screenshot("priority-item-narrow.png")
	priorities, err := e.store.Priorities(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(priorities) != 2 || priorities[0].Ref.Number != 150 || priorities[0].Priority != store.PriorityLow ||
		priorities[1].Ref.Number != 300 || priorities[1].Priority != store.PriorityHigh {
		t.Errorf("the priorities are not stored: %+v", priorities)
	}

	// A violation of the content security policy fails the test: the listener is
	// there before the first script of each document.
	b.Call("Page.enable", map[string]any{})
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `window.violations = [];
		document.addEventListener('securitypolicyviolation', (e) => window.violations.push(e.violatedDirective + ' ' + e.blockedURI + ' ' + e.sourceFile + ':' + e.lineNumber))`})
	policy := func(where string) {
		t.Helper()
		b.Expect("no violation of the content security policy "+where,
			`window.violations.length === 0 || window.violations.join('; ')`)
	}
	size := func(width, height int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	named := `[...document.querySelectorAll('app-settings-page input, app-settings-page button')]
		.every((c) => c.getAttribute('aria-label') || c.textContent.trim() || [...c.labels].some((l) => l.textContent.trim()))`
	// AG Grid measures heights in an element that is not seen and has no width.
	fits := `document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-settings-page *:not(.read, .ag-measurement-container)')].every((n) => n.scrollWidth <= n.clientWidth + 1 || getComputedStyle(n).overflowX === 'visible') &&
		[...document.querySelectorAll('app-settings-page input, app-settings-page button')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`
	row := func(text string) string {
		return `[...document.querySelectorAll('.hx-settings-list button')].find((b) => b.textContent.trim() === '` + text + `')`
	}
	shows := func(crumb string) string {
		return `document.querySelector('.hx-settings-header h1')?.textContent.replace(/\s+/g, ' ').trim() === '` + crumb + `'`
	}

	// A picture and a measure are taken when nothing moves any more.
	still := func() {
		b.Until("the end of the transitions", `document.getAnimations().length === 0`, 5*time.Second)
	}

	// The settings, narrow: first the list, then the page, and a way back. An
	// operator changes the schedule of their worker with the keyboard.
	size(400, 800)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings"})
	b.Until("the list of pages", row("owner / mac")+` !== undefined`, 30*time.Second)
	b.Expect("the list without a page", `document.querySelector('.hx-settings-main') === null`)
	b.Expect("no sideways scrolling of the list at 400 px", fits)
	still()
	b.Screenshot("settings-list-narrow.png")
	b.Eval(row("Cost limit") + `.click()`)
	b.Until("the cost limit", shows("General › Cost limit"), 5*time.Second)
	b.Expect("the cost limit is read-only and says why", `(() => {
		const page = document.querySelector('app-settings-page');
		return page.textContent.includes('only an admin changes the cost limit')
			&& !page.querySelector('app-cost-limit-form');
	})()`)
	b.Eval(`[...document.querySelectorAll('app-settings-page button')].find((b) => b.textContent.trim() === 'All settings').click()`)
	b.Until("back to the list", row("owner / mac")+` !== undefined`, 5*time.Second)
	b.Eval(row("owner / mac") + `.focus()`)
	b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"})
	b.Call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Enter", "windowsVirtualKeyCode": 13})
	form := `document.querySelector('form[aria-label="Schedule of owner / mac"]')`
	// The worker opens at its first tab; showTab goes to another one.
	tabOf := func(name string) string {
		return `[...document.querySelectorAll('app-worker-page [role="tab"]')].find((t) => t.textContent.trim() === '` + name + `')`
	}
	showTab := func(name, shown string) {
		b.Eval(tabOf(name) + `.click()`)
		b.Until("the tab "+name, shown+` !== null`, 5*time.Second)
	}
	slots := `document.querySelector('app-worker-slots')`
	b.Until("the page of the worker", slots+` !== null`, 5*time.Second)
	b.Expect("the address names the tab", `location.pathname === '/settings/workers/owner/mac/slots'`)
	showTab("Schedule", form)
	b.Expect("the address names the schedule", `location.pathname === '/settings/workers/owner/mac/schedule'`)
	b.Expect("no empty entry", form+`.querySelector('input, table') === null`)
	still()
	b.Screenshot("settings-empty-narrow.png")
	b.Eval(`[...` + form + `.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Add entry').click()`)
	b.Until("the entry", form+`.querySelector('tr.entry') !== null`, 5*time.Second)
	b.Expect("every control has a name", named)
	// A number input and a time picker have the name on their element, around the field.
	input := func(field string) string {
		return form + `.querySelector('input[name="` + field + `"], [name="` + field + `"] input')`
	}
	typeIn := func(field, text string) {
		b.Eval(input(field) + `.select()`)
		b.Call("Input.insertText", map[string]any{"text": text})
	}
	submit := func() {
		b.Eval(form + `.querySelector('button[type="submit"]').focus()`)
		b.Eval(`document.activeElement.click()`)
		b.Until("the question", `document.querySelector('[role="dialog"]') !== null`, 5*time.Second)
		tab()
		b.Expect("the keyboard reaches Change", `document.activeElement.textContent.trim() === 'Change'`)
		b.Eval(`document.activeElement.click()`)
	}
	// The time zone starts at that of the browser and is picked from a list with a filter.
	b.Eval(form + `.querySelector('[role="combobox"]').click()`)
	b.Until("the filter of the zones", `document.querySelector('.hx-select-overlay input') !== null`, 5*time.Second)
	b.Call("Input.insertText", map[string]any{"text": "UTC"})
	utc := `[...document.querySelectorAll('[role="option"]')].find((o) => o.textContent.trim() === 'UTC')`
	b.Until("the zone", utc+` !== undefined`, 5*time.Second)
	b.Eval(utc + `.click()`)
	// Space checks a day.
	b.Eval(form + `.querySelector('[data-day="mon"]').focus()`)
	for _, kind := range []string{"keyDown", "keyUp"} {
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": " ", "code": "Space", "windowsVirtualKeyCode": 32, "text": " "})
	}
	b.Expect("Space checks the day", form+`.querySelector('[data-day="mon"]').checked`)
	typeIn("from", "22:00")
	// The dispatcher refuses an entry that ends where it begins.
	typeIn("to", "22:00")
	typeIn("slots", "1")
	submit()
	b.Until("the refusal at the entry", form+`.textContent.includes('from and to are the same')`, 10*time.Second)
	b.Expect("the input stays", input("to")+`.value === '22:00'`)
	still()
	b.Screenshot("settings-refused.png")
	typeIn("to", "06:00")
	submit()
	b.Until("saved", `document.querySelector('app-settings-page').textContent.includes('Saved.')
		&& document.querySelector('app-settings-page').textContent.includes('Changed by owner')`, 10*time.Second)
	b.Expect("no sideways scrolling of the settings at 400 px", fits)
	still()
	b.Screenshot("settings-narrow.png")

	// The tab of the slots limits them by hand.
	limit := `document.querySelector('form[aria-label="Limit of owner / mac"]')`
	showTab("Slots", limit)
	for _, field := range []string{`[name="slots"] input`, `input[name="until"]`} {
		b.Expect("the field "+field, limit+`.querySelector('`+field+`') !== null`)
	}
	b.Eval(limit + `.querySelector('[name="slots"] input').select()`)
	b.Call("Input.insertText", map[string]any{"text": "1"})
	b.Eval(limit + `.querySelector('button[type="submit"]').click()`)
	b.Until("the question of the limit", `document.querySelector('[role="dialog"]') !== null`, 5*time.Second)
	b.Eval(`[...document.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === 'Change').click()`)
	b.Until("the limit holds", `document.querySelector('app-worker-slots').textContent.includes('Decided by: a limit set by hand')
		&& document.querySelector('app-worker-slots').textContent.includes('May use now: 1 slot')`, 20*time.Second)
	b.Expect("no sideways scrolling with the limit at 400 px", fits)
	// The slots are at the top of the page.
	top := func() {
		b.Eval(`document.querySelector('app-worker-slots').scrollIntoView()`)
		still()
	}
	top()
	b.Screenshot("worker-slots-narrow.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	top()
	b.Screenshot("worker-slots-narrow-other-theme.png")
	showTab("Schedule", form)
	b.Eval(form + `.scrollIntoView()`)
	still()
	b.Screenshot("settings-narrow-dark.png")
	b.Eval(`[...document.querySelectorAll('app-settings-page button')].find((b) => b.textContent.trim() === 'All settings').click()`)
	b.Until("back to the list", row("owner / mac")+` !== undefined`, 5*time.Second)
	still()
	b.Screenshot("settings-list-narrow-dark.png")
	b.Eval(row("owner / mac") + `.click()`)
	b.Until("the page of the worker again", slots+` !== null`, 5*time.Second)
	showTab("Schedule", form)
	policy("at 400 px")

	// Wide: the tree beside the page, an entry on one line.
	size(1440, 900)
	b.Until("the tree", `document.querySelector('app-settings-page [role="tree"]') !== null`, 5*time.Second)
	still()
	b.Expect("an entry takes one line", `(() => {
		const boxes = [...document.querySelectorAll('tr.entry input, tr.entry button')].map((c) => c.getBoundingClientRect());
		return boxes.length === 11 && Math.max(...boxes.map((b) => b.top)) < Math.min(...boxes.map((b) => b.bottom));
	})()`)
	still()
	b.Screenshot("settings-dark.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	still()
	b.Screenshot("settings.png")
	showTab("Slots", slots)
	b.Eval(slots + `.scrollIntoView()`)
	still()
	b.Screenshot("worker-slots.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	still()
	b.Screenshot("worker-slots-other-theme.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	// Mod+F reaches the search, which finds a page by the name of the worker: Cmd
	// on a Mac, Ctrl elsewhere.
	mod := 2
	if runtime.GOOS == "darwin" {
		mod = 4
	}
	b.Eval(`document.querySelector('.hx-settings-tree [role="treeitem"]').focus()`)
	for _, kind := range []string{"keyDown", "keyUp"} {
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": "f", "code": "KeyF", "windowsVirtualKeyCode": 70, "modifiers": mod})
	}
	b.Expect("the keyboard reaches the search", `document.activeElement.classList.contains('hx-settings-search')`)
	b.Call("Input.insertText", map[string]any{"text": "mac"})
	labels := `[...document.querySelectorAll('.hx-settings-tree .hx-tree-node-label')].map((n) => n.textContent.trim()).join()`
	b.Until("the page found", labels+` === 'Workers,owner / mac'`, 5*time.Second)
	// The address names the page, so a reload and the back button lead to it.
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/repositories"})
	b.Until("the page after a load", shows("General › Repositories"), 30*time.Second)
	b.Eval(`[...document.querySelectorAll('.hx-settings-tree .hx-tree-node-label')].find((n) => n.textContent.trim() === 'owner / mac').click()`)
	b.Until("the page of the tree", slots+` !== null`, 5*time.Second)
	b.Eval(`history.back()`)
	b.Until("back", shows("General › Repositories"), 5*time.Second)
	b.Call("Page.reload", map[string]any{})
	b.Until("the page after a reload", shows("General › Repositories"), 30*time.Second)
	policy("at 1440 px")
	held, err := e.store.WorkerSlots(e.ctx, "owner", "mac")
	if err != nil || held.Limit == nil || held.Limit.Slots != 1 {
		t.Errorf("the limit is not stored: %+v %v", held, err)
	}
	stored, err := e.store.ChangedSettings(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, set := range stored {
		if set.Scope == (store.SettingScope{User: "owner", Worker: "mac"}) {
			found = set.By == "owner"
		}
	}
	if !found {
		t.Errorf("the schedule is not stored: %+v", stored)
	}

	// The repositories, narrow: the user of one opens its page from the table,
	// changes it and switches it on, all with the keyboard.
	if _, _, err := ChangeRepository(e.ctx, e.store, repo, "owner", func(r *config.Repo, _ bool) error {
		r.Base, r.User = "main", "owner"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	key = func(name string, code int) {
		text := map[string]string{"Enter": "\r", " ": " "}[name]
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": name, "windowsVirtualKeyCode": code, "text": text})
		}
	}
	size(400, 800)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/repositories"})
	rowOf := func(name string) string {
		return `document.querySelector('app-repository-table [data-repo="` + name + `"]')?.closest('.ag-row')`
	}
	row1 := rowOf(repo)
	sheet := `document.querySelector('app-repository-settings')`
	dialogs := func(n int) string {
		return `document.querySelectorAll('[role="dialog"]').length === ` + strconv.Itoa(n)
	}
	// Nothing of the list, of the page of one or of a dialog is wider than the window.
	// The tabs of the groups wrap.
	fitsRepositories := `document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-repository-table, app-repository-table .ag-row, app-repository-table .ag-row *, app-repository-settings [role="tabpanel"], app-repository-settings [role="tabpanel"] *:not(.read), [role="dialog"], [role="dialog"] *:not(.read)')]
			.every((n) => n.scrollWidth <= n.clientWidth + 1 || getComputedStyle(n).overflowX === 'visible') &&
		[...document.querySelectorAll('app-repository-table input, app-repository-table button, app-repository-settings [role="tabpanel"] input, app-repository-settings [role="tabpanel"] button, [role="dialog"] input, [role="dialog"] button')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`
	darkMode := `document.querySelector('hx-dark-mode-action button').click()`
	// pictures takes what is shown light and dark, at 1440 and 400 px.
	pictures := func(name string) {
		for _, theme := range []string{"light", "dark"} {
			if theme == "dark" {
				b.Eval(darkMode)
			}
			for _, width := range []int{1440, 400} {
				size(width, 900)
				still()
				if width == 400 {
					b.Expect("no sideways scrolling of the "+name+" at 400 px", fitsRepositories)
				}
				b.Screenshot(name + "-" + theme + "-" + strconv.Itoa(width) + ".png")
			}
		}
		b.Eval(darkMode)
		size(400, 800)
	}
	b.Until("the repository", row1+` != null`, 30*time.Second)
	b.Expect("an operator is offered no new repository", `![...document.querySelectorAll('app-settings-page button')]
		.some((b) => b.textContent.trim() === 'Add a repository')`)
	// shown says that the page of the repository shows the group.
	shown := func(group string) string {
		return sheet + `?.querySelector('[role="tab"][aria-selected="true"]')?.textContent.trim() === '` + group + `'`
	}
	open := func(group string) {
		b.Eval(`[...` + sheet + `.querySelectorAll('[role="tab"]')].find((t) => t.textContent.trim() === '` + group + `').click()`)
		b.Until("the group "+group, shown(group)+` && `+dialogs(0), 5*time.Second)
	}
	b.Eval(row1 + `.focus()`)
	key("Enter", 13)
	b.Until("the page opened by Enter", shown("General")+` && `+dialogs(0), 5*time.Second)
	b.Expect("the page has an address", `location.pathname === '/settings/repositories/`+repo+`/settings'`)
	b.Expect("an operator is offered no base or user", sheet+`.querySelector('input[name="base"], input[name="user"]') === null`)
	b.Eval(`history.back()`)
	b.Until("back to the list", row1+` != null && `+sheet+` === null`, 5*time.Second)
	b.Expect("the focus is back on the row", `document.activeElement === `+row1)
	key(" ", 32)
	b.Until("the page opened by Space", shown("General"), 5*time.Second)
	// The back button leaves the group, unless something is typed.
	open("Intake")
	b.Eval(sheet + `.querySelector('input[name="accept_label"]').select()`)
	b.Call("Input.insertText", map[string]any{"text": "go"})
	b.Eval(`history.back()`)
	b.Until("the question to discard", dialogs(1)+` && document.body.textContent.includes('What you typed is not saved.')`, 5*time.Second)
	dialogButton := func(name string) string {
		return `[...document.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === '` + name + `')`
	}
	b.Eval(dialogButton("Keep editing") + `.click()`)
	b.Until("kept", dialogs(0)+` && location.pathname.endsWith('/intake')`, 5*time.Second)
	b.Expect("what was typed stays", sheet+`.querySelector('input[name="accept_label"]').value === 'go'`)
	b.Eval(`history.back()`)
	b.Until("the question again", dialogs(1), 5*time.Second)
	b.Eval(dialogButton("Discard") + `.click()`)
	b.Until("discarded", dialogs(0)+` && location.pathname.endsWith('/settings')`, 5*time.Second)
	// save presses Save of the shown group and reaches Change with the keyboard.
	save := func() {
		b.Eval(sheet + `.querySelector('button[type="submit"]').focus()`)
		b.Eval(`document.activeElement.click()`)
		b.Until("the question", dialogs(1), 5*time.Second)
		tab()
		b.Expect("the keyboard reaches Change", `document.activeElement.textContent.trim() === 'Change'`)
	}
	open("After the merge")
	b.Eval(sheet + `.querySelector('input[name="close_issues"]').focus()`)
	key(" ", 32)
	save()
	key("Enter", 13)
	b.Until("the change", sheet+`.textContent.includes('Saved. It holds at once.') && `+dialogs(0), 10*time.Second)
	open("General")
	flip := sheet + `.querySelector('input[role="switch"]')`
	b.Eval(flip + `.focus()`)
	key(" ", 32)
	b.Eval(sheet + `.querySelector('button[type="submit"]').click()`)
	b.Until("the question before switching on", dialogs(1), 5*time.Second)
	b.Expect("what follows is said", `document.querySelector('[role="dialog"] .follows').textContent.includes('merged into main')`)
	b.Screenshot("repository-switch-on.png")
	b.Eval(dialogButton("Change") + `.click()`)
	b.Until("switched on", flip+`.checked && `+dialogs(0), 10*time.Second)
	// A reload of the address opens the group.
	b.Call("Page.reload", map[string]any{})
	b.Until("the page after a reload", shown("General"), 30*time.Second)
	pictures("repository-page")
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/repositories"})
	b.Until("the list again", row1+`?.textContent.includes('Close the issue of a merged item')`, 30*time.Second)
	pictures("repository-table")

	// An admin chooses two of those the GitHub App can reach, which start
	// switched off, and removes one of them again.
	e.server.reachable.list = func(context.Context) (protocol.ReachableRepositories, error) {
		return protocol.ReachableRepositories{
			Repositories: []protocol.ReachableRepository{
				{Repo: repo, DefaultBranch: "main"},
				{Repo: "acme/new", DefaultBranch: "trunk"},
				{Repo: "acme/more", DefaultBranch: "main"},
				{Repo: "acme/an-archived-repository-with-a-rather-long-name", DefaultBranch: "main", Archived: true},
			},
			Unread: []protocol.UnreadInstallation{},
			Missing: protocol.MissingRepositories{
				Note:       "A repository is missing when the app is not installed for it.",
				InstallURL: "https://github.example/apps/partition/installations/new",
				Selected:   []protocol.SelectedInstallation{{Account: "acme", URL: "https://github.example/acme"}},
			},
		}, nil
	}
	role.Store("boss")
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/repositories"})
	add := `[...document.querySelectorAll('app-settings-page button')].find((b) => b.textContent.trim() === 'Add repositories')`
	b.Until("the button to add", add+` !== undefined`, 30*time.Second)
	// The pictures are named by the theme they begin in.
	if light, err := b.Evaluate(`!document.documentElement.classList.contains('app-dark')`); err != nil {
		t.Fatal(err)
	} else if light != true {
		b.Eval(darkMode)
	}
	b.Eval(add + `.click()`)
	form = `document.querySelector('form[aria-label="Add repositories"]')`
	choice := func(name string) string {
		return `[...document.querySelectorAll('[role="option"]')].find((o) => o.textContent.trim().startsWith('` + name + `'))`
	}
	b.Until("the list", choice("acme/new")+` !== undefined`, 10*time.Second)
	b.Expect("one partition has cannot be chosen", choice(repo)+`.getAttribute('aria-disabled') === 'true'`)
	b.Expect("an archived one is marked", choice("acme/an-archived")+`.textContent.includes('(archived)')`)
	b.Eval(choice("acme/new") + `.click()`)
	b.Eval(choice("acme/more") + `.click()`)
	b.Until("the bases", form+`.querySelector('input[name="base acme/new"]')?.value === 'trunk'`, 5*time.Second)
	typeIn("user", "owner")
	pictures("repository-add-form")
	b.Eval(form + `.querySelector('button[type="submit"]').click()`)
	b.Until("the question", dialogs(2), 5*time.Second)
	b.Expect("it is said to start off", `document.querySelector('[role="dialog"] .follows').textContent.includes('starts switched off')`)
	still()
	b.Screenshot("repository-add.png")
	b.Eval(dialogButton("Add") + `.click()`)
	results := `[...document.querySelectorAll('ul[aria-label="Result"] li')].map((li) => li.textContent).join()`
	b.Until("added", dialogs(1)+` && `+results+`.includes('partition user grant owner acme/more')`, 10*time.Second)
	b.Expect("it is said that they are off", results+`.includes('Added. It is switched off.')`)
	b.Eval(`document.querySelector('ul[aria-label="Result"]').scrollIntoView()`)
	pictures("repository-added")
	key("Escape", 27)
	b.Until("closed again", dialogs(0), 5*time.Second)

	b.Eval(rowOf("acme/new") + `.click()`)
	remove := sheet + `?.querySelector('button[name="remove"]')`
	b.Until("the page of the new one", shown("General"), 10*time.Second)
	open("Remove")
	b.Until("the way to remove", remove+` != null`, 10*time.Second)
	b.Eval(remove + `.scrollIntoView({ block: 'end' })`)
	pictures("repository-remove")
	b.Eval(remove + `.click()`)
	b.Until("the question to remove", dialogs(1), 5*time.Second)
	b.Expect("what stays is said", `[...document.querySelectorAll('[role="dialog"] .follows')].some((p) => p.textContent.includes('What stays:'))`)
	pictures("repository-remove-question")
	b.Eval(`[...document.querySelectorAll('[role="dialog"]')].at(-1).querySelector('[hxDialogFooter] button:last-child').click()`)
	b.Until("removed", dialogs(0)+` && document.querySelector('app-settings-page').textContent.includes('Removed acme/new.') && `+rowOf("acme/new")+` === undefined`, 10*time.Second)
	size(1280, 800)
	b.Screenshot("repositories.png")
	policy("on the repositories")

	// The admin changes the cost limit on its page.
	size(1440, 900)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/cost-limit"})
	b.Until("the form of the cost limit", `document.querySelector('app-cost-limit-form input') !== null`, 30*time.Second)
	still()
	b.Screenshot("settings-cost-dark.png")
	policy("on the cost limit")

	// The labels of the instance: an admin changes the accept label and is told
	// first what follows.
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/labels"})
	form = `document.querySelector('form[aria-label="Accept label of the instance"]')`
	b.Until("the labels", form+` !== null`, 30*time.Second)
	b.Expect("every control of the labels has a name", named)
	still()
	b.Screenshot("labels.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	still()
	b.Screenshot("labels-dark.png")
	size(400, 800)
	b.Until("one column", `document.querySelector('app-settings-page [role="tree"]') === null`, 5*time.Second)
	still()
	b.Expect("no sideways scrolling of the labels at 400 px", fits)
	b.Screenshot("labels-narrow-dark.png")
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	still()
	b.Screenshot("labels-narrow.png")
	b.Eval(`document.querySelector('.hx-settings-scroll').scrollTop = 1e6`)
	still()
	b.Expect("the labels with a fixed name are in the flow of the page", `(() => {
		const list = document.querySelector('app-fixed-labels table');
		const heading = list.previousElementSibling.getBoundingClientRect();
		return list.getBoundingClientRect().top >= heading.bottom && list.offsetParent !== null;
	})()`)
	b.Screenshot("labels-fixed-narrow.png")
	typeIn("accept_label", "go")
	// confirm sends a form and reaches Change with the keyboard.
	confirm := func(target string, open int) {
		b.Eval(target + `.focus()`)
		b.Eval(`document.activeElement.click()`)
		b.Until("the question", dialogs(open), 5*time.Second)
		tab()
		b.Expect("the keyboard reaches Change", `document.activeElement.textContent.trim() === 'Change'`)
	}
	confirm(form+`.querySelector('button[type="submit"]')`, 1)
	b.Expect("what follows is said", `document.querySelector('[role="dialog"] .follows').textContent.includes('without the label go')`)
	still()
	b.Screenshot("labels-ask-narrow.png")
	key("Enter", 13)
	b.Until("the label changed", `document.querySelector('app-label-form app-setting-save').textContent.includes('Saved.')
		&& `+form+`.querySelector('input[name="accept_label"]').value === 'go'`, 10*time.Second)
	policy("on the labels")

	// The admin adds a worker, is shown its token once, and removes it again.
	size(1440, 900)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/workers"})
	pageButton := func(name string) string {
		return `[...document.querySelectorAll('app-settings-page button')].find((b) => b.textContent.trim() === '` + name + `')`
	}
	b.Until("the page to add a worker", pageButton("Add worker")+` !== undefined`, 30*time.Second)
	b.Expect("it is said where the worker starts",
		`document.querySelector('.hx-settings-main').textContent.includes('partition starts no process there')`)
	b.Eval(pageButton("Add worker") + `.click()`)
	form = `document.querySelector('form[aria-label="Add a worker"]')`
	b.Until("the dialog to add a worker", form+` !== null`, 5*time.Second)
	typeIn("worker", "laptop")
	pictures("worker-add")
	b.Eval(form + `.querySelector('button[type="submit"]').click()`)
	b.Until("the token", `document.querySelector('pre.token')?.textContent.startsWith('ptn_') === true`, 10*time.Second)
	b.Expect("the token is in no address and no storage", `!location.href.includes('ptn_') &&
		!JSON.stringify([{ ...localStorage }, { ...sessionStorage }]).includes('ptn_')`)
	pictures("worker-token")
	b.Eval(dialogButton("Done") + `.click()`)
	b.Until("the token is gone", dialogs(0)+` && !document.body.textContent.includes('ptn_')`, 5*time.Second)
	// The next navigation starts a new document, without what these dialogs reported.
	policy("in the dialogs of a new worker")
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/workers/owner/laptop/token"})
	b.Until("the page of the new worker", pageButton("Remove worker")+` !== undefined`, 30*time.Second)
	b.Eval(pageButton("New token") + `.click()`)
	b.Until("the question for a new token", dialogs(1), 5*time.Second)
	pictures("worker-new-token")
	b.Eval(dialogButton("Cancel") + `.click()`)
	b.Until("cancelled", dialogs(0), 5*time.Second)
	b.Eval(pageButton("Remove worker") + `.click()`)
	b.Until("the question before removing", dialogs(1), 5*time.Second)
	pictures("worker-remove")
	b.Eval(dialogButton("Remove worker") + `.click()`)
	b.Until("removed", `document.querySelector('app-workers').textContent.includes('Removed owner / laptop.')
		&& location.pathname === '/settings/workers'`, 10*time.Second)
	policy("on the workers")

	// The admin changes the time limit of a worker, then sees the page
	// of the defaults.
	size(1440, 900)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/settings/workers/owner/mac/settings"})
	form = `document.querySelector('form[aria-label="Settings of owner / mac"]')`
	b.Until("the settings of the worker", form+` !== null`, 30*time.Second)
	typeIn("time_limit", "2h")
	b.Eval(form + `.querySelector('button[type="submit"]').click()`)
	b.Until("the question before a setting changes", dialogs(1), 5*time.Second)
	b.Expect("what changes is said",
		`document.querySelector('[role="dialog"]').textContent.includes('Time limit: 2h')`)
	b.Eval(dialogButton("Change") + `.click()`)
	b.Until("the own value", dialogs(0)+` && `+form+`.textContent.includes('own value of the worker')`, 10*time.Second)
	// What is shown of this page and of the defaults, without a violation of the
	// policy and without sideways scrolling.
	for _, page := range []struct{ name, path, shown string }{
		{"worker-settings", "/settings/workers/owner/mac/settings", `app-worker-settings form`},
		{"all-workers", "/settings/all-workers", `app-worker-defaults form`},
	} {
		size(1440, 900)
		b.Call("Page.navigate", map[string]any{"url": app.URL + page.path})
		shown := `document.querySelector('` + page.shown + `')`
		b.Until("the page "+page.name, shown+` !== null && document.querySelector('app-worker-file-keys a') !== null`, 30*time.Second)
		for _, theme := range []string{"light", "dark"} {
			if theme == "dark" {
				b.Eval(darkMode)
			}
			for _, width := range []int{1440, 400} {
				size(width, 900)
				b.Until("the layout", `(document.querySelector('app-settings-page [role="tree"]') === null) === `+
					strconv.FormatBool(width == 400), 5*time.Second)
				top := `app-worker-defaults`
				if page.name == "worker-settings" {
					top = `app-worker-settings`
				}
				b.Eval(`document.querySelector('` + top + `').scrollIntoView()`)
				still()
				if width == 400 {
					b.Expect("no sideways scrolling of "+page.name+" at 400 px", fits)
				}
				b.Screenshot(page.name + "-" + theme + "-" + strconv.Itoa(width) + ".png")
				b.Eval(`document.querySelector('app-worker-file-keys').scrollIntoView()`)
				still()
				b.Screenshot(page.name + "-end-" + theme + "-" + strconv.Itoa(width) + ".png")
			}
		}
		b.Eval(darkMode)
		policy("on " + page.name)
	}
}

// newBrowserApp is a dispatcher with the web app and an issuer that signs in
// whoever asks, the authorization code flow without a form, as the user of
// account-1. role names the role the next sign-in gets; blocked, if not nil,
// names the issues that wait for a blocker.
func newBrowserApp(t *testing.T, blocked func() ([]store.BlockedIssue, []string)) (*env, *httptest.Server, *atomic.Value) {
	t.Helper()
	return newBrowserAppFor(t, blocked, repo, otherRepo)
}

// repoUsers gives each repository to the user "owner".
func repoUsers(repos ...string) map[string]string {
	users := map[string]string{}
	for _, r := range repos {
		users[r] = "owner"
	}
	return users
}

// newBrowserAppFor is newBrowserApp with the repositories of the user, for a test
// that needs names of its own.
func newBrowserAppFor(t *testing.T, blocked func() ([]store.BlockedIssue, []string), repos ...string) (*env, *httptest.Server, *atomic.Value) {
	t.Helper()
	signer := webauthtest.New(t)
	var clock *fakeClock
	// The role the next sign-in gets.
	role := &atomic.Value{}
	role.Store("hand")
	idp := newBrowserIssuer(t, signer, "account-1", func() string { return role.Load().(string) },
		func() time.Time { return clock.Now() })
	verifier, err := webauth.New(webauth.Options{
		Issuer: idp.URL, Audience: webauthtest.Audience, KeysURL: signer.KeysURL, Roots: signer.Roots(),
		RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand",
		Now: func() time.Time { return clock.Now() },
	})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, Options{
		Blocked:        blocked,
		RepoUsers:      repoUsers(repos...),
		Web:            &WebOptions{Verifier: verifier, Issuer: idp.URL, IssuerOrigin: idp.URL, ClientID: "app", DocsURL: "https://docs.example/partition"},
		WorkerListener: testListener,
	})
	clock = e.clock
	ctx, cancel := context.WithCancel(e.ctx)
	t.Cleanup(cancel)
	go e.server.RunStream(ctx)
	app := httptest.NewTLSServer(e.server.WebHandler())
	t.Cleanup(app.Close)

	return e, app, role
}

// The repository of a row is whole where the window has room for it, and its owner
// is cut off first: the name after the slash stays down to the width at which a row
// becomes a block, and the title keeps its width beside it; the focused row shows
// both parts whole, wrapped as one text. In a block a name longer than its row wraps
// within it.
func TestTheNameOfARepositoryStaysWholeInTheRows(t *testing.T) {
	t.Parallel()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)
	const sandbox = "GravionLabs/delivery-sandbox"
	const mobile = "acme/field-service-mobile-app"
	// Longer than a row at 400 px, and than the column of a line.
	const long = "GravionLabs/elysion-business-backend-integration-tests"

	// Three issues need a person, three wait for a blocker: each names its repository.
	blockedRef := func(ref store.ItemRef, blockers ...string) store.BlockedIssue {
		return store.BlockedIssue{Ref: ref, Title: "Held back", Blockers: blockers, ReadAt: time.Unix(0, 0)}
	}
	e, app, _ := newBrowserAppFor(t, func() ([]store.BlockedIssue, []string) {
		return []store.BlockedIssue{
			blockedRef(store.ItemRef{Repo: sandbox, Number: 5}, mobile+"#1"),
			blockedRef(store.ItemRef{Repo: mobile, Number: 6}, sandbox+"#1"),
			blockedRef(store.ItemRef{Repo: long, Number: 7}, sandbox+"#1"),
		}, nil
	}, sandbox, mobile, long)
	e.worker("owner", "mac", 2, sandbox, mobile, long)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []store.ItemRef{{Repo: sandbox, Number: 1}, {Repo: mobile, Number: 2}, {Repo: long, Number: 3}} {
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			if err := e.store.PutItem(ctx, tx, store.Item{
				Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: "handover",
			}); err != nil {
				return err
			}
			write, _ := json.Marshal(map[string]any{"action": map[string]string{"kind": "handover", "reason": "Checks are red."}})
			_, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
				Source: store.SourceDispatcher, Key: "handover:" + ref.String(), Type: "tracker.write",
				Item: &ref, Payload: write,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	b := browsertest.Start(t, chrome)
	// High enough for all rows from 620 px on: a scrollbar would take its width from the titles.
	resize := func(width int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": 1600, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	resize(1920)
	// Without motion, so that no width is read while the menu moves.
	b.Call("Emulation.setEmulatedMedia", map[string]any{"features": []any{
		map[string]any{"name": "prefers-reduced-motion", "value": "reduce"},
	}})
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/"})
	b.Until("the rows of three repositories", `document.querySelectorAll('app-rows .repo').length >= 6
		&& document.querySelector('app-rows.lines .repo') !== null && document.querySelector('app-rows.solving .repo') !== null
		&& document.fonts.status === 'loaded'`, 2*time.Minute)
	// A part of a pixel too few already ends a text in an ellipsis.
	b.Eval(`window.whole = (n) => {
			const text = document.createRange();
			text.selectNodeContents(n);
			return text.getBoundingClientRect().width <= n.getBoundingClientRect().width + 0.05;
		};
		// The repositories whose name fits the column of a line.
		window.fitting = () => [...document.querySelectorAll('app-rows .repo')].filter((r) => r.title !== '` + long + `');
		// Of the column of the title: a row under a blocker is indented within it.
		window.narrowest = (list) => Math.min(...[...document.querySelectorAll(list + ' .main')]
			.map((n) => n.getBoundingClientRect().width + parseFloat(getComputedStyle(n).marginLeft)));`)

	// The least widths of a title: under Running, Next and Blocked those it had with a
	// column of 7rem for the repository; under Needs you what leaves room for a few words.
	// At 620 px the lists are just wide enough for an entry in one line.
	for _, at := range []struct{ width, line, solving int }{
		{width: 400}, {620, 108, 125}, {900, 139, 160}, {1024, 200, 250}, {1280, 216, 250}, {1440, 312, 350}, {1920, 600, 700},
	} {
		resize(at.width)
		// Until, not Expect: the menu follows the width a moment later.
		b.Until(fmt.Sprintf("the name of every repository is whole at %d px", at.width), `window.fitting().every((r) =>
			window.whole(r.querySelector('.name')) && r.querySelector('.name').textContent.startsWith('/') && r.title === r.textContent)`, 5*time.Second)
		b.Until(fmt.Sprintf("an entry is one line from 620 px on, at %d px", at.width),
			fmt.Sprintf(`[...document.querySelectorAll('app-rows .facts')].every((n) => (getComputedStyle(n).display === 'contents') === %t)`, at.line > 0), 5*time.Second)
		b.Until(fmt.Sprintf("the title of a line keeps its width at %d px", at.width), fmt.Sprintf(`window.narrowest('app-rows.lines') >= %d - 1`, at.line), 5*time.Second)
		b.Until(fmt.Sprintf("a title under Needs you keeps room at %d px", at.width), fmt.Sprintf(`window.narrowest('app-rows.solving') >= %d`, at.solving), 5*time.Second)
	}
	b.Expect("the whole repositories are whole at 1920 px",
		`window.fitting().every((r) => window.whole(r.querySelector('.owner')) && window.whole(r))`)

	// In a block nothing of a name longer than the row is cut off or leaves the row.
	resize(400)
	b.Until("a name longer than its row wraps within it at 400 px", `(() => {
		const repos = [...document.querySelectorAll('app-rows .repo')].filter((r) => r.title === '`+long+`');
		return repos.length === 2 && repos.every((r) => {
			const row = r.closest('li').getBoundingClientRect();
			const text = document.createRange();
			text.selectNodeContents(r);
			const lines = [...text.getClientRects()];
			return new Set(lines.map((l) => l.top)).size > 1
				&& lines.every((l) => l.left >= row.left - 0.5 && l.right <= row.right + 0.5 && l.bottom <= row.bottom + 0.5);
		}) && document.documentElement.scrollWidth <= window.innerWidth;
	})()`, 5*time.Second)

	// Where the owner is cut off in its line, the focused row shows it whole: owner and name
	// wrap as one text within the column.
	resize(1280)
	row := `document.querySelector('a[data-key="` + mobile + `#6"]')`
	b.Until("the owner is cut off at 1280 px", `!window.whole(`+row+`.querySelector('.owner'))`, 5*time.Second)
	b.Eval(row + `.focus()`)
	b.Expect("the focused row shows its repository whole", `(() => {
		const repo = document.activeElement.querySelector('.repo');
		const box = repo.getBoundingClientRect();
		const text = document.createRange();
		text.selectNodeContents(repo.querySelector('.owner'));
		const owner = [...text.getClientRects()];
		text.selectNodeContents(repo);
		return document.activeElement.matches(':focus-visible') && owner.length === 1
			&& owner[0].width <= repo.querySelector('.owner').getBoundingClientRect().width + 0.5
			&& [...text.getClientRects()].every((r) => r.left >= box.left - 0.5 && r.right <= box.right + 0.5 && r.bottom <= box.bottom + 0.5);
	})()`)
}

// The grid of items with 2,000 of them: the rows scroll without pages and only
// those in sight are built, the time to the first of them is in the log, a new
// state keeps the place, the focus and the widths, a row opens its item, at 400 px
// nothing scrolls sideways, and all of it under the content security policy of the
// web listener.
func TestTheItemsInABrowser(t *testing.T) {
	t.Parallel()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)
	e, app, _ := newBrowserApp(t, nil)
	// The worker makes the user and its repository.
	e.worker("owner", "mac", 2, repo, otherRepo)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}
	// In several transactions: each has 10 seconds, too few for all on a loaded machine.
	const items, batch = 2000, 100
	for first := 1; first <= items; first += batch {
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			for n := first; n < first+batch; n++ {
				if err := e.store.PutItem(ctx, tx, store.Item{
					Ref: store.ItemRef{Repo: repo, Number: n}, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: "merged",
				}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	b := browsertest.Start(t, chrome)
	b.Call("Page.enable", map[string]any{})
	b.WatchPolicy()
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		new MutationObserver((_, observer) => {
			if (document.querySelector('app-items-page [data-item]')) {
				window.firstRow = performance.now();
				observer.disconnect();
			}
		}).observe(document, { childList: true, subtree: true });`})
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/items"})
	b.Until("the first row", `window.firstRow !== undefined`, 30*time.Second)
	took, err := b.Evaluate(`Math.round(window.firstRow)`)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("2,000 items: first row %v ms after the start of the navigation", took)
	b.Expect("only the rows in sight are built",
		`document.querySelectorAll('app-items-page [data-item]').length < 100`)
	// The rows scroll within the grid, below its headings, and there are no pages.
	b.Eval(`window.scroller = () => [...document.querySelectorAll('app-items-page ag-grid-angular *')]
		.find((n) => ['auto', 'scroll'].includes(getComputedStyle(n).overflowY) && n.scrollHeight > n.clientHeight + 1000);
		window.inTheGrid = () => {
			const main = document.querySelector('.layout-main');
			const grid = document.querySelector('app-items-page ag-grid-angular').getBoundingClientRect();
			return main.scrollHeight <= main.clientHeight && window.scroller() !== undefined &&
				grid.bottom <= main.getBoundingClientRect().bottom &&
				document.documentElement.scrollWidth <= innerWidth &&
				// Every column is in sight as the grid starts.
				[...document.querySelectorAll('app-items-page ag-grid-angular *')]
					.every((n) => !['auto', 'scroll'].includes(getComputedStyle(n).overflowX) || n.scrollWidth <= n.clientWidth);
		}`)
	b.Expect("the rows scroll, not the page", `window.inTheGrid()`)
	b.Expect("the grid is styled", `getComputedStyle(document.querySelector('app-items-page .ag-row')).position === 'absolute'`)
	b.Screenshot("items.png")
	// The failure names the headings: their widths depend on the fonts of the machine.
	cut, err := b.Evaluate(`[...document.querySelectorAll('app-items-page .ag-header-cell app-grid-heading button')]
		.map((n) => {
			const cell = n.closest('.ag-header-cell');
			const outer = cell.getBoundingClientRect();
			const box = n.getBoundingClientRect();
			return box.left >= outer.left - 0.5 && box.right <= outer.right + 0.5 && n.scrollWidth <= n.clientWidth ? ''
				: [cell.getAttribute('col-id'), n.getAttribute('aria-label'), 'cell', outer.width, 'button', box.width,
					n.scrollWidth, n.clientWidth, getComputedStyle(n).fontFamily].join(' ');
		}).filter(Boolean).join('; ')`)
	if err != nil {
		t.Fatal(err)
	}
	if cut != "" {
		t.Errorf("headings cut off: %v", cut)
	}
	b.Eval(`window.scroller().scrollTop = 1e7`)
	b.Until("the last row", `[...document.querySelectorAll('app-items-page [data-item]')].some((n) => n.textContent.trim() === '#1')`, 5*time.Second)

	// The filter menu of a column: opened, used and closed with the keyboard. It
	// stays while the person types, and the focus goes back to its heading.
	press := func(key, text string, code int) {
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": key, "windowsVirtualKeyCode": code, "text": text})
		}
	}
	opener := `document.querySelector('app-items-page button[data-filter="number"]')`
	b.Eval(`window.scroller().scrollTop = 0; ` + opener + `.focus()`)
	press("Enter", "\r", 13)
	b.Until("the menu of the column, with the focus in it",
		`document.querySelector('.ag-filter-menu')?.contains(document.activeElement)`, 5*time.Second)
	// AG Grid focuses the menu, then the condition and its field follow by Tab.
	input := `document.activeElement === document.querySelector('.ag-filter-menu input')`
	for range 4 {
		time.Sleep(200 * time.Millisecond)
		if at, err := b.Evaluate(input); err != nil || at == true {
			break
		}
		press("Tab", "", 9)
	}
	b.Until("the field of the menu by Tab", input, 5*time.Second)
	b.Call("Input.insertText", map[string]any{"text": "198"})
	b.Until("the filtered rows and their address", `new URLSearchParams(location.search).get('number') === '198' &&
		document.querySelector('app-items-page .count').textContent.includes('11 of 2,000')`, 5*time.Second)
	b.Expect("the menu stays, and the heading says that it filters", `document.querySelector('.ag-filter-menu input') !== null &&
		`+opener+`.getAttribute('aria-label') === 'Filter Number, filtered'`)
	// Both themes; the button of the top bar would close the menu.
	for _, theme := range []string{"light", "dark"} {
		b.Eval(fmt.Sprintf(`document.documentElement.classList.toggle('app-dark', %t)`, theme == "dark"))
		time.Sleep(500 * time.Millisecond) // the controls change their colors over a moment
		b.Screenshot("items-filter-" + theme + ".png")
	}
	b.Eval(`document.documentElement.classList.remove('app-dark')`)
	press("Escape", "", 27)
	b.Until("the menu closed, the focus on its heading", `document.querySelector('.ag-filter-menu') === null &&
		document.activeElement === `+opener, 5*time.Second)
	b.Eval(`document.querySelector('app-items-page button[data-clear]').click()`)
	// The grid gets its full height of rows back a moment after the count.
	b.Until("all items again", `location.search === '' && document.querySelector('app-items-page .count').textContent.includes('2,000 items') &&
		window.scroller() !== undefined`, 5*time.Second)

	// A new state keeps the place, the focus and the widths.
	b.Eval(`window.scroller().scrollTop = 600`)
	b.Until("the rows there", `document.querySelector('app-items-page [data-item="'+`+"`"+repo+"#1980`"+`+'"]') !== null`, 5*time.Second)
	title := `document.querySelector('app-items-page .ag-header-cell[col-id="title"]')`
	b.Eval(`window.widened = ` + title + `.getBoundingClientRect().width + 20;
		document.querySelector('app-items-page button[data-sort="title"]')
			.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', altKey: true, bubbles: true }))`)
	wide := `Math.abs(` + title + `.getBoundingClientRect().width - window.widened) < 1`
	b.Until("the wider column", wide, 5*time.Second)
	row := `document.querySelector('app-items-page [data-item="` + repo + `#1980"]').closest('.ag-row')`
	b.Eval(row + `.querySelector('a.title').focus({ preventScroll: true }); window.focused = document.activeElement`)
	changed := store.ItemRef{Repo: repo, Number: 1980}
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		if err := e.store.PutItem(ctx, tx, store.Item{
			Ref: changed, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: "review",
		}); err != nil {
			return err
		}
		// The app reads the state anew for this event; the row alone tells it nothing.
		_, _, err := e.store.AppendEventTx(ctx, tx, store.NewEvent{
			Source: store.SourceDispatcher, Key: "review:" + changed.String(), Type: "item.step_changed",
			Item: &changed, Payload: json.RawMessage(`{"to":"review"}`),
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.Until("the new step", row+`.querySelector('[col-id="step"]').textContent.trim() === 'review'`, 15*time.Second)
	b.Expect("the place stays", `window.scroller().scrollTop === 600`)
	b.Expect("the focus stays", `document.activeElement === window.focused`)
	b.Expect("the width stays", wide)

	// Before the page of an item opens: it draws the diagram, whose library sets
	// style attributes the policy refuses (docs/research-log/2026-12-25-the-policy-refuses-style-attributes-of-the-graph-library.md).
	b.NoPolicyViolation()

	// By the keyboard: the link of the row opens the item; by click: the row does.
	for _, kind := range []string{"keyDown", "keyUp"} {
		b.Call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": "Enter", "windowsVirtualKeyCode": 13, "text": "\r"})
	}
	b.Until("the item by the keyboard", `location.pathname === '/items/`+repo+`/1980'`, 5*time.Second)
	b.Eval(`history.back()`)
	b.Until("the grid again", `document.querySelector('app-items-page [data-item]') !== null`, 10*time.Second)
	b.Eval(`document.querySelector('app-items-page .ag-row [col-id="repo"]').click()`)
	b.Until("the item by a click on its row", `location.pathname.startsWith('/items/`+repo+`/')`, 5*time.Second)
	b.Eval(`history.back()`)
	b.Until("the grid once more", `document.querySelector('app-items-page [data-item]') !== null`, 10*time.Second)

	// A new document has no refusals of the diagram. They are told late, some only
	// after the way back, so the path does not tell them from those of the list.
	b.Eval(`window.before = true`)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/items"})
	b.Until("the grid anew", `window.before === undefined && document.querySelector('app-items-page [data-item]') !== null`, 30*time.Second)
	b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	// The frame moves for a moment after the window got narrow.
	b.Until("no sideways scrolling at 400 px", `document.querySelector('app-items-page .headings') !== null &&
		document.querySelector('app-items-page [col-id="item"] [data-item]') !== null &&
		document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-items-page *')]
			.every((n) => !['auto', 'scroll'].includes(getComputedStyle(n).overflowX) || n.scrollWidth <= n.clientWidth) &&
		[...document.querySelectorAll('app-items-page .headings, app-items-page .headings *, app-items-page .ag-row, app-items-page .ag-row *')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`, 5*time.Second)
	b.Screenshot("items-narrow.png")
	// Every filter opens below its heading, without scrolling sideways.
	fits := `document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-items-page .panel, app-items-page .panel *')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`
	columns, err := b.Evaluate(`[...document.querySelectorAll('app-items-page .headings [data-filter]')].map((n) => n.dataset.filter).join()`)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(columns.(string), ","); len(got) != 9 {
		t.Fatalf("filters above the grid: %v", got)
	}
	for _, column := range strings.Split(columns.(string), ",") {
		button := `document.querySelector('app-items-page .headings [data-filter="` + column + `"]')`
		b.Eval(button + `.click()`)
		b.Until("the filter of "+column, `document.querySelector('app-items-page .panel input') !== null && `+fits, 5*time.Second)
		if column == "number" {
			b.Expect("the filter below the heading has the theme of the grid",
				`getComputedStyle(document.querySelector('app-items-page .panel .ag-input-wrapper input')).borderTopStyle === 'solid'`)
			for _, theme := range []string{"light", "dark"} {
				b.Eval(fmt.Sprintf(`document.documentElement.classList.toggle('app-dark', %t);
					%s.scrollIntoView()`, theme == "dark", button))
				time.Sleep(500 * time.Millisecond) // the controls change their colors over a moment
				b.Screenshot("items-filter-narrow-" + theme + ".png")
			}
			b.Eval(`document.documentElement.classList.remove('app-dark')`)
		}
		b.Eval(button + `.click()`)
		b.Until("the filter of "+column+" closed", `document.querySelector('app-items-page .panel') === null`, 5*time.Second)
	}
	b.NoPolicyViolation()
}

// The dashboard with figures of the last days: its charts, its table and its
// filters, at 1440 and 400 px, light and dark, under the content security
// policy of the web listener.
func TestTheDashboardInABrowser(t *testing.T) {
	t.Parallel()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)
	e, app, _ := newBrowserApp(t, nil)
	// The browser asks for its own last days, so the events are of those.
	at := func(when time.Time) {
		e.clock.mu.Lock()
		defer e.clock.mu.Unlock()
		e.clock.now = when
	}
	now := time.Now()
	at(now.Add(-6 * 24 * time.Hour))
	worker := e.worker("owner", "mac", 2, repo, otherRepo)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}
	item := func(ref store.ItemRef, step string) {
		t.Helper()
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			return e.store.PutItem(ctx, tx, store.Item{
				Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: latestDefault, Step: step,
			})
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Each of the past days one item is merged and one session has a cost.
	usd := 1.25
	for day := 6; day >= 1; day-- {
		at(now.Add(-time.Duration(day) * 24 * time.Hour))
		ref := store.ItemRef{Repo: repo, Number: day}
		if day%3 == 0 {
			ref.Repo = otherRepo
		}
		item(ref, flow.StepMerged)
		e.mergedItem(ref)
		ref.Number += 100
		item(ref, "implement")
		if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			_, err := e.store.EnqueueJob(ctx, tx, store.JobSpec{User: "owner", Item: ref, Session: protocol.Session{
				Role: flow.RoleImplement, Prompt: "p", Ref: "main", Base: "main", Tier: "standard", Harness: "claude",
				ResultSchema: protocol.ResultVerdict,
			}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		job := e.pull(worker, 2)
		if job == nil {
			t.Fatal("no job")
		}
		e.clock.Advance(time.Minute)
		if status, out := e.post(protocol.PathResult, worker, protocol.ResultRequest{
			Header: header, Lease: protocol.Lease{LeaseID: job.LeaseID, FencingToken: job.FencingToken},
			Outcome: protocol.OutcomeFailed, Summary: "stopped", Usage: &protocol.Usage{CostUSD: &usd},
		}); status != http.StatusOK {
			t.Fatalf("result: %d %s", status, out)
		}
	}
	at(now)

	b := browsertest.Start(t, chrome)
	b.WatchPolicy()
	width := func(px int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": px, "height": 900, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	// The whole page in one picture: the page scrolls inside its frame.
	picture := func(name string, px int) {
		t.Helper()
		height, err := b.Evaluate(`document.querySelector('app-dashboard-page').getBoundingClientRect().height + 200`)
		if err != nil {
			t.Fatal(err)
		}
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": px, "height": int(height.(float64)), "deviceScaleFactor": 1, "mobile": false,
		})
		b.Until("redrawn", `true`, time.Second)
		time.Sleep(300 * time.Millisecond)
		b.Screenshot(name)
		width(px)
	}
	// Every canvas has something drawn on it.
	drawn := `document.querySelectorAll('app-trend-chart canvas').length === 4
		&& [...document.querySelectorAll('app-trend-chart canvas')].every((c) => c.width > 0
			&& c.getContext('2d').getImageData(0, 0, c.width, c.height).data.some((v) => v !== 0))`
	// Nothing reaches beyond the page, but what scrolls inside a table of values.
	fits := `document.documentElement.scrollWidth <= 400
		&& [...document.querySelectorAll('.layout-main, app-repo-table .ag-root-wrapper, app-trend-chart .values')]
			.every((n) => n.scrollWidth <= n.clientWidth)
		&& [...document.querySelectorAll('app-dashboard-page *:not(.read)')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`

	width(1440)
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/dashboard"})
	b.Until("the charts", drawn, 30*time.Second)
	// The sections of the report are read apart from the other figures.
	b.Until("quality and disturbances", `document.querySelectorAll('app-figure-section').length === 2`, 30*time.Second)
	// Above everything else stands the status, with its judgment and what runs.
	b.Expect("the status is first", `(() => {
		const status = document.querySelector('app-dashboard-page > hx-page-header + app-status-section');
		return status !== null && status.querySelector('[role="status"] hx-tag') !== null
			&& status.querySelector('.now').textContent.includes('slots are free');
	})()`)
	b.Expect("the figures", `document.querySelectorAll('app-dashboard-page hx-stat-card:not(app-figure-section *)').length === 6
		&& document.querySelectorAll('app-figure-section hx-stat-card').length >= 13
		&& document.querySelectorAll('app-repo-table .ag-row').length === 2`)
	picture("dashboard.png", 1440)
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	picture("dashboard-other-theme.png", 1440)

	width(400)
	b.Eval(`document.querySelectorAll('app-trend-chart details').forEach((d) => (d.open = true))`)
	b.Until("nothing sideways at 400 px", fits, 10*time.Second)
	b.Eval(`document.querySelectorAll('app-trend-chart details').forEach((d) => (d.open = false))`)
	picture("dashboard-narrow-other-theme.png", 400)
	b.Eval(`document.querySelector('hx-dark-mode-action button').click()`)
	picture("dashboard-narrow.png", 400)

	b.NoPolicyViolation()

	// Period and repository are in the address, and a reload shows the same.
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/dashboard?days=30&repo=" + otherRepo})
	b.Until("the address", `document.querySelector('#days')?.textContent.trim() === 'Last 30 days'
		&& document.querySelector('#repo').textContent.trim() === '`+otherRepo+`'
		&& document.querySelectorAll('app-repo-table .ag-row').length === 1`, 30*time.Second)
	b.Until("the charts of one repository", drawn, 10*time.Second)
	b.Expect("nothing sideways of one repository", fits)

	b.NoPolicyViolation()
}

// newBrowserIssuer serves what the app needs of an identity provider. Its
// access tokens are those of signer at the time of now.
func newBrowserIssuer(t *testing.T, signer *webauthtest.Issuer, sub string, role func() string,
	now func() time.Time) *httptest.Server {
	t.Helper()
	var ts *httptest.Server
	var nonce string
	ts = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			writeJSON(w, http.StatusOK, map[string]string{
				"issuer": ts.URL, "authorization_endpoint": ts.URL + "/auth", "token_endpoint": ts.URL + "/token",
				"jwks_uri": ts.URL + "/certs", "end_session_endpoint": ts.URL + "/logout",
			})
		case "/certs":
			writeJSON(w, http.StatusOK, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
				{Key: &signer.Key.PublicKey, KeyID: signer.KeyID, Algorithm: "RS256", Use: "sig"},
			}})
		case "/auth":
			q := r.URL.Query()
			nonce = q.Get("nonce")
			http.Redirect(w, r, q.Get("redirect_uri")+"?code=the-code&state="+q.Get("state"), http.StatusFound)
		case "/token":
			// The browser goes by its own clock, the verifier by that of the server.
			id := signer.Claims(sub, time.Now())
			id["iss"], id["aud"], id["nonce"], id["name"] = ts.URL, "app", nonce, "Alice Doe"
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token":  signer.Token(sub, now(), map[string]any{"iss": ts.URL, "roles": strings.Fields(role())}),
				"id_token":      signer.Sign(jose.RS256, signer.Key, signer.KeyID, id),
				"refresh_token": "refresh", "token_type": "Bearer", "expires_in": 300,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

// The frame under the content security policy of the web listener: a
// navigation that was collapsed before the update to helix-app stays
// collapsed, and the menu of a narrow window opens and leads to a page.
func TestTheFrameInABrowser(t *testing.T) {
	t.Parallel()
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := browsertest.Chrome(t)
	e, app, _ := newBrowserApp(t, nil)
	e.worker("owner", "mac", 1, repo, otherRepo)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}

	b := browsertest.Start(t, chrome)
	b.WatchPolicy()
	width := func(px int) {
		b.Call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": px, "height": 900, "deviceScaleFactor": 1, "mobile": false,
		})
	}
	open := func(collapsed bool) {
		t.Helper()
		b.Call("Page.navigate", map[string]any{"url": app.URL + "/"})
		b.Until("a new page", `window.old === undefined && document.querySelector('hx-nav-rail aside') !== null`, 30*time.Second)
		b.Expect("the navigation as it was left", fmt.Sprintf(
			`document.querySelector('hx-nav-rail aside').classList.contains('helix-nav-rail-collapsed') === %t`, collapsed))
		b.Eval(`window.old = true`)
	}
	toggle := `document.querySelector('.helix-nav-rail-collapse-button').click()`

	width(1440)
	open(false)
	// What helix-shell wrote, and nothing of helix-app yet.
	b.Eval(`localStorage.clear(); localStorage.setItem('helix.nav-rail.collapsed', 'true')`)
	open(true)
	b.Until("the old value is taken over", `localStorage.getItem('helix.nav-rail.collapsed') === null`, 5*time.Second)
	open(true)
	b.Eval(toggle)
	b.Until("the open navigation", `!document.querySelector('.helix-nav-rail-collapsed')`, 5*time.Second)
	open(false)
	// The dark mode button of Helix.
	b.Eval(`window.wasDark = document.documentElement.classList.contains('app-dark');
		document.querySelector('hx-dark-mode-action button').click()`)
	b.Until("the other theme", `document.documentElement.classList.contains('app-dark') !== window.wasDark`, 5*time.Second)
	b.NoPolicyViolation()

	width(400)
	open(false)
	b.Eval(`document.querySelector('.layout-menu-button').click()`)
	b.Until("the menu", `document.querySelector('.layout-mobile-active') !== null`, 5*time.Second)
	b.Eval(`document.querySelector('hx-nav-rail a[href="/board"]').click()`)
	b.Until("the board without the menu", `location.pathname === '/board'
		&& document.querySelector('.layout-mobile-active') === null`, 5*time.Second)
	b.Expect("no sideways scrolling at 400 px", `document.documentElement.scrollWidth <= 400`)

	// The search in the drawer, and a breadcrumb that does not fit.
	b.Eval(`document.querySelector('.layout-menu-button').click()`)
	b.Until("the search in the drawer", `document.querySelector('.layout-mobile-active hx-nav-rail aside > .search') !== null`, 5*time.Second)
	b.Eval(`document.querySelector('hx-nav-rail .search').click()`)
	b.Until("the palette without the drawer", `document.querySelector('[role="dialog"][aria-label="Search"]') !== null
		&& document.querySelector('.layout-mobile-active') === null`, 5*time.Second)
	long := "a-flow-with-a-name-that-is-far-too-long-for-the-top-bar-of-a-narrow-window"
	b.Call("Page.navigate", map[string]any{"url": app.URL + "/flows/" + long})
	b.Until("the shortened breadcrumb", fmt.Sprintf(`window.old === undefined && (() => {
		const name = document.querySelector('hx-topbar [aria-current="page"] span');
		return !!name && name.textContent.trim() === %q && name.scrollWidth > name.clientWidth
			&& name.getBoundingClientRect().right <= 400;
	})()`, long), 30*time.Second)
	b.Expect("no sideways scrolling with it", `document.documentElement.scrollWidth <= 400`)
	b.NoPolicyViolation()
}
