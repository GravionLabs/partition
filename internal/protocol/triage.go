package protocol

// Triage is the result shape triage: the fixed fields a session without tools
// returns about an issue (ADR 0021). It holds no free text.
type Triage struct {
	// Kind is what the issue looks like: bug, feature, question,
	// documentation or unclear.
	Kind string `json:"kind"`
	// Duplicates are at most 3 numbers of the issues the session was given.
	Duplicates []int `json:"duplicates"`
	// Missing is what a delivery would need that the issue does not say, each
	// of a fixed list.
	Missing []string `json:"missing"`
	// Security says that the text may report a security flaw.
	Security bool `json:"security"`
}
