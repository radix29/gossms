package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/config"
)

// Every node kind's projected row in the MC themes must follow the documented
// per-style decoration contract, whatever the kind: a new node type that lands
// in the wrong class shows up here as a row with both or neither cue.
func TestExplorerMCRowDecorationContractForEveryNodeKind(t *testing.T) {
	for _, color := range []config.ColorTheme{config.ThemeMC, config.ThemeMCRetro, config.ThemeDark} {
		for _, style := range config.AllIconStyles() {
			t.Run(fmt.Sprintf("%v/%v", color, style), func(t *testing.T) {
				a := newTestApp()
				a.cfg.Theme, a.cfg.IconStyle = color, style
				mc := color == config.ThemeMC || color == config.ThemeMCRetro
				for nt := NodeType(0); nt < nodeTypeCount; nt++ {
					for _, expanded := range []bool{false, true} {
						n := &explorerNode{label: "name", Expanded: expanded, data: nodeData{Type: nt, Name: "name"}}
						row := a.explorer.row(n, 1)
						slashed := strings.HasPrefix(row.Label, "/")
						// Only a stopped Portable event session may add text, and exactly " (Stopped)".
						suffix := ""
						if mc && style == config.IconStylePortable && nt == NodeEventSession {
							suffix = " (Stopped)"
						}
						if row.HasKids != hasChildren(nt) || strings.TrimPrefix(row.Label, "/") != "name"+suffix {
							t.Fatalf("type %d: row=%+v changed structure or text", nt, row)
						}
						folder := isContainerNode(nt) && nt != NodeSchemaGroup
						switch {
						case !mc:
							if slashed {
								t.Fatalf("type %d: classic theme slashed %q", nt, row.Label)
							}
						case style == config.IconStyleSymbols:
							if slashed != folder || (slashed && row.Icon != 0) || (!slashed && row.Icon == 0) {
								t.Fatalf("type %d symbols: slash=%t row=%+v", nt, slashed, row)
							}
						case style == config.IconStylePortable:
							if slashed != row.HasKids || row.Icon != 0 {
								t.Fatalf("type %d portable: slash=%t row=%+v", nt, slashed, row)
							}
						case style == config.IconStyleNone:
							if slashed || row.Icon != 0 {
								t.Fatalf("type %d none: row=%+v", nt, row)
							}
						case style == config.IconStyleEmoji:
							if slashed || row.Icon == 0 {
								t.Fatalf("type %d emoji: row=%+v", nt, row)
							}
						}
					}
				}
			})
		}
	}
}
