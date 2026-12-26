package worker

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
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

type unreachable struct{}

func (unreachable) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no dispatcher")
}

// A session is kept for 15 minutes while its heartbeats get no answer
// (ADR 0004).
func TestAnUnansweredLeaseIsKeptFor15Minutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lost atomic.Bool
		l := &lease{client: &client{base: "https://dispatcher.invalid", http: &http.Client{Transport: unreachable{}}},
			ref: protocol.Lease{LeaseID: "lease-1", FencingToken: 1}, onLost: func() { lost.Store(true) }}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			l.keep(stop, defaultTiming.heartbeat, defaultTiming.retry, defaultTiming.leaseTimeout,
				func() string { return "" }, func() {})
		}()
		time.Sleep(15*time.Minute - time.Second)
		if lost.Load() {
			t.Error("the lease was given up before 15 minutes")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if !lost.Load() {
			t.Error("the lease was kept for more than 15 minutes")
		}
		close(stop)
		<-done
	})
}
