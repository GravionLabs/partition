// The end-to-end run of the web app: a headless Chrome signs in at an issuer of
// the test and reads the control room of a dispatcher with a store. It needs
// Postgres, a binary with the app (npm run build in web/) and Chrome, and is
// skipped without one of them. PARTITION_CHROME names another Chrome;
// PARTITION_SCREENSHOTS a directory for pictures of the page.

package dispatcher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/store"
	"github.com/GravionLabs/partition/internal/web"
	"github.com/GravionLabs/partition/internal/webauth"
	"github.com/GravionLabs/partition/internal/webauth/webauthtest"
	"github.com/go-jose/go-jose/v4"
)

func TestTheControlRoomInABrowser(t *testing.T) {
	if !web.Built() {
		t.Skip("the binary holds no web app: npm run build in web/")
	}
	chrome := os.Getenv("PARTITION_CHROME")
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if chrome == "" {
			chrome, _ = exec.LookPath(name)
		}
	}
	if chrome == "" {
		t.Skip("no Chrome on the PATH")
	}

	// An issuer that signs in whoever asks: the authorization code flow without
	// a form.
	signer := webauthtest.New(t)
	var clock *fakeClock
	idp := newBrowserIssuer(t, signer, "account-1", func() time.Time { return clock.Now() })
	verifier, err := webauth.New(webauth.Options{
		Issuer: idp.URL, Audience: webauthtest.Audience, KeysURL: signer.KeysURL, Roots: signer.Roots(),
		RolesClaim: "roles", AdminRole: "boss", OperatorRole: "hand",
		Now: func() time.Time { return clock.Now() },
	})
	if err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, Options{
		RepoUsers: map[string]string{repo: "owner", otherRepo: "owner"},
		Web:       &WebOptions{Verifier: verifier, Issuer: idp.URL, IssuerOrigin: idp.URL, ClientID: "app"},
	})
	clock = e.clock
	ctx, cancel := context.WithCancel(e.ctx)
	t.Cleanup(cancel)
	go e.server.RunStream(ctx)
	app := httptest.NewTLSServer(e.server.WebHandler())
	t.Cleanup(app.Close)

	worker := e.worker("owner", "mac", 2, repo, otherRepo)
	if err := e.store.LinkAccount(e.ctx, "owner", "account-1"); err != nil {
		t.Fatal(err)
	}
	// 199 items wait, the last one in another repository; one needs a person,
	// with markup in its title and in its reason.
	put := func(ref store.ItemRef, step, title, reason string) {
		err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
			if err := e.store.PutItem(ctx, tx, store.Item{
				Ref: ref, Owner: "owner", FlowName: "default", FlowVersion: 1, Step: step,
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

	b := startBrowser(t, chrome)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.call("Page.navigate", map[string]any{"url": app.URL + "/"})
	b.until("the lists", `document.querySelectorAll('app-rows a:not(.poimen)').length === 199`, 30*time.Second)
	b.screenshot("control-room-narrow.png")

	b.expect("markup of others is text", `(() => {
		const room = document.querySelector('app-control-room');
		return room.textContent.includes('Title <img src=x>') && room.textContent.includes('Checks are <b>red</b>.')
			&& !room.querySelector('img, b');
	})()`)
	b.expect("no sideways scrolling at 400 px", `document.documentElement.scrollWidth <= 400 &&
		[...document.querySelectorAll('app-control-room, app-control-room *:not(.read)')]
			.every((n) => n.getBoundingClientRect().right <= 400.5)`)

	// Tab reaches the heading that closes the list, then a row.
	tab := func() {
		b.call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
	}
	b.eval(`document.querySelector('select').focus()`)
	tab()
	b.expect("the keyboard reaches the heading", `document.activeElement === document.querySelector('#needs button')`)
	tab()
	b.expect("the keyboard reaches the first row", `document.activeElement.dataset.key === '`+repo+`#1'`)
	tab()
	b.expect("the keyboard reaches the link to poimen", `document.activeElement.getAttribute('href') === 'poimen://task?repo=`+repo+`&issue=1'`)

	// A person reads far down; then a worker takes a job.
	b.eval(`(() => {
		const row = document.querySelector('[data-key="` + repo + `#150"]');
		row.scrollIntoView({ block: 'center' });
		row.focus({ preventScroll: true });
		window.top150 = row.getBoundingClientRect().top;
	})()`)
	if job := e.pull(worker, 2); job == nil {
		t.Fatal("no job to take")
	}
	b.until("the event without a reload", `document.querySelector('section[aria-labelledby="running"] [data-key="`+repo+`#2"]') !== null`, 5*time.Second)
	b.expect("the focus stays", `document.activeElement.dataset.key === '`+repo+`#150'`)
	b.expect("what is read stays in place",
		`Math.abs(document.activeElement.getBoundingClientRect().top - window.top150) <= 2`)

	// The filter is in the address.
	b.eval(`(() => {
		const select = document.querySelector('select');
		select.value = '` + otherRepo + `';
		select.dispatchEvent(new Event('change'));
	})()`)
	b.until("the filter", `new URL(location.href).searchParams.get('repo') === '`+otherRepo+`'
		&& document.querySelectorAll('app-rows a:not(.poimen)').length === 0`, 5*time.Second)

	b.eval(`(() => {
		const select = document.querySelector('select');
		select.value = '';
		select.dispatchEvent(new Event('change'));
	})()`)
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.until("the lists again", `document.querySelectorAll('app-rows a:not(.poimen)').length === 199`, 5*time.Second)
	// The workers stay in view at the end of the lists.
	b.eval(`(() => { const main = document.querySelector('.layout-main'); main.scrollTop = main.scrollHeight; })()`)
	b.expect("the workers stay in view", `(() => {
		const main = document.querySelector('.layout-main');
		const box = document.querySelector('app-control-room aside').getBoundingClientRect();
		const page = main.getBoundingClientRect();
		return main.scrollTop > 1000 && box.top >= page.top && box.bottom <= page.bottom;
	})()`)
	b.screenshot("control-room-end.png")
	b.eval(`document.querySelector('#waiting button').click()`)
	b.until("the closed list", `document.querySelector('#waiting-list').getBoundingClientRect().height === 0`, 5*time.Second)
	b.screenshot("control-room-closed.png")
	b.eval(`document.querySelector('#waiting button').click()`)
	b.eval(`document.querySelector('app-control-room h2').scrollIntoView({ block: 'center' })`)
	b.screenshot("control-room.png")
	b.eval(`document.querySelector('[aria-label="Dark mode"]').click()`)
	b.screenshot("control-room-dark.png")

	// The board and the workers, narrow: many columns scroll inside the board.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	for path, ready := range map[string]string{
		"/board":   `document.querySelectorAll('app-board a').length === 200`,
		"/workers": `document.querySelectorAll('app-workers-page li').length === 1`,
	} {
		b.call("Page.navigate", map[string]any{"url": app.URL + path})
		b.until(path, ready, 30*time.Second)
		b.expect("no sideways scrolling of "+path+" at 400 px", `document.documentElement.scrollWidth <= 400`)
		b.eval(`document.querySelector('select').focus()`)
		b.call("Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.call("Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "Tab", "code": "Tab", "windowsVirtualKeyCode": 9})
		b.expect("the keyboard goes on into "+path, `!['SELECT', 'BODY'].includes(document.activeElement.tagName)`)
		b.screenshot(path[1:] + "-narrow.png")
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
		})
		b.screenshot(path[1:] + ".png")
		b.call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
		})
	}

	// With one card the columns still reach the end of the page, without scrolling it.
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 1280, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.call("Page.navigate", map[string]any{"url": app.URL + "/board?repo=" + otherRepo})
	b.until("the board of one card", `document.querySelectorAll('app-board a').length === 1`, 30*time.Second)
	b.expect("the columns are as high as the page", `(() => {
		const main = document.querySelector('.layout-main');
		const gap = main.getBoundingClientRect().bottom - document.querySelector('app-board section').getBoundingClientRect().bottom;
		return gap >= 0 && gap < 40 && main.scrollHeight <= main.clientHeight;
	})()`)
	b.screenshot("board-one-card.png")

	// The address of an item opens it, also after a reload that signs in anew.
	b.call("Page.navigate", map[string]any{"url": app.URL + "/items/" + repo + "/1"})
	b.until("the item", `document.querySelector('app-item [data-entry]') !== null`, 30*time.Second)
	b.expect("the reason of the handover, as text", `(() => {
		const page = document.querySelector('app-item');
		return page.textContent.includes('Checks are <b>red</b>.') && !page.querySelector('img, b')
			&& location.pathname === '/items/`+repo+`/1';
	})()`)
	b.screenshot("item-handover.png")

	// An item in work is taken over from its page, narrow and dark.
	put(store.ItemRef{Repo: repo, Number: 201}, "implement", "Take me", "")
	if err := e.store.InTx(e.ctx, func(ctx context.Context, tx store.Tx) error {
		return e.store.PutItem(ctx, tx, store.Item{
			Ref: store.ItemRef{Repo: repo, Number: 201}, Owner: "owner", FlowName: "default", FlowVersion: 7, Step: "implement",
		})
	}); err != nil {
		t.Fatal(err)
	}
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 400, "height": 800, "deviceScaleFactor": 1, "mobile": false,
	})
	b.call("Page.navigate", map[string]any{"url": app.URL + "/items/" + repo + "/201"})
	button := `document.querySelector('app-hand-over button')`
	b.until("the button", button+` !== null`, 30*time.Second)
	key := func(name string, code int) {
		for _, kind := range []string{"keyDown", "keyUp"} {
			b.call("Input.dispatchKeyEvent", map[string]any{"type": kind, "key": name, "code": name, "windowsVirtualKeyCode": code})
		}
	}
	ask := func() {
		b.eval(button + `.focus()`)
		b.eval(button + `.click()`)
		b.until("the focus on Cancel", `document.activeElement.textContent.trim() === 'Cancel'`, 5*time.Second)
	}
	ask()
	b.expect("the dialog fits 400 px", `(() => {
		const box = document.querySelector('[role="dialog"]').getBoundingClientRect();
		return box.width > 200 && box.left >= 0 && box.right <= 400 && box.top >= 0 && box.bottom <= 800;
	})()`)
	b.screenshot("hand-over.png")
	key("Escape", 27)
	b.until("closed by Escape", `document.querySelector('[role="dialog"]') === null`, 5*time.Second)
	b.expect("the focus is back", `document.activeElement === `+button)
	b.eval(`document.querySelector('[aria-label="Dark mode"]').click()`)
	ask()
	b.screenshot("hand-over-other-theme.png")
	tab()
	b.expect("the keyboard reaches Hand over", `document.activeElement.textContent.trim() === 'Hand over'`)
	b.eval(`document.activeElement.click()`)
	b.until("the handover", `document.querySelector('app-item a[href^="poimen:"]') !== null && `+button+` === null`, 10*time.Second)
	b.screenshot("hand-over-done.png")
}

// newBrowserIssuer serves what the app needs of an identity provider. Its
// access tokens are those of signer at the time of now.
func newBrowserIssuer(t *testing.T, signer *webauthtest.Issuer, sub string, now func() time.Time) *httptest.Server {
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
				"access_token":  signer.Token(sub, now(), map[string]any{"iss": ts.URL, "roles": []string{"hand"}}),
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

// browser is one tab of a headless Chrome, driven by the DevTools protocol over
// a pipe: no library and no port.
type browser struct {
	t       *testing.T
	in      *os.File
	out     *bufio.Reader
	id      int
	session string
}

func startBrowser(t *testing.T, chrome string) *browser {
	t.Helper()
	commands, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out, answers, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	profile, err := os.MkdirTemp("", "partition-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	// The certificates are those of the test servers. The sandbox is not
	// available on every runner, and the pages are our own.
	cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--remote-debugging-pipe", "--no-sandbox",
		"--ignore-certificate-errors", "--no-first-run", "--disable-gpu", "--user-data-dir="+filepath.Clean(profile),
		"about:blank")
	cmd.ExtraFiles = []*os.File{commands, answers} // file descriptors 3 and 4
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = commands.Close()
	_ = answers.Close()
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = in.Close()
		_ = out.Close()
		_ = os.RemoveAll(profile)
	})
	b := &browser{t: t, in: in, out: bufio.NewReader(out)}
	var target struct {
		TargetID string `json:"targetId"`
	}
	b.decode(b.call("Target.createTarget", map[string]any{"url": "about:blank"}), &target)
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	b.decode(b.call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}), &attached)
	b.session = attached.SessionID
	return b
}

func (b *browser) decode(data []byte, v any) {
	b.t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		b.t.Fatalf("%v: %s", err, data)
	}
}

// call sends one command and returns its result; events are skipped.
func (b *browser) call(method string, params map[string]any) json.RawMessage {
	b.t.Helper()
	b.id++
	message := map[string]any{"id": b.id, "method": method, "params": params}
	if b.session != "" {
		message["sessionId"] = b.session
	}
	data, err := json.Marshal(message)
	if err != nil {
		b.t.Fatal(err)
	}
	if _, err := b.in.Write(append(data, 0)); err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	for {
		data, err := b.out.ReadBytes(0)
		if err != nil {
			b.t.Fatalf("%s: Chrome does not answer: %v", method, err)
		}
		var answer struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		b.decode(bytes.TrimRight(data, "\x00"), &answer)
		if answer.ID != b.id {
			continue
		}
		if answer.Error != nil {
			b.t.Fatalf("%s: %s", method, answer.Error)
		}
		return answer.Result
	}
}

func (b *browser) evaluate(script string) (any, error) {
	b.t.Helper()
	var result struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		Exception *struct {
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	b.decode(b.call("Runtime.evaluate", map[string]any{"expression": script, "returnByValue": true}), &result)
	if result.Exception != nil {
		return nil, errors.New(result.Exception.Exception.Description)
	}
	return result.Result.Value, nil
}

func (b *browser) eval(script string) {
	b.t.Helper()
	if _, err := b.evaluate(script); err != nil {
		b.t.Fatalf("%s: %v", script, err)
	}
}

// until waits for the script to be true, two frames of the page after it.
func (b *browser) until(what, script string, within time.Duration) {
	b.t.Helper()
	deadline := time.Now().Add(within)
	for {
		value, err := b.evaluate(script)
		if err == nil && value == true {
			return
		}
		if time.Now().After(deadline) {
			page, _ := b.evaluate(`location.href + '\n' + document.body.innerText.slice(0, 2000)`)
			b.t.Fatalf("%s: not after %s (%v)\n%v", what, within, err, page)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (b *browser) expect(what, script string) {
	b.t.Helper()
	if value, err := b.evaluate(script); err != nil || value != true {
		b.t.Errorf("%s: %v %v", what, value, err)
	}
}

func (b *browser) screenshot(name string) {
	b.t.Helper()
	dir := os.Getenv("PARTITION_SCREENSHOTS")
	if dir == "" {
		return
	}
	var shot struct {
		Data string `json:"data"`
	}
	b.decode(b.call("Page.captureScreenshot", map[string]any{}), &shot)
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, name), data, 0o600)
	}
	if err != nil {
		b.t.Fatal(err)
	}
}
