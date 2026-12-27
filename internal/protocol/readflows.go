// The answer of GET /v1/flows (docs/read.md): the registered flows and the
// routes that lead to them.

package protocol

// ReadFlows is the answer of GET /v1/flows: the registered flows and the
// routes of partition.yaml that lead to them.
type ReadFlows struct {
	Version int             `json:"version"`
	Flows   []ReadFlowEntry `json:"flows"`
	// Routes are those the reader may see, in the order they are tried.
	Routes []ReadRoute `json:"routes"`
}

// ReadFlowEntry is a registered flow with its versions.
type ReadFlowEntry struct {
	Name string `json:"name"`
	// Latest is the highest version, the one a new item starts on unless its
	// route names another.
	Latest int `json:"latest"`
	// Versions are ascending.
	Versions []ReadFlowDescription `json:"versions"`
}

// ReadFlowDescription is the steps of one version of a flow and what leads
// from one to the next.
type ReadFlowDescription struct {
	Version     int                  `json:"version"`
	Steps       []ReadFlowStep       `json:"steps"`
	Transitions []ReadFlowTransition `json:"transitions"`
}

// ReadFlowStep is one step of a flow. Kind is start, session, wait, merge,
// person or end.
type ReadFlowStep struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Role is that of the session of the step; absent for a step without.
	Role string `json:"role,omitempty"`
	// OtherRoles are roles whose session an item may get in this step instead
	// of that of Role.
	OtherRoles []string `json:"other_roles,omitempty"`
	// Optional says that a policy may switch the step off.
	Optional bool `json:"optional,omitempty"`
}

// ReadFlowTransition is one way from a step to another. From "*" is every
// step but the one it leads to and those that end an item.
type ReadFlowTransition struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Cause string `json:"cause"`
	// Disturbance says that this is not the normal way of the flow.
	Disturbance bool `json:"disturbance,omitempty"`
	// Main says that this is a way of the main way of the flow.
	Main bool `json:"main,omitempty"`
}

// ReadRoute is a route of partition.yaml and what its policy says about the
// flow. It holds no prompt, path or secret.
type ReadRoute struct {
	// Repo and Label are those of the route; both are empty for the default
	// route.
	Repo   string `json:"repo,omitempty"`
	Label  string `json:"label,omitempty"`
	Policy string `json:"policy"`
	Flow   string `json:"flow"`
	// Version is the version new items start on.
	Version int `json:"version"`
	// StepsOff are the steps switched off, Gates the additional gates.
	StepsOff []string `json:"steps_off"`
	Gates    []string `json:"gates"`
}
