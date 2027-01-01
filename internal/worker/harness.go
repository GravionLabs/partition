package worker

import (
	"os/exec"
	"time"

	"github.com/GravionLabs/partition/internal/protocol"
)

// What the worker needs from the coding agent of a harness. The process of a
// session, its environment, its time limit and its result file are the
// worker's; how the agent is called and what it writes is the implementation's
// (claude*.go).

// codingAgent is a kind of coding agent, such as Claude Code.
type codingAgent interface {
	// check refuses a configuration of a harness the agent cannot run.
	check(h Harness) error
	// efforts are the efforts it knows.
	efforts() []string
	// tiers are the built-in model and effort of the tiers, which hold where
	// nothing else is set.
	tiers() map[string]Tier
	// fixes says whether the arguments of h for a tier already name the model
	// or the effort, so that a value of the store would not hold.
	fixes(h Harness, tier string) (model, effort bool)
	// leanRefusal says why the arguments of h do not allow a lean session;
	// empty when they do.
	leanRefusal(h Harness) string
	// start prepares one session with its prompt, model and directory. Nothing
	// runs before the worker starts its command.
	start(s sessionStart) agentSession
}

// agentSession is one session of a coding agent. The worker calls command
// once, events for each line of its output, one at a time, and usage and limit
// after the process has ended.
type agentSession interface {
	// command is the process of the session, with its arguments, directory and
	// input. The worker sets the environment and runs it.
	command() *exec.Cmd
	// events returns the events a line of the output holds. A line that cannot
	// be read gives none.
	events(line []byte) []agentEvent
	// usage is what the session used from started to ended.
	usage(started, ended time.Time) *protocol.Usage
	// limit reports whether the account is at its limit, and until when. failed
	// says that the process ended with an error, errorOutput is the end of its
	// standard error.
	limit(failed bool, errorOutput string) (time.Time, bool)
}

// codingAgents are the registered kinds of harness, by the name worker.yaml and
// a job give them. A kind is registered by its entry here; worker.yaml is
// refused when it names another.
var codingAgents = map[string]codingAgent{harnessClaude: claudeCode{}}

// sessionStart is what a session is started with.
type sessionStart struct {
	harness Harness
	tier    Tier
	// model is that of the job or of its tier; empty leaves it to the agent.
	model string
	// dir is where the session works, temp a directory it may write to beside it.
	dir, temp string
	prompt    string
	// lean asks for a smaller start context.
	lean bool
	// instructions come from the worker, in addition to the prompt.
	instructions string
}

// The types of the events of a session, in the agent-events form
// (schema/agent-events). A profile type is one the core does not name.
const (
	// eventStepStarted is a call of a tool.
	eventStepStarted = "step.started"
	// eventStepFinished is the result of a call.
	eventStepFinished = "step.finished"
	// eventText is a text of the assistant.
	eventText = "partition.text"
	// eventRunFinished is the end of the session as the agent tells it.
	eventRunFinished = "run.finished"
)

// agentEvent is one event of a session. It may hold what a session read or
// wrote, so of it only the name of a tool leaves the worker for the dispatcher;
// the rest goes to the course, which filters it.
type agentEvent struct {
	Type string
	Step agentStep
	// Call pairs the start of a step with its end.
	Call string
	// Input is that of the call, without what is never to be sent.
	Input map[string]any
	// Shell says that the step runs a shell command, whose time is measured.
	Shell bool
	// Quiet reports whether the output of the call may be the content of a
	// file; nil says that it may.
	Quiet func() bool
	// Text is that of the assistant, or the last one of a finished session.
	Text string
	// Outcome is that of a finished session.
	Outcome protocol.Outcome
	// Failed and Output are those of a finished step.
	Failed bool
	Output string
}

// agentStep is the step of an event.
type agentStep struct {
	Name string
}
