package pinned

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fingerprintOf(s *httptest.Server) string {
	sum := sha256.Sum256(s.Certificate().Raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestClientTrustsOnlyThePinnedCertificate(t *testing.T) {
	t.Parallel()
	server := httptest.NewTLSServer(http.RedirectHandler("/elsewhere", http.StatusFound))
	defer server.Close()

	base, client, err := Client(server.URL+"/", fingerprintOf(server), time.Second*10)
	if err != nil || base != server.URL {
		t.Fatalf("base %q, %v", base, err)
	}
	resp, err := client.Get(base)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("the redirect was followed: %d", resp.StatusCode)
	}

	_, client, err = Client(server.URL, "sha256:"+strings.Repeat("0", 64), time.Second*10)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Get(server.URL)
	var mismatch *MismatchError
	if !errors.As(err, &mismatch) || mismatch.Got != fingerprintOf(server) {
		t.Errorf("err: %v", err)
	}
}

func TestClientRefusesAnotherURL(t *testing.T) {
	t.Parallel()
	for _, url := range []string{"http://server:8443", "server:8443", "https://", "https://SECRET@server", "https://a b"} {
		_, _, err := Client(url, "", time.Second)
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", url, err)
		}
	}
}
