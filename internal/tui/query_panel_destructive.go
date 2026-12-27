package tui

import (
	"fmt"
	"strings"

	"github.com/radix29/gossms/internal/cli/safety"
)

// destructiveListed is how many statements confirmDestructive's question names.
const destructiveListed = 5

// confirmDestructive calls run, after asking when Options' "Confirm destructive
// statements" is on and queryText holds one (safety.Destructive). No, the
// default, runs nothing and keeps the previous results. run is for the text
// asked about, never a re-read of the editor.
func (p *QueryPanel) confirmDestructive(queryText string, firstLine int, run func()) {
	if !p.app.cfg.ConfirmDestructive {
		run()
		return
	}
	found := safety.Destructive(queryText)
	if len(found) == 0 {
		run()
		return
	}
	p.app.confirmDialog().ShowConfirmDefaultNo("Destructive Statements", p.destructiveQuestion(found, queryText, firstLine),
		func(confirmed bool) {
			if !confirmed {
				p.app.setStatus("Not executed")
				return
			}
			// Re-checked for the same reason as after the results-file prompt: neither
			// the connection nor the run latch is frozen behind a modal.
			switch {
			case p.executing:
				p.app.setStatus("A query is already executing in this panel")
			case !p.connected():
				p.app.setStatus(p.notConnectedMessage())
			default:
				run()
			}
		})
}

// destructiveQuestion lists found by editor line and names where it would run.
func (p *QueryPanel) destructiveQuestion(found []safety.Destruction, queryText string, firstLine int) string {
	var b strings.Builder
	b.WriteString("This script changes or removes whole objects:\n\n")
	for _, d := range found[:min(len(found), destructiveListed)] {
		// A quoted name can hold a line end, which would break the list.
		object := strings.NewReplacer("\r", " ", "\n", " ").Replace(d.Object)
		fmt.Fprintf(&b, "Line %d: %s %s", firstLine+d.Line, d.Verb, object)
		if d.Verb == "UPDATE" || d.Verb == "DELETE" {
			b.WriteString(" (no WHERE)")
		}
		b.WriteString("\n")
	}
	if n := len(found) - destructiveListed; n > 0 {
		fmt.Fprintf(&b, "and %d more\n", n)
	}
	fmt.Fprintf(&b, "\nServer: %s\nDatabase: %s", p.conn.Opts.Server, p.database)
	if len(safety.UseDatabases(queryText)) > 0 {
		b.WriteString(" (the script changes it with USE)")
	}
	b.WriteString("\n\nExecute it?")
	return b.String()
}
