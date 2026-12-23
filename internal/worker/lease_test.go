package worker

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// A dispatcher that exchanges itself does not answer for a while: the lease
// must not wait a whole interval for the next heartbeat.
func TestUnansweredHeartbeatIsSentAgainSoon(t *testing.T) {
	var beats atomic.Int32
	second := make(chan time.Time, 1)
	var first atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch beats.Add(1) {
		case 1:
			first.Store(time.Now().UnixNano())
		case 2:
			second <- time.Now()
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	c, err := newClient(server.URL, "token", fmt.Sprintf("sha256:%x", sha256.Sum256(server.Certificate().Raw)))
	if err != nil {
		t.Fatal(err)
	}
	l := &lease{client: c, ref: protocol.Lease{LeaseID: "lease-1", FencingToken: 1}, onLost: func() {}}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		l.keep(stop, 2*time.Second, 10*time.Millisecond, time.Minute, func() string { return "" }, func() {})
	}()
	select {
	case at := <-second:
		if d := at.Sub(time.Unix(0, first.Load())); d > time.Second {
			t.Errorf("sent again after %s", d)
		}
	case <-time.After(10 * time.Second):
		t.Error("no second heartbeat")
	}
	close(stop)
	<-done
}
