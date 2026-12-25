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
