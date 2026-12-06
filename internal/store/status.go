package store

import "time"

// doneFor is how long a main agent shows as done after its turn ends,
// before it counts as idle.
const doneFor = 20 * time.Minute

// Status is what an agent is doing right now. It is derived from an
// Agent and the current time, never stored, so an agent turns idle even
// when no new event arrives.
type Status uint8

// Agent statuses. The zero value is invalid.
const (
	// Active is an agent working on a turn.
	Active Status = iota + 1
	// Idle is an agent waiting on the human: its turn ended a while ago or
	// was interrupted, or it has been silent for longer than the idle
	// threshold.
	Idle
	// Done is an agent that completed its work: a main agent whose turn
	// ended within doneFor, or a subagent that finished or was killed.
	// A subagent stays done; a main agent turns idle after doneFor.
	Done
	// Errored is an agent whose last activity ended in an API error or a
	// Stop hook stopping it.
	Errored
)

var statusNames = [...]string{
	Active:  "active",
	Idle:    "idle",
	Done:    "done",
	Errored: "errored",
}

// String returns the status as shown in the dashboard, such as "idle".
func (s Status) String() string {
	if int(s) < len(statusNames) && statusNames[s] != "" {
		return statusNames[s]
	}
	return "Status(invalid)"
}

// Status works out a's status at now. Checks run in order of precedence:
//
//  1. a finished or killed subagent is done;
//  2. an agent with an error is errored;
//  3. an open turn is active, unless silent for longer than idleAfter: it
//     may have been closed without a final record;
//  4. a turn that ended (not interrupted) within doneFor is done;
//  5. anything else is idle.
func (a *Agent) Status(now time.Time, idleAfter time.Duration) Status {
	silent := now.Sub(a.LastActive)
	switch {
	case a.Finished || a.Killed:
		return Done
	case a.Error != "":
		return Errored
	case a.TurnOpen && silent <= idleAfter:
		return Active
	case !a.TurnOpen && !a.Interrupted && !a.LastActive.IsZero() && silent <= doneFor:
		return Done
	default:
		return Idle
	}
}
