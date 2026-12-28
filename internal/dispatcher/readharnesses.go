package dispatcher

import "github.com/GravionLabs/partition/internal/protocol"

// readHarnesses are the harnesses whose model and effort the store sets. A
// worker of the release before names no efforts for one it keeps to its file.
func readHarnesses(registered []protocol.Harness) []protocol.ReadHarness {
	var out []protocol.ReadHarness
	for _, h := range registered {
		if len(h.Efforts) > 0 {
			out = append(out, protocol.ReadHarness{Harness: h.Harness, Tiers: h.Tiers, Efforts: h.Efforts})
		}
	}
	return out
}
