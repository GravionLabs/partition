package protocol

import (
	"encoding/json"
	"fmt"
	"time"
)

// The read side (docs/read.md) is no part of the worker protocol: its messages
// carry ReadVersion as "version".
const ReadVersion = 1

// Paths of the read side, both GET.
const (
	PathState  = "/v1/state"
	PathStream = "/v1/events"
)

// ReadState is the answer of GET /v1/state.
type ReadState struct {
	Version     int              `json:"version"`
	Position    int64            `json:"position"`
	ReadAt      time.Time        `json:"read_at"`
	Workers     []ReadWorker     `json:"workers"`
	Items       []ReadItem       `json:"items"`
	WaitingJobs []ReadWaitingJob `json:"waiting_jobs"`
	Leases      []ReadLease      `json:"leases"`
}

// ReadWorker is a worker of the state.
type ReadWorker struct {
	User            string         `json:"user"`
	Name            string         `json:"name"`
	Tags            []string       `json:"tags"`
	Slots           int            `json:"slots"`
	Used            int            `json:"used"`
	Free            int            `json:"free"`
	LastSeen        *time.Time     `json:"last_seen,omitempty"`
	AccountsAtLimit []LimitAccount `json:"accounts_at_limit"`
}

// LimitAccount is an account at its limit.
type LimitAccount struct {
	Harness  string     `json:"harness"`
	Account  string     `json:"account"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// ReadItem is an item of the state.
type ReadItem struct {
	Repo           string   `json:"repo"`
	Number         int      `json:"number"`
	User           string   `json:"user"`
	Step           string   `json:"step"`
	HandoverReason string   `json:"handover_reason,omitempty"`
	SessionsUsed   int      `json:"sessions_used"`
	Pull           int      `json:"pull,omitempty"`
	Flow           ReadFlow `json:"flow"`
}

// ReadFlow is the flow an item runs on.
type ReadFlow struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
}

// ReadWaitingJob is a job no worker has taken.
type ReadWaitingJob struct {
	Job    string    `json:"job"`
	Repo   string    `json:"repo"`
	Number int       `json:"number"`
	User   string    `json:"user"`
	Role   string    `json:"role"`
	Since  time.Time `json:"since"`
}

// ReadLease is a running lease.
type ReadLease struct {
	Job       string    `json:"job"`
	Lease     string    `json:"lease"`
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	User      string    `json:"user"`
	Worker    string    `json:"worker"`
	Role      string    `json:"role"`
	Since     time.Time `json:"since"`
	ExpiresAt time.Time `json:"expires_at"`
}

// ReadEvent is one message of the stream.
type ReadEvent struct {
	Version  int       `json:"version"`
	Position int64     `json:"position"`
	Time     time.Time `json:"time"`
	Type     string    `json:"type"`
	// Item is null for an event of no item.
	Item *ReadItemRef `json:"item"`
	// Worker is present for a session event only.
	Worker *ReadWorkerRef  `json:"worker,omitempty"`
	Data   json.RawMessage `json:"data"`
}

// ReadItemRef names an item.
type ReadItemRef struct {
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// ReadWorkerRef names a worker.
type ReadWorkerRef struct {
	User string `json:"user"`
	Name string `json:"name"`
}

// ValidateReadState checks a state snapshot against its schema.
func ValidateReadState(data []byte) error {
	if _, err := check("read-state.schema.json", data); err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	return nil
}

// ValidateReadEvent checks a message of the stream against its schema.
func ValidateReadEvent(data []byte) error {
	if _, err := check("read-event.schema.json", data); err != nil {
		return fmt.Errorf("read event: %w", err)
	}
	return nil
}
