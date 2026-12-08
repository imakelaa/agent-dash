package ui

// action is something a key does in the agent list.
type action uint8

// Actions, in no particular order. The zero value does nothing.
const (
	actNone action = iota
	actQuit
	actDown
	actUp
	actSortPrev
	actSortNext
	actReverse
	actStatus
	actWorktree
	actEvents
	actOpen
	actBack
	actClear
	actPageDown
	actPageUp
)

// binding ties keys to an action and names it in the footer.
type binding struct {
	keys  []string // as tea.KeyPressMsg.String reports them
	label string   // how the footer shows the keys; "" leaves it out
	desc  string
	act   action
}

// bindings is the one list of keys: Update looks actions up here and the
// footer is drawn from it, so the two cannot drift apart.
var bindings = []binding{
	{keys: []string{"j", "down"}, label: "j/k", desc: "move", act: actDown},
	{keys: []string{"enter"}, label: "enter", desc: "detail", act: actOpen},
	{keys: []string{"k", "up"}, act: actUp},
	{keys: []string{"<"}, label: "</>", desc: "sort", act: actSortPrev},
	{keys: []string{">"}, act: actSortNext},
	{keys: []string{"r"}, label: "r", desc: "reverse", act: actReverse},
	{keys: []string{"f"}, label: "f", desc: "status", act: actStatus},
	{keys: []string{"w"}, label: "w", desc: "worktree", act: actWorktree},
	{keys: []string{"e"}, label: "e", desc: "events", act: actEvents},
	{keys: []string{"esc"}, label: "esc", desc: "clear", act: actClear},
	{keys: []string{"q", "ctrl+c"}, label: "q", desc: "quit", act: actQuit},
}

// detailBindings are the keys of the detail view.
var detailBindings = []binding{
	{keys: []string{"j", "down"}, label: "j/k", desc: "move", act: actDown},
	{keys: []string{"k", "up"}, act: actUp},
	{keys: []string{"enter"}, label: "enter", desc: "diff", act: actOpen},
	{keys: []string{"esc", "backspace"}, label: "esc", desc: "back", act: actBack},
	{keys: []string{"q", "ctrl+c"}, label: "q", desc: "quit", act: actQuit},
}

// diffBindings are the keys of the diff screen.
var diffBindings = []binding{
	{keys: []string{"j", "down"}, label: "j/k", desc: "scroll", act: actDown},
	{keys: []string{"k", "up"}, act: actUp},
	{keys: []string{"space", "pgdown"}, label: "space/b", desc: "page", act: actPageDown},
	{keys: []string{"b", "pgup"}, act: actPageUp},
	{keys: []string{"esc", "backspace"}, label: "esc", desc: "back", act: actBack},
	{keys: []string{"q", "ctrl+c"}, label: "q", desc: "quit", act: actQuit},
}

// actionFor returns the action bound to key in bs, or actNone.
func actionFor(bs []binding, key string) action {
	for _, b := range bs {
		for _, k := range b.keys {
			if k == key {
				return b.act
			}
		}
	}
	return actNone
}
