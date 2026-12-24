package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/mcp"
	"github.com/GravionLabs/partition/internal/protocol"
)

// signedIn is a person signed in at a stand-in of the web listener.
type signedIn struct{ server *httptest.Server }

func (p signedIn) Web() string                                 { return p.server.URL }
func (p signedIn) Client() *http.Client                        { return p.server.Client() }
func (p signedIn) AccessToken(context.Context) (string, error) { return "access", nil }
func (p signedIn) Redact(text string) string                   { return text }

// The dispatcher answers a give-back before the step of the item changes: the
// tool does not give the old state as the one after.
func TestGiveBackWaitsForTheDispatcher(t *testing.T) {
	for _, tc := range []struct {
		name string
		// reads is the number of reads after the give-back that still show
		// the handover.
		reads         int
		wait          time.Duration
		want, without []string
	}{
		{"taken at once", 0, time.Minute,
			[]string{`"given_back":"o/r#7"`, `"step":"handover"`, `"step":"implement"`, `"after":`}, []string{"not taken"}},
		{"taken later", 2, time.Minute,
			[]string{`"given_back":"o/r#7"`, `"step":"implement"`, `"after":`}, []string{"not taken"}},
		{"not taken in time", 1 << 30, time.Millisecond,
			[]string{`"given_back":"o/r#7"`, `"before":`, "has not taken it yet"}, []string{`"after":`, `"step":"implement"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			given, reads := 0, 0
			web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == protocol.PathGiveBack {
					given++
					_ = json.NewEncoder(w).Encode(protocol.GiveBackResponse{Version: protocol.ReadVersion, Repo: "o/r", Number: 7})
					return
				}
				step := "handover"
				if given > 0 {
					if reads >= tc.reads {
						step = "implement"
					}
					reads++
				}
				_ = json.NewEncoder(w).Encode(protocol.ReadState{Version: protocol.ReadVersion,
					Items: []protocol.ReadItem{{Repo: "o/r", Number: 7, Step: step}}})
			}))
			defer web.Close()

			server := mcp.New(mcp.Options{Person: signedIn{web}, GiveBackWait: tc.wait})
			var out bytes.Buffer
			in := io.Reader(strings.NewReader(call(1, "give_back", `{"repo":"o/r","number":7}`) + "\n"))
			if err := server.Serve(t.Context(), in, &out); err != nil {
				t.Fatal(err)
			}
			var message map[string]any
			if err := json.Unmarshal(out.Bytes(), &message); err != nil {
				t.Fatal(err)
			}
			text, failed := result(t, message)
			if failed || given != 1 {
				t.Fatalf("failed %v, given back %d times: %s", failed, given, text)
			}
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("%q is missing in %s", want, text)
				}
			}
			for _, without := range tc.without {
				if strings.Contains(text, without) {
					t.Errorf("%q is in %s", without, text)
				}
			}
		})
	}
}
