package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/widgets"

	"github.com/gdamore/tcell/v3"
)

// policy_evaluate.go is Policy Management's Evaluate: one panel per server that
// evaluates the policies chosen in it and lists a row per target, over a details
// pane with each clause's actual value. It only reads; gosmo's Policy.Evaluate
// has the rules and what it covers. The rows are in policy_evaluate_rows.go.

// policyEvaluateTimeout bounds the evaluation of one policy: a condition on
// names reads every database.
const policyEvaluateTimeout = 5 * time.Minute

// peIDEvaluate is the Evaluate cell's ID, which F5 runs.
const peIDEvaluate = "evaluate"

// Toolbar cell indexes, in the order NewPolicyEvaluationPanel builds them.
const (
	peToolPolicies = iota
	peToolResults
	peToolEvaluate
	peToolStop
	peToolExport
)

// PolicyEvaluationPanel is the Evaluate Policies panel.
type PolicyEvaluationPanel struct {
	*containers.GridDetailView

	app  *App
	conn *db.ServerConn

	// offered are the server's policies, the user's first, from the last read;
	// chosen the names of those Evaluate runs.
	offered   []offeredPolicy
	chosen    []string
	checklist containers.ChecklistSelector[string]

	// entries is a row per target evaluated, and one for a policy that has none;
	// shown the part the filter and notPassedOnly keep.
	entries, shown []*policyEvaluationRow
	notPassedOnly  bool

	filter *widgets.InputField

	// fitted are the widths fitColumns gave the columns before Details.
	fitted [len(policyEvaluationWidths)]int

	// read guards the run in flight, a listing or an evaluation; Stop and Close
	// cancel it. See latest.
	read latest
	busy bool
	// note says how the last run ended, when it did not finish.
	note string
}

// offeredPolicy is a policy the checklist offers.
type offeredPolicy struct {
	name   string
	system bool
}

// NewPolicyEvaluationPanel creates the panel. Nothing is read until
// EvaluatePolicy or ChoosePolicies runs.
func NewPolicyEvaluationPanel(app *App, sc *db.ServerConn) *PolicyEvaluationPanel {
	p := new(PolicyEvaluationPanel{
		GridDetailView: newViewerPanel(app, "─── Selected target ─── "+layout.ResizeHint, 0.6),
		app:            app,
		conn:           sc,
		filter:         widgets.NewInputField(logFilterLabel, logFilterWidth, false),
	})
	p.Field = p.filter
	p.filter.OnChange = func(string) { p.applyFilter() }
	p.OnFieldMenu = func(field *widgets.InputField, x, y int) {
		app.showClipboardMenu(field, x, y)
		app.contextMenu.MarkContext()
	}
	p.Details.Empty = "No target selected"
	p.Details.Key = func() any {
		if row := p.selected(); row != nil {
			return row
		}
		return nil
	}
	p.Details.Lines = func(width int) []string { return p.selected().lines(width) }
	p.Grid.SetFillLastColumn(true)
	p.Tools.Cells = []controls.ToolCell{
		{Action: p.showPolicyChecklist},
		{Action: p.showResultsMenu},
		{ID: peIDEvaluate, Label: "Evaluate", Action: p.Evaluate},
		{Label: "Stop", Action: p.Stop},
		{Label: "Export...", Action: p.export},
	}
	p.Tools.Disabled = p.toolDisabled
	p.Tools.Status = p.Grid.SetStatus
	p.labelTools()
	return p
}

// toolDisabled leaves only Stop, and the view of what came so far, while a run
// is in flight.
func (p *PolicyEvaluationPanel) toolDisabled(i int) bool {
	switch i {
	case peToolStop:
		return !p.busy
	case peToolResults:
		return false
	case peToolEvaluate:
		return p.busy || len(p.chosen) == 0
	}
	return p.busy
}

// Title returns the panel's tab title (Panel interface).
func (p *PolicyEvaluationPanel) Title() string { return "Evaluate Policies — " + p.conn.Opts.Server }

// SetActive marks this panel focused (Activatable interface).
func (p *PolicyEvaluationPanel) SetActive(v bool) { p.Focus(v) }

// Close cancels any run in flight and rejects its queued results.
func (p *PolicyEvaluationPanel) Close() {
	p.CancelMouseDrag()
	p.read.Abandon()
}

// Draw renders the panel (Panel interface).
func (p *PolicyEvaluationPanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

func (p *PolicyEvaluationPanel) HandleKey(ev *tcell.EventKey) bool {
	return viewerHandleKey(p.GridDetailView, ev, peIDEvaluate, p.applyFilter)
}

func (p *PolicyEvaluationPanel) labelTools() {
	policies, results := fmt.Sprintf("%d of %d", len(p.chosen), len(p.offered)), "All"
	if len(p.chosen) == 1 {
		policies = flattenLogText(p.chosen[0])
	}
	if p.notPassedOnly {
		results = "Not passed"
	}
	p.Tools.Cells[peToolPolicies].Label = "Policies: " + core.Truncate(policies, 32) + " ▾"
	p.Tools.Cells[peToolResults].Label = "Results: " + results + " ▾"
}

// showPolicyChecklist pops the policies to choose from, the user's and then the
// system's. Ticks edit a draft; its last entry evaluates.
func (p *PolicyEvaluationPanel) showPolicyChecklist() {
	names := func() []string {
		var out []string
		for _, c := range p.offered {
			out = append(out, c.name)
		}
		return out
	}
	p.checklist.SetConfig(containers.ChecklistConfig[string]{
		Values: names,
		Label:  flattenLogText,
		Group: func(name string) string {
			if slices.Contains(p.offered, offeredPolicy{name, true}) {
				return "system"
			}
			return ""
		},
		Mode: containers.ChecklistStaged,
		Seed: func() []string { return p.chosen },
		Commit: func(chosen []string) {
			p.chosen = chosen
			p.Evaluate()
		},
		CommitLabel:   func(chosen []string) string { return fmt.Sprintf("Evaluate %d", len(chosen)) },
		CommitEnabled: func(chosen []string) bool { return len(chosen) > 0 },
		CommitReason:  func([]string) string { return "tick at least one policy" },
		Extra: func() []controls.MenuItem {
			return []controls.MenuItem{
				{Divider: true},
				{Label: "Select All", KeepOpen: true, Action: func() { p.checklist.SetDraft(names()) }},
				{Label: "Clear", KeepOpen: true, Action: p.checklist.ClearDraft},
				{Divider: true},
			}
		},
		Empty: func() []controls.MenuItem {
			return []controls.MenuItem{{Label: "(no policies read — read them)", Action: p.ChoosePolicies}}
		},
	})
	x, y := p.Tools.MenuAnchor(peToolPolicies, p.Bounds())
	if err := p.checklist.Show(p.app.contextMenu, x, y); err != nil {
		p.app.setStatus(err.Error())
	}
}

func (p *PolicyEvaluationPanel) showResultsMenu() {
	p.Tools.ShowMenu(p.app.contextMenu, peToolResults, p.Bounds(), controls.ChoiceItems([]bool{false, true}, p.notPassedOnly,
		func(only bool) string {
			if only {
				return "Not passed"
			}
			return "All"
		}, func(only bool) {
			p.notPassedOnly = only
			p.labelTools()
			p.applyFilter()
		}))
}

// EvaluatePolicy chooses one policy and evaluates it.
func (p *PolicyEvaluationPanel) EvaluatePolicy(name string) {
	p.chosen = []string{name}
	p.Evaluate()
}

// ChoosePolicies lists the server's policies and chooses the user's, evaluating
// none: a server can have many, and an evaluation can read every database.
func (p *PolicyEvaluationPanel) ChoosePolicies() {
	p.chosen = nil
	p.start("Reading policies...", "listing policies to evaluate", func(ctx context.Context, seq int) {
		policies, err := p.conn.Server.Policies().Policies(ctx)
		if ctx.Err() != nil {
			p.post(seq, true, p.disconnected)
			return
		}
		p.post(seq, true, func() {
			if err != nil {
				p.Grid.SetError(displayError(err))
				return
			}
			p.offer(policies)
			for _, c := range p.offered {
				if !c.system {
					p.chosen = append(p.chosen, c.name)
				}
			}
			p.labelTools()
			p.applyFilter()
		})
	})
}

// Evaluate evaluates the chosen policies one after another, showing each one's
// targets as they come.
func (p *PolicyEvaluationPanel) Evaluate() {
	if len(p.chosen) == 0 {
		p.applyFilter()
		return
	}
	chosen := slices.Clone(p.chosen)
	p.start("Evaluating...", "evaluating policies", func(ctx context.Context, seq int) {
		policies, err := p.conn.Server.Policies().Policies(ctx)
		if ctx.Err() != nil {
			p.post(seq, true, p.disconnected)
			return
		}
		if err != nil {
			p.post(seq, true, func() { p.Grid.SetError(displayError(err)) })
			return
		}
		p.post(seq, false, func() {
			p.offer(policies)
			p.labelTools()
		})
		for i, name := range chosen {
			p.post(seq, false, func() {
				p.Grid.SetStatus(fmt.Sprintf("Evaluating %s (%d of %d)...", flattenLogText(name), i+1, len(chosen)))
			})
			rows := evaluatePolicyRows(ctx, policies, name)
			// A cancelled run's last policy has only the cancellation to show.
			if ctx.Err() != nil {
				p.post(seq, true, p.disconnected)
				return
			}
			p.post(seq, false, func() {
				p.entries = append(p.entries, rows...)
				p.applyFilter()
			})
		}
		p.post(seq, true, p.applyFilter)
	})
}

// start clears the rows and runs work in the background; work ends with a
// post that is the last.
func (p *PolicyEvaluationPanel) start(status, what string, work func(ctx context.Context, seq int)) {
	p.entries, p.note, p.fitted = nil, "", [len(policyEvaluationWidths)]int{}
	p.Grid.SetData(policyEvaluationColumns, nil)
	p.labelTools()
	p.applyFilter()
	if !p.app.isConnected(p.conn) {
		p.read.Abandon()
		p.busy = false
		p.Grid.SetStatus("Not connected")
		return
	}
	ctx, seq := p.read.Begin(p.conn.Server.Context())
	p.busy = true
	p.Grid.SetStatus(status)
	// safegoRepair as in PolicyHistoryPanel.Load.
	p.app.safegoRepair(what, func() {
		if p.read.Done(seq) {
			p.busy = false
			p.note = "stopped unexpectedly, see the log for details"
			p.applyFilter()
		}
	}, func() { work(ctx, seq) })
}

// post applies a step of run seq on the UI goroutine, unless the run was
// superseded or stopped; last ends it.
func (p *PolicyEvaluationPanel) post(seq int, last bool, apply func()) {
	p.app.postAndWake(func() {
		if last {
			if !p.read.Done(seq) {
				return
			}
			p.busy = false
		} else if !p.read.Current(seq) {
			return
		}
		apply()
	})
}

// disconnected ends a run whose context was cancelled, keeping what it found.
// Only a disconnect gets here: Stop, Close and a newer run abandon the run, so
// post drops its last step.
func (p *PolicyEvaluationPanel) disconnected() {
	p.note = "stopped by the disconnect"
	p.applyFilter()
}

// Stop ends the run in flight and keeps what it found.
func (p *PolicyEvaluationPanel) Stop() {
	if !p.busy {
		return
	}
	p.read.Abandon()
	p.busy = false
	p.note = "stopped"
	p.applyFilter()
}

// offer takes the policies the checklist lists, the user's first.
func (p *PolicyEvaluationPanel) offer(policies []*gosmo.Policy) {
	p.offered = nil
	for _, system := range []bool{false, true} {
		for _, policy := range policies {
			if policy.IsSystem == system {
				p.offered = append(p.offered, offeredPolicy{policy.Name, system})
			}
		}
	}
}

// applyFilter rebuilds the grid from the rows the two filters keep, holding the
// selection: results arrive while the user reads the first ones.
func (p *PolicyEvaluationPanel) applyFilter() {
	was := p.selected()
	p.Details.Invalidate()
	needle := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	p.shown = nil
	var rows [][]string
	at := -1
	for _, r := range p.entries {
		if p.notPassedOnly && r.outcome == policyPassed ||
			needle != "" && !strings.Contains(strings.ToLower(strings.Join(r.cells(), "\n")), needle) {
			continue
		}
		if r == was {
			at = len(p.shown)
		}
		p.shown = append(p.shown, r)
		rows = append(rows, r.cells())
	}
	p.Grid.SetDataPreservingView(policyEvaluationColumns, rows)
	p.fitColumns(rows)
	if at < 0 {
		at = 0
		p.Details.Scroll = 0
	}
	if at != p.Grid.SelectedRow() {
		p.Grid.SetSelectedRow(at)
	}
	p.Grid.SetStatus(p.summary())
}

// policyEvaluationWidths caps the columns before Details, so it keeps room.
var policyEvaluationWidths = [3]int{32, 16, 44}

// fitColumns sizes the columns before Details to every row. The grid sizes them
// to the first 200, where a policy with many targets hides what the next ones
// need: "Not supported" was cut to "Not s…". A column the user dragged keeps its
// width.
func (p *PolicyEvaluationPanel) fitColumns(rows [][]string) {
	if len(rows) == 0 {
		return
	}
	overrides := p.Grid.ColumnWidthOverrides()
	for i := range p.fitted {
		if i < len(overrides) && overrides[i] != 0 && overrides[i] != p.fitted[i] {
			continue
		}
		w := core.DisplayWidth(policyEvaluationColumns[i])
		for _, row := range rows {
			w = max(w, core.DisplayWidth(row[i]))
		}
		p.Grid.SetColumnWidth(i, min(w, policyEvaluationWidths[i])+2)
		p.fitted[i] = p.Grid.ColumnWidth(i)
	}
}

// summary is the status line: how many targets came out how, each outcome that
// is not a pass under its own name.
func (p *PolicyEvaluationPanel) summary() string {
	note := ""
	if p.note != "" {
		note = " — " + p.note
	}
	if len(p.entries) == 0 {
		switch {
		case p.note != "":
			return "Evaluation" + strings.TrimPrefix(note, " —")
		case len(p.chosen) == 0:
			return "No policy chosen"
		}
		noun := "policies"
		if len(p.chosen) == 1 {
			noun = "policy"
		}
		return fmt.Sprintf("%d %s chosen — Evaluate or F5 evaluates; it changes nothing on the server", len(p.chosen), noun)
	}
	count := map[policyOutcome]int{}
	for _, r := range p.entries {
		count[r.outcome]++
	}
	var parts []string
	for _, o := range policyOutcomes {
		if count[o] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count[o], strings.ToLower(string(o))))
		}
	}
	s := strings.Join(parts, ", ")
	if len(p.shown) != len(p.entries) {
		s = fmt.Sprintf("%d of %d shown: %s", len(p.shown), len(p.entries), s)
	}
	return s + note
}

// selected is the row under the cursor, nil without one.
func (p *PolicyEvaluationPanel) selected() *policyEvaluationRow {
	i := p.Grid.SelectedRow()
	if i < 0 || i >= len(p.shown) {
		return nil
	}
	return p.shown[i]
}

func (p *PolicyEvaluationPanel) export() {
	if len(p.shown) == 0 {
		p.app.setStatus("Nothing to export")
		return
	}
	p.app.exportRows("Export Policy Evaluation", "policy-evaluation.txt", func() (string, int) { return p.exportText(), len(p.shown) })
}

// exportText renders the shown rows as the tab-separated file's contents.
func (p *PolicyEvaluationPanel) exportText() string {
	var b strings.Builder
	b.WriteString(strings.Join(policyEvaluationColumns, "\t"))
	b.WriteByte('\n')
	for _, r := range p.shown {
		b.WriteString(strings.Join(r.cells(), "\t"))
		b.WriteByte('\n')
	}
	return b.String()
}

// showPolicyEvaluationFor opens Evaluate Policies on sc and evaluates policy;
// with an empty name it only offers the policies. One panel per server.
func (a *App) showPolicyEvaluationFor(sc *db.ServerConn, policy string) {
	if !a.requireConn(sc) {
		return
	}
	idx := a.panels.FindIndex(func(p layout.Panel) bool {
		e, ok := p.(*PolicyEvaluationPanel)
		return ok && e.conn == sc
	})
	if idx < 0 {
		idx = a.panels.AddPanel(NewPolicyEvaluationPanel(a, sc))
	}
	p := a.panels.PanelAt(idx).(*PolicyEvaluationPanel)
	if policy == "" {
		p.ChoosePolicies()
	} else {
		p.EvaluatePolicy(policy)
	}
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
}
