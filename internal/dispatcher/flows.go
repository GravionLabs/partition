// GET /v1/flows (docs/read.md): the registered flows and the routes of
// partition.yaml that lead to them. It changes nothing.

package dispatcher

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/GravionLabs/partition/internal/config"
	"github.com/GravionLabs/partition/internal/flow"
	"github.com/GravionLabs/partition/internal/protocol"
	"github.com/GravionLabs/partition/internal/store"
)

func (s *Server) flowRead(w http.ResponseWriter, r *http.Request) {
	if reader, _, ok := s.reader(w, r); ok {
		s.writeFlows(w, r, reader)
	}
}

// writeFlows answers GET /v1/flows for a reader, on either listener.
func (s *Server) writeFlows(w http.ResponseWriter, r *http.Request, reader store.Reader) {
	set := s.repositories()
	out := protocol.ReadFlows{
		Version: protocol.ReadVersion, Flows: readFlows(s.flows),
		Routes: readRoutes(set.RouteStarts(), reader, set.Users()),
	}
	data, err := json.Marshal(out)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	recordOf(r.Context()).set(func(r *record) { r.outcome = "ok" })
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// readFlows are the flows of the registry, by name, each with its versions.
func readFlows(flows *flow.Registry) []protocol.ReadFlowEntry {
	out := []protocol.ReadFlowEntry{}
	// All is ordered by name and version.
	for _, f := range flows.All() {
		if n := len(out); n == 0 || out[n-1].Name != f.Name() {
			out = append(out, protocol.ReadFlowEntry{Name: f.Name()})
		}
		entry := &out[len(out)-1]
		entry.Latest = f.Version()
		version := protocol.ReadFlowDescription{
			Version: f.Version(), Steps: []protocol.ReadFlowStep{}, Transitions: []protocol.ReadFlowTransition{},
		}
		if d, ok := f.(flow.Describer); ok {
			description := d.Describe()
			for _, step := range description.Steps {
				version.Steps = append(version.Steps, protocol.ReadFlowStep{
					Name: step.Name, Kind: string(step.Kind), Role: step.Role, OtherRoles: step.OtherRoles, Optional: step.Optional,
				})
			}
			for _, t := range description.Transitions {
				version.Transitions = append(version.Transitions, protocol.ReadFlowTransition{
					From: t.From, To: t.To, Cause: t.Cause, Disturbance: t.Disturbance, Main: t.Main,
				})
			}
		}
		entry.Versions = append(entry.Versions, version)
	}
	return out
}

// readRoutes keeps the routes the reader may see: one of a repository by the
// rule of GET /v1/state, one that names no repository always.
func readRoutes(routes []config.RouteStart, reader store.Reader, users map[string]string) []protocol.ReadRoute {
	visible := func(repo string) bool {
		if repo == "" || reader.All {
			return true
		}
		for name, user := range users {
			if strings.EqualFold(name, repo) {
				return user == reader.User
			}
		}
		return false
	}
	out := []protocol.ReadRoute{}
	for _, route := range routes {
		if visible(route.Repo) {
			out = append(out, protocol.ReadRoute{
				Repo: route.Repo, Label: route.Label, Policy: route.Policy, Flow: route.Flow, Version: route.Version,
				StepsOff: append([]string{}, route.StepsOff...), Gates: append([]string{}, route.Gates...),
			})
		}
	}
	return out
}
