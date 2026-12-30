package sqlparse

import "slices"

// TriggerScope is what a trigger is on.
type TriggerScope uint8

const (
	TriggerOnTable TriggerScope = iota // or a view
	TriggerOnDatabase
	TriggerOnServer
)

// TriggerEvents is a position past the FOR, AFTER or INSTEAD of a trigger's
// header.
type TriggerEvents struct {
	Scope   TriggerScope
	Instead bool // INSTEAD OF
	NeedsOf bool // INSTEAD, its OF to come
	Body    bool // right after the AS that ends the header
	// Items are the events' words up to the position, as OptionList.Items has
	// them: the last is the one the position is in.
	Items [][]string
}

// TriggerEventsAt reads buf[start:at], a CREATE or ALTER TRIGGER up to the name
// being typed, tokens being its batch's up to there. ok is false before its FOR,
// AFTER or INSTEAD, and past the body's first word.
func TriggerEventsAt(buf []rune, tokens []Token, at int) (e TriggerEvents, ok bool) {
	// Not by the splitter: an INSERT among the events starts a statement to it.
	start := -1
	for i := len(tokens) - 1; i > 0 && start < 0; i-- {
		if tokens[i].Start < at && isWord(tokens[i], "TRIGGER") && isWord(tokens[i-1], "CREATE", "ALTER") {
			start = tokens[i].Start
		}
	}
	if start < 0 {
		return e, false
	}
	groups := optionGroups(buf, start, at)
	words := groups[0]
	on := slices.Index(words, "ON")
	if len(groups) > 1 || on < 2 || on+2 > len(words) {
		return e, false
	}
	words = words[on+1:]
	switch {
	case words[0] == "DATABASE":
		e.Scope, words = TriggerOnDatabase, words[1:]
	case words[0] == "ALL" && len(words) > 1 && words[1] == "SERVER":
		e.Scope, words = TriggerOnServer, words[2:]
	default:
		words = afterName(words)
	}
	// Only the WITH options come before the events; their one AS is EXECUTE AS.
	verb := slices.IndexFunc(words, func(w string) bool { return w == "FOR" || w == "AFTER" || w == "INSTEAD" })
	if verb < 0 || verb > 0 && words[0] != "WITH" {
		return e, false
	}
	for i, w := range words {
		if w == "AS" && (i > verb || words[i-1] != "EXECUTE" && words[i-1] != "EXEC") {
			e.Body = i > verb+1 && i == len(words)-1
			return e, e.Body
		}
	}
	e.Instead = words[verb] == "INSTEAD"
	words = words[verb+1:]
	if e.Instead {
		if len(words) == 0 {
			e.NeedsOf = true
			return e, true
		}
		if words[0] != "OF" {
			return e, false
		}
		words = words[1:]
	}
	e.Items = splitItems(words)
	return e, true
}
