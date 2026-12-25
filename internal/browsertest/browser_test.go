package browsertest

import (
	"bufio"
	"os"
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
	got := b.openRequests()
	if !strings.HasPrefix(got, "2 requests without an end") || !strings.Contains(got, "GET https://app/stream: answered, still open") ||
		!strings.Contains(got, "GET https://app/lost: no answer for") ||
		!strings.Contains(got, "1 failed requests\n") || !strings.Contains(got, " GET https://app/failed: net::ERR_NETWORK_CHANGED") || strings.Contains(got, "secret") {
		t.Errorf("got %s", got)
	}
}
