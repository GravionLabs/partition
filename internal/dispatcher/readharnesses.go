package dispatcher

import "github.com/GravionLabs/partition/internal/protocol"

// readHarnesses are the harnesses whose model and effort the store may choose.
func readHarnesses(registered []protocol.Harness) []protocol.ReadHarness {
	var out []protocol.ReadHarness
	for _, h := range registered {
		if len(h.Models) > 0 {
			out = append(out, protocol.ReadHarness{Harness: h.Harness, Models: h.Models, Tiers: h.Tiers, Efforts: h.Efforts})
		}
	}
	return out
}
