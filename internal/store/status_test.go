package store

import (
	"testing"
	"time"

	"github.com/imakelaa/agent-dash/internal/pipeline/collector"
	tr "github.com/imakelaa/agent-dash/internal/pipeline/transcript"
)

func TestStatus(t *testing.T) {
	const idleAfter = 2 * time.Minute
	apiErr := tr.Event{Kind: tr.KindAPIError, Time: at(2), Text: "overloaded"}
	kill := update(mainKey, interrupt(10, tr.CauseAgentsKilled))

	tests := []struct {
		name    string
		key     collector.AgentKey
		updates []collector.Update
		now     time.Time
		want    Status
	}{
		// active
		{"working on a prompt", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "t", "Bash"))}, at(30), Active},
		{"silent but within threshold", mainKey, []collector.Update{update(mainKey, prompt(0, "p"))}, at(120), Active},
		{"subagent working", subKey, []collector.Update{update(subKey, prompt(0, "p"))}, at(30), Active},

		// idle
		{"turn ended", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), turnEnd(5))}, at(6), Idle},
		{"interrupted by user", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(3, tr.CauseUser))}, at(4), Idle},
		{"silent past threshold", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "t", "Bash"))}, at(122), Idle},
		{"metadata only", subKey, []collector.Update{meta(tr.Meta{AgentType: "Explore"})}, at(0), Idle},

		// finished
		{"subagent finished", subKey, []collector.Update{update(subKey, prompt(0, "p")), meta(tr.Meta{Finished: true})}, at(1), Finished},
		{"subagent killed", subKey, []collector.Update{update(subKey, prompt(0, "p")), kill}, at(11), Finished},
		{"finished beats errored", subKey, []collector.Update{update(subKey, prompt(0, "p"), apiErr), meta(tr.Meta{Finished: true})}, at(3), Finished},

		// errored
		{"api error", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr, turnEnd(3))}, at(4), Errored},
		{"stop hook", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(3, tr.CauseStopHook))}, at(4), Errored},
		{"errored beats idle", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr)}, at(1000), Errored},
		{"error cleared by retry", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr, prompt(5, "again"))}, at(6), Active},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := apply(tt.updates...).Agent(tt.key)
			if got := a.Status(tt.now, idleAfter); got != tt.want {
				t.Errorf("Status = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStatusString(t *testing.T) {
	if s := Errored.String(); s != "errored" {
		t.Errorf("String() = %q", s)
	}
	if s := Status(0).String(); s != "Status(invalid)" {
		t.Errorf("zero Status String() = %q", s)
	}
}
