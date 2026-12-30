package tui

import (
	"cmp"

	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/dialogs"
)

// maxValueTreeBytes is the largest value Show Value opens as a tree; a larger
// one opens only as text (openValuePanel).
const maxValueTreeBytes = 100 << 10

// valueTreeDialog is Show Value's viewer for a hierarchical value: the value
// as a tree, with Open in New Window for the text panel. Its own type, so its
// dialogOf slot is its own, holding the showing's column, language and value
// for that button.
type valueTreeDialog struct {
	*dialogs.TreeDialog
	tree          *controls.TreeView
	column, value string
	lang          format.Language
}

func newValueTreeDialog(a *App) *valueTreeDialog {
	d := &valueTreeDialog{tree: controls.NewTreeView()}
	d.TreeDialog = dialogs.NewTreeDialog(dialogs.TreeDialogSpec{
		Buttons: []string{"Open in New Window", "Close"},
		// Closed first: a panel opened under a modal is unreachable.
		OnButton: func(int) bool {
			d.Hide()
			a.openValuePanel(d.column, d.lang, d.value)
			return false
		},
	}, d.tree)
	return d
}

// openValueTree shows a cell decoded by decode as a tree, or as lang text
// when it is too large or decode refuses it.
func (a *App) openValueTree(column string, lang format.Language, value string, decode func([]byte) (controls.ValueNode, error)) bool {
	if len(value) > maxValueTreeBytes {
		a.openValuePanel(column, lang, value)
		a.setStatus("Value too large for the tree (> 100 KB) — opened as text")
		return true
	}
	root, err := decode([]byte(value))
	if err != nil {
		a.openValuePanel(column, lang, value)
		a.setStatus("Not valid " + lang.String() + " — opened as text")
		return true
	}
	// Nothing to expand (a scalar, a lone processing instruction such as
	// sp_WhoIsActive's <?query --…--?>): one flattened row would hide it.
	if root.Children == nil {
		return a.openValuePanel(column, lang, value)
	}
	d := a.valueTreeDialog()
	controls.ShowValueTree(d.tree, root)
	d.column, d.lang, d.value = column, lang, value
	d.SetTitle(cmp.Or(column, lang.String()))
	d.Show()
	return true
}
