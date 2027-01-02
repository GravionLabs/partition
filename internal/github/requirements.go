package github

import "sync"

// Requirements says whether what the Requires: lines of an issue name is there,
// with the calls of the client. The writes on an issue and the reader share one,
// so that neither goes by an older answer than the other.
type Requirements struct {
	client *Client
	// asking is held during a request, mu is not.
	asking keyedLock

	// mu guards the two below.
	mu sync.Mutex
	// releases holds the release checks of blocked issues, by Feature.
	releases map[string]release
	// missing holds what the requirements of blocked issues name in vain, with
	// the hash of the body that names it.
	missing map[requirement]string
}

// NewRequirements returns the requirements on top of the client.
func NewRequirements(c *Client) *Requirements {
	return &Requirements{client: c, releases: map[string]release{}, missing: map[requirement]string{}}
}
