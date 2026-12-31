// Package browsertest drives a headless Chrome in the end-to-end tests of the
// web app.
package browsertest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Find returns the Chrome to drive, PARTITION_CHROME or one on the PATH, and ""
// without one.
func Find() string {
	chrome := os.Getenv("PARTITION_CHROME")
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if chrome == "" {
			chrome, _ = exec.LookPath(name)
		}
	}
	return chrome
}

// Chrome is Find, and skips the test without a Chrome.
func Chrome(t *testing.T) string {
	t.Helper()
	chrome := Find()
	if chrome == "" {
		t.Skip("no Chrome on the PATH")
	}
	return chrome
}

// Browser is one tab of a headless Chrome, driven by the DevTools protocol over
// a pipe: no library and no port.
type Browser struct {
	t       *testing.T
	in      *os.File
	out     *bufio.Reader
	id      int
	session string
	// open are the requests of the page without an end, by their id.
	open map[string]request
	// failed names the last requests that ended with an error of Chrome or
	// were answered with one of HTTP, and why.
	failed []string
}

// request is a request the page sent.
type request struct {
	what     string
	at       time.Time
	answered bool
}

// networkEvent is what the events of the domain Network have in common.
type networkEvent struct {
	RequestID string `json:"requestId"`
	Type      string `json:"type"`
	Request   struct {
		Method string `json:"method"`
		URL    string `json:"url"`
	} `json:"request"`
	ErrorText string `json:"errorText"`
	Response  struct {
		Status int `json:"status"`
	} `json:"response"`
}

// stamp is how the time of a request is written.
const stamp = "15:04:05.000"

// address is the URL without what may hold a secret: the query (that of a
// sign-in has its code), the fragment and a user with a password.
func address(raw string) string {
	raw, _, _ = strings.Cut(raw, "?")
	raw, _, _ = strings.Cut(raw, "#")
	if u, err := url.Parse(raw); err == nil && u.User != nil {
		u.User = nil
		return u.String()
	}
	return raw
}

// fail keeps a failed request, the last 20 of them.
func (b *Browser) fail(what, why string) {
	b.failed = append(b.failed, time.Now().UTC().Format(stamp)+" "+what+": "+why)
	b.failed = b.failed[max(0, len(b.failed)-20):]
}

// follow keeps the open requests from the events that come between the answers.
func (b *Browser) follow(method string, params json.RawMessage) {
	if !strings.HasPrefix(method, "Network.") {
		return
	}
	var event networkEvent
	if json.Unmarshal(params, &event) != nil {
		return
	}
	if b.open == nil {
		b.open = map[string]request{}
	}
	switch method {
	case "Network.requestWillBeSent":
		// Chrome does not end the requests of a page that is left.
		if event.Type == "Document" {
			clear(b.open)
		}
		b.open[event.RequestID] = request{what: event.Request.Method + " " + address(event.Request.URL), at: time.Now()}
	case "Network.responseReceived":
		if r, ok := b.open[event.RequestID]; ok {
			r.answered = true
			b.open[event.RequestID] = r
			if event.Response.Status >= 400 {
				b.fail(r.what, fmt.Sprintf("HTTP %d", event.Response.Status))
			}
		}
	case "Network.loadingFailed":
		b.fail(b.open[event.RequestID].what, event.ErrorText)
		delete(b.open, event.RequestID)
	case "Network.loadingFinished":
		delete(b.open, event.RequestID)
	}
}

// Requests names the requests without an end, the oldest first, and the last
// ones that failed, each with its time in UTC.
func (b *Browser) Requests() string {
	open := slices.SortedFunc(maps.Values(b.open), func(x, y request) int { return x.at.Compare(y.at) })
	lines := []string{fmt.Sprintf("%d requests without an end", len(open))}
	for _, r := range open {
		state := "no answer"
		if r.answered {
			state = "answered, still open"
		}
		lines = append(lines, fmt.Sprintf("%s %s: %s for %s", r.at.UTC().Format(stamp), r.what, state, time.Since(r.at).Round(time.Millisecond)))
	}
	lines = append(lines, fmt.Sprintf("%d failed requests", len(b.failed)))
	return strings.Join(append(lines, b.failed...), "\n")
}

// Start starts the Chrome of the path and closes it when the test ends, or
// after 15 minutes: beside other tests the longest one takes more than five on a
// runner of CI.
func Start(t *testing.T, chrome string) *Browser {
	t.Helper()
	return StartFor(t, chrome, 15*time.Minute)
}

// StartFor is Start with a limit of its own.
func StartFor(t *testing.T, chrome string, limit time.Duration) *Browser {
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
	ctx, cancel := context.WithTimeout(context.Background(), limit)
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
	b := &Browser{t: t, in: in, out: bufio.NewReader(out)}
	var target struct {
		TargetID string `json:"targetId"`
	}
	b.decode(b.Call("Target.createTarget", map[string]any{"url": "about:blank"}), &target)
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	b.decode(b.Call("Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}), &attached)
	b.session = attached.SessionID
	b.Call("Network.enable", map[string]any{})
	return b
}

func (b *Browser) decode(data []byte, v any) {
	b.t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		b.t.Fatalf("%v: %s", err, data)
	}
}

// Call sends one command and returns its result; events are skipped. An error
// that Chrome answers fails the test.
func (b *Browser) Call(method string, params map[string]any) json.RawMessage {
	b.t.Helper()
	result, err := b.call(method, params)
	if err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	return result
}

// call is Call with the error of Chrome returned.
func (b *Browser) call(method string, params map[string]any) (json.RawMessage, error) {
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
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		b.decode(bytes.TrimRight(data, "\x00"), &answer)
		if answer.ID != b.id {
			b.follow(answer.Method, answer.Params)
			continue
		}
		if answer.Error != nil {
			return nil, errors.New(string(answer.Error))
		}
		return answer.Result, nil
	}
}

// Evaluate runs the script in the page and returns its value. The error is an
// exception of the script, or Chrome refusing to run it, as it does while the
// page is being replaced.
func (b *Browser) Evaluate(script string) (any, error) {
	b.t.Helper()
	return b.evaluate(script, false)
}

func (b *Browser) evaluate(script string, await bool) (any, error) {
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
	answer, err := b.call("Runtime.evaluate", map[string]any{
		"expression": script, "returnByValue": true, "awaitPromise": await,
	})
	if err != nil {
		return nil, err
	}
	b.decode(answer, &result)
	if result.Exception != nil {
		return nil, errors.New(result.Exception.Exception.Description)
	}
	return result.Result.Value, nil
}

// Eval runs the script; an error fails the test.
func (b *Browser) Eval(script string) {
	b.t.Helper()
	if _, err := b.Evaluate(script); err != nil {
		b.t.Fatalf("%s: %v", script, err)
	}
}

// Do is Eval for a script that holds a secret: a failure names what was done
// and not the script.
func (b *Browser) Do(what, script string) {
	b.t.Helper()
	if _, err := b.Evaluate(script); err != nil {
		b.t.Fatalf("%s: %v", what, err)
	}
}

// Page is the address of the page, without what may hold a secret, and the
// start of its text.
func (b *Browser) Page() any {
	b.t.Helper()
	page, _ := b.Evaluate(`location.href.split(/[?#]/)[0] + '\n' + document.body.innerText.slice(0, 2000)`)
	return page
}

// Until waits for the script to be true, two frames of the page after it.
func (b *Browser) Until(what, script string, within time.Duration) {
	b.t.Helper()
	deadline := time.Now().Add(within)
	for {
		value, err := b.Evaluate(script)
		if err == nil && value == true {
			return
		}
		if time.Now().After(deadline) {
			page := b.Page()
			// The cause last: a reader of the end of the output sees it.
			b.t.Fatalf("%s\n%v\n%s: not after %s (%v)", b.Requests(), page, what, within, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Expect reports an error unless the script is true.
func (b *Browser) Expect(what, script string) {
	b.t.Helper()
	if value, err := b.Evaluate(script); err != nil || value != true {
		b.t.Errorf("%s: %v %v", what, value, err)
	}
}

// WatchPolicy records what the content security policy refuses on every page
// loaded from now on.
func (b *Browser) WatchPolicy() {
	b.t.Helper()
	b.Call("Page.enable", map[string]any{})
	b.Call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		window.refused = [];
		addEventListener('securitypolicyviolation', (e) =>
			window.refused.push(e.violatedDirective + ' ' + e.blockedURI + ' ' + e.sourceFile + ' on ' + location.pathname));`})
}

// NoPolicyViolation reports what the policy refused on the page as it is now,
// and fails too when a refusal would not be seen.
func (b *Browser) NoPolicyViolation() {
	b.t.Helper()
	refused, err := b.Evaluate(`window.refused.join('\n')`)
	if err != nil || refused != "" {
		b.t.Errorf("refused by the content security policy: %v %v", refused, err)
	}
	b.Eval(`document.body.appendChild(document.createElement('i')).setAttribute('style', 'color: red')`)
	b.Until("a refusal is seen", `window.refused.length > 0`, 5*time.Second)
}

// Capture returns a picture of what the viewport shows, as PNG.
func (b *Browser) Capture() []byte {
	b.t.Helper()
	var shot struct {
		Data string `json:"data"`
	}
	b.decode(b.Call("Page.captureScreenshot", map[string]any{}), &shot)
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		b.t.Fatal(err)
	}
	return data
}

// Screenshot writes a picture of the page to PARTITION_SCREENSHOTS, if set.
func (b *Browser) Screenshot(name string) {
	b.t.Helper()
	dir := os.Getenv("PARTITION_SCREENSHOTS")
	if dir == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), b.Capture(), 0o600); err != nil {
		b.t.Fatal(err)
	}
}
