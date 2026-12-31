package sqlpackage

import (
	"fmt"
	"strings"
)

// Examples is what help shows, and the command tree.
var Examples = []string{
	"gossms sqlpackage /Action:Inspect /SourceFile:app.bacpac",
	"gossms sqlpackage /a:Inspect /sf:app.dacpac /OutputFormat:json",
}

// Help is the text for /?, about one action or, with 0, about all.
func Help(a Action) string {
	var b strings.Builder
	if a == 0 {
		b.WriteString("Usage: gossms sqlpackage /Action:<action> [/<Name>:<value>...] [@<response file>]\n\n" +
			"Works with DACPAC and BACPAC packages, with the command line of Microsoft's sqlpackage.\n\nActions:\n")
		var rows, soon [][2]string
		for _, x := range actions {
			if x.run != nil {
				rows = append(rows, [2]string{x.name, x.help})
			} else {
				soon = append(soon, [2]string{x.name, x.help})
			}
		}
		writeRows(&b, rows)
		if len(soon) > 0 {
			b.WriteString("\nNot available yet:\n")
			writeRows(&b, soon)
		}
		b.WriteString("\nParameters start with /, - or --, in any case; /? and /version are two more.\n" +
			"A value with spaces goes in quotes. The options of the other commands are not read.\n")
	} else {
		fmt.Fprintf(&b, "Usage: gossms sqlpackage /Action:%s [/<Name>:<value>...] [@<response file>]\n\n", a)
		for _, x := range actions {
			if x.action == a {
				b.WriteString(x.help + ".\n")
			}
		}
		if a.handler() == nil {
			b.WriteString("It is not available in this version of gossms yet.\n")
			return b.String()
		}
		b.WriteString("\nParameters:\n")
		var rows [][2]string
		for _, p := range parameters {
			if p.actions&a != 0 && p.support == supported {
				rows = append(rows, [2]string{p.spelling(), p.help})
			}
		}
		writeRows(&b, rows)
	}
	b.WriteString("\nExamples:\n")
	for _, x := range Examples {
		b.WriteString("  " + x + "\n")
	}
	if a == 0 {
		b.WriteString("\nRun `gossms sqlpackage /Action:Inspect /?` for the parameters of an action.\n")
	}
	return b.String()
}

func (p parameter) spelling() string {
	s := "/" + p.name
	if p.short != "" {
		s += ", /" + p.short
	}
	switch p.kind {
	case boolean:
		return s + ":<True|False>"
	case integer:
		return s + ":<n>"
	case choice:
		if p.name != paramAction { // the line would be too long, and the usage has it
			return s + ":<" + strings.Join(p.values, "|") + ">"
		}
	}
	return s + ":<value>"
}

// writeRows writes two columns. All of it is ASCII.
func writeRows(b *strings.Builder, rows [][2]string) {
	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	for _, r := range rows {
		fmt.Fprintf(b, "  %-*s  %s\n", width, r[0], r[1])
	}
}
