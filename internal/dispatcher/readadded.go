// What the state gets beside what the store holds of the items.

package dispatcher

import (
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

// addVersions names the version of the dispatcher and marks the workers with
// another one. A worker of an unknown version is not marked.
func addVersions(out *protocol.ReadState, version string) {
	out.DispatcherVersion = version
	for i, w := range out.Workers {
		out.Workers[i].VersionDiffers = version != "" && w.Version != "" && w.Version != version
	}
}

// addRefusedBreakdowns adds the issues of the reader whose breakdown label
// starts nothing.
func (s *Server) addRefusedBreakdowns(out *protocol.ReadState, reader store.Reader, users map[string]string) {
	if s.notFeatures == nil {
		return
	}
	for _, i := range s.notFeatures() {
		if reader.All || users[i.Repo] == reader.User {
			out.RefusedBreakdowns = append(out.RefusedBreakdowns, protocol.ReadRefusedBreakdown{
				Repo: i.Repo, Number: i.Number, Reason: "the issue is not a Feature",
			})
		}
	}
}
