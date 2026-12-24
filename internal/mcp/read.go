// The requests to the read side. Each error names its cause.

package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/GravionLabs/partition/internal/pinned"
	"github.com/GravionLabs/partition/internal/protocol"
)

// maxReadBytes is the largest answer of the dispatcher that is read.
const maxReadBytes = 64 << 20

// errNotFound: the dispatcher has nothing of that name that the token may see.
var errNotFound = errors.New("the dispatcher does not have it")

// read asks the dispatcher and decodes its answer into a value. version is the
// field of that value that holds the version of the read side.
func (s *Server) read(ctx context.Context, path string, query url.Values, into any, version *int) error {
	target := s.opts.Dispatcher + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("the dispatcher URL is not valid")
	}
	req.Header.Set("Authorization", "Bearer "+s.opts.Token)
	res, err := s.opts.Client.Do(req)
	var mismatch *pinned.MismatchError
	switch {
	case errors.As(err, &mismatch):
		return fmt.Errorf("wrong fingerprint: the dispatcher has the certificate %s, not the one of --fingerprint; "+
			"nothing was sent to it", mismatch.Got)
	case err != nil:
		return fmt.Errorf("cannot reach the dispatcher, is it running? %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxReadBytes+1))
	if err != nil {
		return fmt.Errorf("the answer of the dispatcher broke off: %w", err)
	}
	// What the dispatcher says in a refusal is short and one line. The token
	// goes first, so a cut cannot leave a part of it.
	said := func() string {
		return cutText(strings.Join(strings.Fields(printable(s.redact(string(body)))), " "), maxTextRunes)
	}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("the dispatcher refused the token (401: %s): it is revoked, replaced or no read token; "+
			"make one with partition token create-read, put it in the token file and start this server again", said())
	case res.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%w (404: %s)", errNotFound, said())
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("the dispatcher answered %d: %s", res.StatusCode, said())
	case len(body) > maxReadBytes:
		return errors.New("the answer of the dispatcher is too large")
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("the answer of the dispatcher cannot be read: %w", err)
	}
	if *version != protocol.ReadVersion {
		return fmt.Errorf("the dispatcher answers version %d of the read side, this partition reads %d; update it",
			*version, protocol.ReadVersion)
	}
	return nil
}

func (s *Server) state(ctx context.Context) (protocol.ReadState, error) {
	var state protocol.ReadState
	err := s.read(ctx, protocol.PathState, nil, &state, &state.Version)
	return state, err
}
