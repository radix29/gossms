package tui

import (
	"fmt"
	"strings"

	"github.com/radix29/tuikit/propsheet"
)

// prop_detail_edit.go keeps a list's grid row in step with the detail fields
// below it. propsheet.BindGridDetail and ListEditor redraw only when the
// selection moves, so without this a typed value shows on the grid late.

// onDetailEdit runs fn after the user changes any of rows; setting one from
// code does not. It takes each row's SetOnChange, so a row with a handler of its
// own is left out of rows and calls fn at the end of that handler.
func onDetailEdit(rows []propsheet.Row, fn func()) {
	for _, r := range rows {
		switch r := r.(type) {
		case interface{ SetOnChange(func(string)) }: // text and select rows
			r.SetOnChange(func(string) { fn() })
		case interface{ SetOnChange(func(bool)) }:
			r.SetOnChange(func(bool) { fn() })
		case interface{ SetOnChange(func(int)) }:
			r.SetOnChange(func(int) { fn() })
		default:
			panic(fmt.Sprintf("onDetailEdit: no change callback on a %T", r))
		}
	}
}

// refuseUnadded makes each of rows, a field only button reads, refuse to be saved
// over while text is left in it: propsheet.NotAdded for a field that is not the
// item's name. It replaces the row's validator.
func refuseUnadded(button string, rows ...*propsheet.TextRow) {
	for _, r := range rows {
		r.SetValidate(func(v string) error {
			if v = strings.TrimSpace(v); v != "" {
				return fmt.Errorf("%s %q is typed but not added: press %s, or clear the field", r.Label(), v, button)
			}
			return nil
		})
	}
}

// previewEdit redraws the grid as commit would leave it, then puts current back
// as it was; nil current (nothing selected) does nothing. For a page where an
// unfinished edit must not reach the item: the name field also names the item
// Add makes, so committing each key would rename the selected one and Add would
// find the name taken; and an amount cleared after its first digit would leave
// that digit behind. The restore is a shallow copy, so commit must replace a
// slice field, not write into it.
func previewEdit[E any](current *E, commit, redraw func()) {
	if current == nil {
		return
	}
	saved := *current
	commit()
	redraw()
	*current = saved
}
