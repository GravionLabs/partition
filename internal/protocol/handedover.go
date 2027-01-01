// What a person does with a handed-over item in the web app: give it back, or
// ask a session to solve the cause.

package protocol

// PathSolve takes Try to solve for a handed-over item, on the web listener.
const PathSolve = "/v1/solve"

// GiveBackRequest asks to give a handed-over item back.
type GiveBackRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// GiveBackResponse is the answer of a GiveBackRequest.
type GiveBackResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
}

// SolveRequest asks a session to solve the cause of a handover; Note is what
// the person knows about it.
type SolveRequest struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Note   string `json:"note,omitempty"`
}

// SolveResponse is the answer of a SolveRequest.
type SolveResponse struct {
	Version int    `json:"version"`
	Repo    string `json:"repo"`
	Number  int    `json:"number"`
}

// DecodeSolve reads the body of a Try to solve.
func DecodeSolve(data []byte) (SolveRequest, error) {
	return decodeWrite[SolveRequest]("solve.schema.json", data)
}

// ValidateSolveResponse checks the answer of a Try to solve.
func ValidateSolveResponse(data []byte) error {
	_, err := check("solve-response.schema.json", data)
	return err
}

// DecodeGiveBack reads the body of a give-back.
func DecodeGiveBack(data []byte) (GiveBackRequest, error) {
	return decodeWrite[GiveBackRequest]("give-back.schema.json", data)
}

// ValidateGiveBackResponse checks the answer of a give-back.
func ValidateGiveBackResponse(data []byte) error {
	_, err := check("give-back-response.schema.json", data)
	return err
}
