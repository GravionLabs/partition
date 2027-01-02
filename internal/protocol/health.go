package protocol

// PathHealth is the route of both listeners that says whether the dispatcher
// works. It takes no token.
const PathHealth = "/healthz"

// The parts of a health answer and their states. An answer holds nothing else.
const (
	PartStore   = "store"
	PartReactor = "reactor"
	// PartRoutines is the recurring work beside the reaction loop.
	PartRoutines = "routines"
	PartReader   = "reader"

	PartOK      = "ok"
	PartFailing = "failing"
)

// HealthPart is one entry of the answer of PathHealth, which is a list: a part
// of the dispatcher and whether it works.
type HealthPart struct {
	Name  string `json:"name"`
	State string `json:"state"`
}
