package flow

// The kinds of a person who released a text, as events.ByUser and
// events.ByGitHub name them. A release of partition itself has none.
const (
	releasedByUser   = "user"
	releasedByGitHub = "github"
)

// acceptedTouches is what the state keeps of the accepted text for its merge.
type acceptedTouches struct {
	// Touches are the paths of the Touches: line.
	Touches []string `json:"touches,omitempty"`
	// Released says that a person released the text.
	Released bool `json:"released,omitempty"`
}

// touchesPayload is the part of item.accepted that acceptedTouches is of.
type touchesPayload struct {
	Paths          []string `json:"paths"`
	ReleasedByKind string   `json:"released_by_kind"`
}

// keepTouches keeps the paths of the text that was accepted, and whether a
// person released it.
func (d *decider) keepTouches(p acceptedPayload) {
	if d.delivers {
		d.st.Touches = p.Paths
		d.st.Released = p.ReleasedByKind == releasedByUser || p.ReleasedByKind == releasedByGitHub
	}
}
