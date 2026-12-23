package notify

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

const secret = "s3cret-topic"

func TestAMessageHasOnlyItsFields(t *testing.T) {
	t.Parallel()
	var bodies []map[string]any
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil || r.Method != http.MethodPost ||
			r.URL.Path != "/"+secret || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %s %q: %v", r.Method, r.URL.Path, data, err)
		}
		bodies = append(bodies, body)
	}))
	defer server.Close()
	client, err := New(server.URL+"/"+secret, server.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Message{Item(ReasonHandover, "acme/shop", 12), Many(25), Test()} {
		if err := client.Send(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	for i, want := range [][]string{
		{"message", "number", "reason", "repo", "url"},
		{"count", "message", "reason"},
		{"message", "reason"},
	} {
		if got := slices.Sorted(maps.Keys(bodies[i])); !slices.Equal(got, want) {
			t.Errorf("message %d has %v, want %v", i, got, want)
		}
	}
	link := "https://github.com/acme/shop/issues/12"
	if bodies[0]["url"] != link || bodies[0]["message"] != "partition: handover acme/shop#12 "+link {
		t.Errorf("item message = %v", bodies[0])
	}
}

func TestNoErrorNamesTheAddress(t *testing.T) {
	t.Parallel()
	status := http.StatusFound
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(200 * time.Millisecond)
		}
		w.Header().Set("Location", "/elsewhere-"+secret)
		w.WriteHeader(status)
	}))
	defer server.Close()
	transport := server.Client().Transport
	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", name)
			return
		}
		for _, part := range []string{secret, "127.0.0.1", "nowhere"} {
			if strings.Contains(err.Error(), part) {
				t.Errorf("%s: the error names the address: %v", name, err)
			}
		}
	}
	for _, address := range []string{"http://nowhere/" + secret, "https://%zz/" + secret, "nowhere-" + secret} {
		_, err := New(address, nil)
		check("address", err)
	}
	for name, address := range map[string]string{
		"redirect":    server.URL + "/" + secret,
		"refused":     "https://127.0.0.1:1/" + secret,
		"unknown":     "https://nowhere.invalid/" + secret,
		"slow answer": server.URL + "/slow",
	} {
		client, err := New(address, transport)
		if err != nil {
			t.Fatal(err)
		}
		if name == "slow answer" {
			client.http.Timeout = 20 * time.Millisecond
		}
		check(name, client.Send(context.Background(), Test()))
	}
}
