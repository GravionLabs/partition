package browsertest

import (
	"bufio"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"
)

// replaced is what Chrome answers a script that meets a page being replaced.
const replaced = `"error":{"code":-32000,"message":"Inspected target navigated or closed"}`

// answering is a browser whose Chrome gives these answers in turn.
func answering(t *testing.T, answers ...string) *Browser {
	t.Helper()
	commands, in, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = commands.Close()
		_ = in.Close()
	})
	return &Browser{t: t, in: in, out: bufio.NewReader(strings.NewReader(strings.Join(answers, "\x00") + "\x00"))}
}

func TestUntilAsksAgainWhileThePageIsReplaced(t *testing.T) {
	b := answering(t,
		`{"id":1,`+replaced+`}`,
		`{"id":2,"result":{"result":{"value":true}}}`)
	b.Until("the new page", `true`, time.Second)
	if b.id != 2 {
		t.Errorf("asked %d times, want 2", b.id)
	}
}

func TestEvaluateNamesWhyChromeDidNotRunTheScript(t *testing.T) {
	b := answering(t, `{"id":1,`+replaced+`}`)
	value, err := b.Evaluate(`true`)
	if err == nil || !strings.Contains(err.Error(), "navigated or closed") || value != nil {
		t.Errorf("got %v %v", value, err)
	}
}

func TestABrowserKnowsTheRequestsWithoutAnEnd(t *testing.T) {
	event := func(method, id string) string {
		return `{"method":"Network.` + method + `","params":{"requestId":"` + id + `","request":{"method":"GET","url":"https://app/` + id + `?code=secret"},"errorText":"net::ERR_NETWORK_CHANGED"}}`
	}
	b := answering(t,
		event("requestWillBeSent", "before"),
		`{"method":"Network.requestWillBeSent","params":{"requestId":"page","type":"Document","request":{"method":"GET","url":"https://app/"}}}`,
		event("loadingFinished", "page"),
		event("requestWillBeSent", "done"), event("requestWillBeSent", "stream"), event("requestWillBeSent", "lost"),
		event("requestWillBeSent", "failed"), event("responseReceived", "stream"), event("responseReceived", "done"),
		event("loadingFinished", "done"), event("loadingFailed", "failed"),
		`{"id":1,"result":{"result":{"value":true}}}`)
	b.Until("the page", `true`, time.Second)
	got := b.Requests()
	if !strings.HasPrefix(got, "2 requests without an end") || !strings.Contains(got, "GET https://app/stream: answered, still open") ||
		!strings.Contains(got, "GET https://app/lost: no answer for") ||
		!strings.Contains(got, "1 failed requests\n") || !strings.Contains(got, " GET https://app/failed: net::ERR_NETWORK_CHANGED") || strings.Contains(got, "secret") {
		t.Errorf("got %s", got)
	}
}

func TestRequestsNameTimeAndHTTPErrorAndNoSecret(t *testing.T) {
	sent := func(id, url string) string {
		return `{"method":"Network.requestWillBeSent","params":{"requestId":"` + id + `","request":{"method":"GET","url":"` + url + `"}}}`
	}
	b := answering(t,
		sent("bad", "https://user:hunter2@app/bad#access_token=hunter3"), sent("open", "https://app/open?code=hunter4"),
		`{"method":"Network.responseReceived","params":{"requestId":"bad","response":{"status":502}}}`,
		`{"method":"Network.loadingFinished","params":{"requestId":"bad"}}`,
		`{"id":1,"result":{"result":{"value":true}}}`)
	b.Until("the page", `true`, time.Second)
	got := b.Requests()
	for _, want := range []string{`\n\d\d:\d\d:\d\d\.\d{3} GET https://app/open: no answer for `, `\n\d\d:\d\d:\d\d\.\d{3} GET https://app/bad: HTTP 502`} {
		if !regexp.MustCompile(want).MatchString(got) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if strings.Contains(got, "hunter") {
		t.Errorf("a secret: %s", got)
	}
}

// A script that fails is not printed by Do, nor the query of the page by a wait
// that fails, whose cause is at the end.
func TestAFailureHoldsNoSecretAndEndsWithItsCause(t *testing.T) {
	if how := os.Getenv("BROWSERTEST_FAILS"); how != "" {
		if how == "do" {
			answering(t, `{"id":1,`+replaced+`}`).Do("the sign-in", `'hunter2'`)
			return
		}
		b := Start(t, Chrome(t))
		b.Call("Page.navigate", map[string]any{"url": "data:text/html,<body>here</body><!--?code=hunter2-->"})
		b.Until("the page", `document.readyState === 'complete' && document.body.innerText.startsWith('here')`, time.Minute)
		b.Until("what never comes", `false`, 100*time.Millisecond)
		return
	}
	for how, cause := range map[string]string{"do": "the sign-in: ", "until": "what never comes: not after 100ms"} {
		t.Run(how, func(t *testing.T) {
			if how == "until" {
				Chrome(t)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestAFailureHoldsNoSecretAndEndsWithItsCause$")
			cmd.Env = append(os.Environ(), "BROWSERTEST_FAILS="+how)
			out, err := cmd.CombinedOutput()
			at := strings.Index(string(out), cause)
			if err == nil || at < 0 {
				t.Fatalf("%v\n%s", err, out)
			}
			if how == "do" && strings.Contains(string(out), "hunter2") {
				t.Errorf("a secret: %s", out)
			}
			if how == "until" && (strings.Contains(string(out), "?code=") || strings.Index(string(out), "requests without an end") > at) {
				t.Errorf("got %s", out)
			}
		})
	}
}
