package main

import (
	"path/filepath"
	"testing"
)

// dispatch hands the reaction loop to the health route.
func TestHealthOfARunningDispatcher(t *testing.T) {
	d := startDispatcher(t, "")
	d.serves(1)
	code, out, errOut := health("--dispatcher", "https://"+d.addr, "--cert", filepath.Join(d.dir, "d.crt"))
	if code != 0 || out != "ok\n" {
		t.Errorf("%d %q %q", code, out, errOut)
	}
	d.stop()
}
