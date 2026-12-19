package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

const (
	requestTimeout = 20 * time.Second
	maxReplyBytes  = 8 << 20
)

var header = protocol.Header{ProtocolVersion: protocol.Version}

// statusError is an answer of the dispatcher that is no protocol message.
type statusError struct {
	status int
	text   string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("dispatcher answered %d: %s", e.status, e.text)
}

func hasStatus(err error, status int) bool {
	var s *statusError
	return errors.As(err, &s) && s.status == status
}

// client speaks the protocol with one dispatcher. The only credential it
// sends is the worker token.
type client struct {
	base  string
	token string
	http  *http.Client
}

// newClient trusts exactly the certificate with the pinned fingerprint.
func newClient(dispatcher, token, fingerprint string) (*client, error) {
	u, err := url.Parse(dispatcher)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("dispatcher %q is not an https URL", dispatcher)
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
				return fmt.Errorf("certificate %s is not the pinned one", got)
			}
			return nil
		},
	}
	return &client{
		base:  strings.TrimSuffix(dispatcher, "/"),
		token: token,
		http: &http.Client{
			Timeout:   requestTimeout,
			Transport: &http.Transport{TLSClientConfig: tlsConfig, ForceAttemptHTTP2: true},
			// A redirect would carry the token somewhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// call sends one exchange and reads the answer into resp. A refused result
// (409) is a protocol answer too.
func (c *client) call(ctx context.Context, path string, req, resp protocol.Message) error {
	body, err := protocol.Encode(req)
	if err != nil {
		return &statusError{status: http.StatusBadRequest, text: err.Error()}
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxReplyBytes))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK && !(res.StatusCode == http.StatusConflict && path == protocol.PathResult) {
		return &statusError{status: res.StatusCode, text: strings.TrimSpace(string(data))}
	}
	return protocol.Decode(data, resp)
}
