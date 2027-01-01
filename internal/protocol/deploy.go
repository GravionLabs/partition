// The deployment a worker runs after a release (docs/protocol.md#deploy). It
// is no session: no harness runs and no lease of a job is held.

package protocol

import "regexp"

// Paths of the two exchanges of a deployment, both POST.
const (
	PathDeploy       = "/v1/deploy"
	PathDeployResult = "/v1/deploy-result"
)

// MaxDeployOutput is the most of the output of a failed deploy command that is
// sent, in bytes, from its end.
const MaxDeployOutput = 4096

// Outcomes of a deployment.
const (
	DeploySucceeded = "succeeded"
	DeployFailed    = "failed"
	DeployTimedOut  = "timed_out"
)

// deployVersion is a version a deploy command may be given: what a tag of a
// release looks like.
var deployVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)

// ValidDeployVersion reports whether v can be passed to a deploy command.
func ValidDeployVersion(v string) bool { return deployVersion.MatchString(v) }

// DeployRepo is a repository a worker can deploy now, with the time its
// command gets. The command itself stays on the worker.
type DeployRepo struct {
	Repo             string `json:"repo"`
	TimeLimitSeconds int64  `json:"time_limit_seconds"`
}

// DeployRequest asks for a deployment.
type DeployRequest struct {
	Header
	Repos []DeployRepo `json:"repos"`
}

// Deployment is one to run. It names no command.
type Deployment struct {
	ID      int64  `json:"id"`
	Repo    string `json:"repo"`
	Version string `json:"version"`
}

// DeployResponse carries one deployment, or none when Deployment is nil.
type DeployResponse struct {
	Header
	Deployment *Deployment `json:"deployment"`
}

// DeployResultRequest ends a deployment.
type DeployResultRequest struct {
	Header
	ID      int64  `json:"id"`
	Outcome string `json:"outcome"`
	// Reason and Output say why it did not succeed and how its output ended.
	Reason string `json:"reason,omitempty"`
	Output string `json:"output,omitempty"`
}

// DeployResultResponse says whether the result was taken.
type DeployResultResponse struct {
	Header
	Status LeaseStatus `json:"status"`
}

func (DeployRequest) definition() string        { return "deploy.schema.json#/$defs/request" }
func (DeployResponse) definition() string       { return "deploy.schema.json#/$defs/response" }
func (DeployResultRequest) definition() string  { return "deploy-result.schema.json#/$defs/request" }
func (DeployResultResponse) definition() string { return "deploy-result.schema.json#/$defs/response" }
