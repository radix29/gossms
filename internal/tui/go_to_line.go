package tui

import (
	"fmt"
	"strconv"
)

// promptGoToLine is Edit > Go to Line (Ctrl+G): it asks for a line number,
// pre-filled with the caret's, and moves the active query editor's caret to the
// start of that line. A number outside the text is refused in the prompt.
func (a *App) promptGoToLine() {
	qp := a.activeQueryPanel()
	if qp == nil {
		a.setStatus(noActiveQueryPanelMessage)
		return
	}
	row, _ := qp.editor.CursorPos()
	a.promptDialog().ShowPrompt("Go to Line",
		fmt.Sprintf("Line number (1 - %d)", qp.editor.LineCount()),
		"Line:", strconv.Itoa(row+1), func(v string) {
			line, err := parseLineNumber(v, qp.editor.LineCount())
			if err != nil {
				return
			}
			qp.editor.GoToLine(line - 1)
			// Ctrl+G works from Object Explorer and the results too; the caret it
			// moved is where typing should go.
			qp.setResultsFocused(false)
			a.focusPanels()
			a.setStatus(fmt.Sprintf("Line %d", line))
		})
	a.promptDialog().Validate = func(v string) error {
		_, err := parseLineNumber(v, qp.editor.LineCount())
		return err
	}
}

// parseLineNumber reads a one-based line number of a text of count lines.
func parseLineNumber(v string, count int) (int, error) {
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > count {
		return 0, fmt.Errorf("type a line number from 1 to %d", count)
	}
	return n, nil
}
