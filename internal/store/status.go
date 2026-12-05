package store

import "time"

// Status is what an agent is doing right now. It is derived from an
// Agent and the current time, never stored, so an agent turns idle even
// when no new event arrives.
type Status uint8

// Agent statuses. The zero value is invalid.
const (
	// Active is an agent working on a turn.
	Active Status = iota + 1
	// Idle is an agent waiting on the human: its turn is over, or it has
	// been silent for longer than the idle threshold.
	Idle
	// Finished is a subagent that completed or was killed. Main agents
	// are never finished: nothing yet tells whether their process exited.
	Finished
	// Errored is an agent whose last activity ended in an API error or a
	// Stop hook stopping it.
	Errored
)

var statusNames = [...]string{
	Active:   "active",
	Idle:     "idle",
	Finished: "finished",
	Errored:  "errored",
}

// String returns the status as shown in the dashboard, such as "idle".
func (s Status) String() string {
	if int(s) < len(statusNames) && statusNames[s] != "" {
		return statusNames[s]
	}
	return "Status(invalid)"
}

// Status works out a's status at now. An agent with no activity for longer
// than idleAfter is idle even if its turn is still open: it may have been
// closed without a final record. Checks run in order of precedence:
// finished, errored, idle, active.
func (a *Agent) Status(now time.Time, idleAfter time.Duration) Status {
	switch {
	case a.Finished || a.Killed:
		return Finished
	case a.Error != "":
		return Errored
	case !a.TurnOpen || now.Sub(a.LastActive) > idleAfter:
		return Idle
	default:
		return Active
	}
}
