package main

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GravionLabs/partition/internal/pinned"
)

// dispatch hands the reaction loop to the health route; without GitHub there
// is no reader.
func TestHealthOfARunningDispatcher(t *testing.T) {
	t.Parallel()
	d := startDispatcher(t, "")
	d.serves(1)
	code, out, errOut := health("--dispatcher", "https://"+d.addr, "--cert", filepath.Join(d.dir, "d.crt"))
	if code != 0 || out != "ok\n" {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	base, client, err := pinned.Client("https://"+d.addr, d.print, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	want := `[{"name":"store","state":"ok"},{"name":"reactor","state":"ok"},{"name":"routines","state":"ok"}]`
	if err != nil || res.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != want {
		t.Errorf("%d %s %v, want %s", res.StatusCode, body, err, want)
	}
	client.CloseIdleConnections()
	d.stop()
}
