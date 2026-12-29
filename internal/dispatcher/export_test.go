package dispatcher

import "context"

// NewBrowserIssuer is newBrowserIssuer for the tests of dispatcher_test, which
// load the demo: its package imports this one.
var NewBrowserIssuer = newBrowserIssuer

// ReadReleases reads the newest release, as the loop of the expiry does.
func (s *Server) ReadReleases(ctx context.Context) error { return s.releases.refresh(ctx, s.now()) }
