// Package pinned is the HTTPS connection to the dispatcher: it trusts exactly
// the certificate with the pinned fingerprint. The worker and partition status
// use it.
package pinned

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// MismatchError says that the server presented another certificate than the
// pinned one.
type MismatchError struct {
	// Got is the fingerprint of the certificate the server sent.
	Got string
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("certificate %s is not the pinned one", e.Got)
}

// Client returns the base URL of the dispatcher and an HTTP client for it that
// trusts only the certificate with the fingerprint, "sha256:<64 hex>". The
// client follows no redirect. An error never repeats the URL, which could hold
// a credential.
func Client(dispatcher, fingerprint string, timeout time.Duration) (string, *http.Client, error) {
	u, err := url.Parse(dispatcher)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", nil, errors.New("the dispatcher URL is not an https URL without a user")
	}
	tlsConfig := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The certificate is self-signed: the pin replaces the chain check.
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("the dispatcher sent no certificate")
			}
			sum := sha256.Sum256(state.PeerCertificates[0].Raw)
			if got := "sha256:" + hex.EncodeToString(sum[:]); got != fingerprint {
				return &MismatchError{Got: got}
			}
			return nil
		},
	}
	return strings.TrimSuffix(dispatcher, "/"), &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: tlsConfig, ForceAttemptHTTP2: true},
		// A redirect would carry the token somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}
