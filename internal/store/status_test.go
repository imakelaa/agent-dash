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
		{"turn ended long ago", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), turnEnd(5))}, at(5).Add(doneFor + time.Second), Idle},
		{"interrupted by user", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(3, tr.CauseUser))}, at(4), Idle},
		{"interrupted in tool use", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(3, tr.CauseUserToolUse))}, at(4), Idle},
		{"silent past threshold", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "t", "Bash"))}, at(122), Idle},
		{"metadata only", subKey, []collector.Update{meta(tr.Meta{AgentType: "Explore"})}, at(0), Idle},

		// done
		{"turn ended", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), turnEnd(5))}, at(6), Done},
		{"turn ended, at doneFor", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), turnEnd(5))}, at(5).Add(doneFor), Done},
		{"done after an earlier interrupt", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(2, tr.CauseUser), prompt(3, "go on"), turnEnd(5))}, at(6), Done},
		{"subagent finished", subKey, []collector.Update{update(subKey, prompt(0, "p")), meta(tr.Meta{Finished: true})}, at(1), Done},
		{"subagent finished stays done", subKey, []collector.Update{update(subKey, prompt(0, "p")), meta(tr.Meta{Finished: true})}, at(1).Add(24 * time.Hour), Done},
		{"subagent killed", subKey, []collector.Update{update(subKey, prompt(0, "p")), kill}, at(11), Done},
		{"done beats errored", subKey, []collector.Update{update(subKey, prompt(0, "p"), apiErr), meta(tr.Meta{Finished: true})}, at(3), Done},

		// errored
		{"api error", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr, turnEnd(3))}, at(4), Errored},
		{"stop hook", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), interrupt(3, tr.CauseStopHook))}, at(4), Errored},
		{"errored beats idle", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr)}, at(1000), Errored},
		{"error cleared by retry", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), apiErr, prompt(5, "again"))}, at(6), Active},

		// waiting
		{"asked a question", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "q", "AskUserQuestion"))}, at(2), Waiting},
		{"plan approval, never idles", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "q", "ExitPlanMode"))}, at(1000), Waiting},
		{"asking alongside another call", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "q", "AskUserQuestion"), toolUse(1, "t", "Bash"), toolResult(2, "t", false))}, at(3), Waiting},
		{"question answered", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "q", "AskUserQuestion"), toolResult(5, "q", false))}, at(6), Active},
		{"question dismissed by interrupt", mainKey, []collector.Update{update(mainKey, prompt(0, "p"), toolUse(1, "q", "AskUserQuestion"), interrupt(5, tr.CauseUserToolUse))}, at(6), Idle},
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
