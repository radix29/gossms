package tui

import (
	"strconv"
	"strings"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/xevent"
	"github.com/radix29/tuikit/core"
)

// xevent_viewer_draw.go renders the Extended Events viewer: the toolbar row,
// the event grid, the splitter, and the details pane listing the selected
// event's every field and action.

// xeDetailMaxLines caps how many lines one value takes in the details pane. A
// showplan wraps to thousands; the pane says how much is left and Show Value
// (or the cell menu) opens the whole of it.
const xeDetailMaxLines = 40

// The details pane's two section headings.
const (
	xeFieldsHeading  = "Fields"
	xeActionsHeading = "Actions"
)

// Draw renders the panel (Panel interface).
func (v *XEventViewer) Draw(s tcell.Screen) {
	v.DrawContent(s)
	v.DrawOverlay(s)
}

func (v *XEventViewer) DrawContent(s tcell.Screen) {
	// The labels carry state (Stop/Start, Pause/Resume), so the cells are
	// relaid out every frame: a rect sized for the old label would leave the
	// next cell overpainting this one's tail.
	v.refreshToolLabels()
	if v.profiler {
		v.frame.SetHeader(panelHeader(connectionHeader(v.app, v.host), v.Focused(), false, false))
	}
	v.frame.DrawContent(s, "")
}

func (v *XEventViewer) DrawOverlay(s tcell.Screen) { v.frame.DrawOverlay(s) }

// detailLines supplies domain text; InfoPane caches it by event and width.
func (v *XEventViewer) detailLines(e *xevent.Event, w int) []string {
	if w < 12 {
		return nil
	}
	return v.eventLines(e, w)
}

// eventLines renders e as the details pane shows it — the event, a deadlock's
// account of itself (xevent_deadlocks.go), then its fields and its actions as name/value rows, each value wrapped under its
// name. w <= 0 renders unwrapped and uncut, for Copy Event Details.
func (v *XEventViewer) eventLines(e *xevent.Event, w int) []string {
	lines := []string{
		"Event      " + e.Package + "." + e.Name,
		"Timestamp  " + xevent.FormatTimestamp(e.Timestamp),
	}
	section := func(title string, vals []xevent.Value) {
		if len(vals) == 0 {
			return
		}
		lines = append(lines, "", title)
		nameW := 0
		for _, val := range vals {
			nameW = max(nameW, core.DisplayWidth(val.Name))
		}
		nameW = min(nameW, 28)
		for _, val := range vals {
			lines = append(lines, xeValueLines(val, nameW, w)...)
		}
	}
	lines = append(lines, deadlockLines(e, v.databaseNames, w)...)
	section(xeFieldsHeading, e.Fields)
	section(xeActionsHeading, e.Actions)
	return lines
}

// xeValueLines renders one name/value row: the name padded to nameW, the
// value beside it and wrapped beneath it, at most xeDetailMaxLines lines. A
// map field shows its text and its key.
func xeValueLines(val xevent.Value, nameW, w int) []string {
	text := val.Display()
	if val.Text != "" && val.Text != val.Value {
		text += " (" + val.Value + ")"
	}
	name := val.Name
	if core.DisplayWidth(name) > nameW {
		name = core.Truncate(name, nameW)
	}
	prefix := "  " + name + strings.Repeat(" ", nameW-core.DisplayWidth(name)) + "  "
	indent := strings.Repeat(" ", core.DisplayWidth(prefix))
	valueW := w - core.DisplayWidth(prefix)

	var body []string
	for _, para := range splitLogLines(text) {
		if w <= 0 {
			body = append(body, para)
			continue
		}
		if para == "" {
			body = append(body, "")
			continue
		}
		body = append(body, core.WrapText(para, max(8, valueW))...)
	}
	if len(body) == 0 {
		body = []string{""}
	}
	var out []string
	for i, l := range body {
		if w > 0 && i == xeDetailMaxLines {
			out = append(out, indent+"… "+strconv.Itoa(len(body)-i)+" more lines — Show Value or the cell menu opens it whole")
			break
		}
		if i == 0 {
			out = append(out, prefix+l)
		} else {
			out = append(out, indent+l)
		}
	}
	return out
}
