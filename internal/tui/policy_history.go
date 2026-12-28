package tui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/containers"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
	"github.com/radix29/tuikit/widgets"

	"github.com/gdamore/tcell/v3"
)

// policy_history.go is Policy Management's View History: one panel per server
// listing policy evaluations, a row per target, over a details pane with each
// clause's actual value. SSMS shows these in its Log File Viewer; here they are
// their own panel, since an evaluation is not a log file and has other columns.
// The rows themselves are in policy_history_rows.go.

// policyHistoryLimit is how many evaluations, and how many target results, one
// read returns, newest first.
const policyHistoryLimit = 1000

// allPolicies is the policy selector's first entry.
const allPolicies = "All policies"

// phIDRefresh is the Refresh cell's ID, which F5 runs.
const phIDRefresh = "refresh"

// Toolbar cell indexes, in the order NewPolicyHistoryPanel builds them.
const (
	phToolPolicy = iota
	phToolResults
	phToolRefresh
	phToolExport
)

// PolicyHistoryPanel is the Policy History panel.
type PolicyHistoryPanel struct {
	*containers.GridDetailView

	app  *App
	conn *db.ServerConn

	// policy is the policy shown, empty for all. failedOnly narrows the read, not
	// the rows already read: among many passes the newest rows may hold no failure.
	policy     string
	failedOnly bool

	// policies are the names the selector offers, from the last read.
	policies []string

	// entries is what the last read returned, newest first; shown the part the
	// filter keeps, which the grid is built from. truncated is set when the server
	// has more than was read.
	entries, shown []policyHistoryRow
	truncated      bool

	filter *widgets.InputField

	// read guards the read in flight; Close cancels it. See latest.
	read latest
	busy bool
}

// NewPolicyHistoryPanel creates the panel, for one policy or, with an empty
// name, for all. Nothing is read until Load runs.
func NewPolicyHistoryPanel(app *App, sc *db.ServerConn, policy string) *PolicyHistoryPanel {
	p := new(PolicyHistoryPanel{
		GridDetailView: newViewerPanel(app, "─── Selected evaluation ─── "+layout.ResizeHint, 0.6),
		app:            app,
		conn:           sc,
		policy:         policy,
		filter:         widgets.NewInputField(logFilterLabel, logFilterWidth, false),
	})
	p.Field = p.filter
	p.filter.OnChange = func(string) { p.applyFilter() }
	p.ToolsDisabled = func() bool { return p.busy }
	p.OnFieldMenu = func(field *widgets.InputField, x, y int) {
		app.showClipboardMenu(field, x, y)
		app.contextMenu.MarkContext()
	}
	p.Details.Empty = "No evaluation selected"
	p.Details.Key = func() any {
		if row, ok := p.selected(); ok {
			return row.key()
		}
		return nil
	}
	p.Details.Lines = func(width int) []string {
		row, _ := p.selected()
		return row.lines(width)
	}
	p.Grid.SetFillLastColumn(true)
	p.Tools.Cells = []controls.ToolCell{
		{Action: p.showPolicyMenu},
		{Action: p.showResultsMenu},
		{ID: phIDRefresh, Label: "Refresh", Action: p.Load},
		{Label: "Export...", Action: p.export},
	}
	p.Tools.Disabled = func(int) bool { return p.busy }
	p.Tools.Status = p.Grid.SetStatus
	p.labelTools()
	return p
}

// Title returns the panel's tab title (Panel interface).
func (p *PolicyHistoryPanel) Title() string { return "Policy History — " + p.conn.Opts.Server }

// SetActive marks this panel focused (Activatable interface).
func (p *PolicyHistoryPanel) SetActive(v bool) { p.Focus(v) }

// Close cancels any read in flight and rejects its queued result.
func (p *PolicyHistoryPanel) Close() {
	p.CancelMouseDrag()
	p.read.Abandon()
}

// Draw renders the panel (Panel interface).
func (p *PolicyHistoryPanel) Draw(s tcell.Screen) {
	p.DrawContent(s)
	p.DrawOverlay(s)
}

func (p *PolicyHistoryPanel) HandleKey(ev *tcell.EventKey) bool {
	return viewerHandleKey(p.GridDetailView, ev, phIDRefresh, p.applyFilter)
}

// labelTools names the two selectors by what they are on.
func (p *PolicyHistoryPanel) labelTools() {
	policy, results := p.policy, "All"
	policy = cmp.Or(policy, allPolicies)
	if p.failedOnly {
		results = "Failed"
	}
	p.Tools.Cells[phToolPolicy].Label = "Policy: " + core.Truncate(policy, 32) + " ▾"
	p.Tools.Cells[phToolResults].Label = "Results: " + results + " ▾"
}

func (p *PolicyHistoryPanel) showPolicyMenu() {
	names := append([]string{""}, p.policies...)
	if p.policy != "" && !slices.Contains(names, p.policy) {
		names = append(names, p.policy)
	}
	p.Tools.ShowMenu(p.app.contextMenu, phToolPolicy, p.Bounds(), controls.ChoiceItems(names, p.policy,
		func(name string) string {
			return cmp.Or(name, allPolicies)
		}, p.ShowPolicy))
}

func (p *PolicyHistoryPanel) showResultsMenu() {
	p.Tools.ShowMenu(p.app.contextMenu, phToolResults, p.Bounds(), controls.ChoiceItems([]bool{false, true}, p.failedOnly,
		func(failed bool) string {
			if failed {
				return "Failed or not finished"
			}
			return "All"
		}, func(failed bool) {
			p.failedOnly = failed
			p.Load()
		}))
}

// ShowPolicy points the panel at one policy, or at all with an empty name.
func (p *PolicyHistoryPanel) ShowPolicy(name string) {
	p.policy = name
	p.Load()
}

// Load reads the history in the background.
func (p *PolicyHistoryPanel) Load() {
	p.labelTools()
	if !p.app.isConnected(p.conn) {
		p.entries, p.truncated = nil, false
		p.applyFilter()
		p.Grid.SetStatus("Not connected")
		return
	}
	ctx, seq := p.read.BeginTimeout(p.conn.Server.Context(), logReadTimeout)
	p.busy = true
	p.Grid.SetStatus("Reading policy history...")
	sc, policy, failedOnly := p.conn, p.policy, p.failedOnly
	// safegoRepair for LogViewer.Load's reason: a panic never reaches the callback
	// that clears busy, which gates the toolbar.
	p.app.safegoRepair("reading policy history", func() {
		if p.read.Done(seq) {
			p.busy = false
			p.Grid.SetStatus("Read stopped unexpectedly — see the log for details")
		}
	}, func() {
		h, err := readPolicyHistory(ctx, sc, policy, failedOnly)
		p.app.postAndWake(func() {
			if !p.read.Done(seq) {
				return
			}
			p.busy = false
			if h.policies != nil {
				p.policies = h.policies
			}
			p.entries, p.truncated = h.rows, h.truncated
			if err != nil {
				p.shown = nil
				p.Details.Invalidate()
				p.Grid.SetError(displayError(err))
				return
			}
			p.applyFilter()
		})
	})
}

// applyFilter rebuilds the grid from the rows holding the filter's text, dates
// aside, in any column.
func (p *PolicyHistoryPanel) applyFilter() {
	p.Details.Invalidate()
	needle := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	p.shown = nil
	var rows [][]string
	for _, r := range p.entries {
		if needle == "" || strings.Contains(strings.ToLower(strings.Join(r.cells[1:], "\n")), needle) {
			p.shown = append(p.shown, r)
			rows = append(rows, r.cells)
		}
	}
	p.Grid.SetData(policyHistoryColumns, rows)
	p.Details.Scroll = 0
	p.Grid.SetStatus(p.summary())
}

// summary is the status line. An empty history says why it may be empty: the
// server records passes only when told to.
func (p *PolicyHistoryPanel) summary() string {
	scope := allPolicies
	if p.policy != "" {
		scope = p.policy
	}
	switch {
	case len(p.entries) == 0 && p.failedOnly:
		return scope + " — no failures recorded"
	case len(p.entries) == 0:
		return scope + " — no evaluations recorded (passes are recorded only with Log on success, in Policy Management Properties)"
	}
	s := fmt.Sprintf("%s — %d results", scope, len(p.entries))
	if len(p.shown) != len(p.entries) {
		s = fmt.Sprintf("%s — %d of %d results match the filter", scope, len(p.shown), len(p.entries))
	}
	if p.truncated {
		s += " (the newest; the server has more)"
	}
	return s
}

func (p *PolicyHistoryPanel) selected() (policyHistoryRow, bool) {
	i := p.Grid.SelectedRow()
	if i < 0 || i >= len(p.shown) {
		return policyHistoryRow{}, false
	}
	return p.shown[i], true
}

func (p *PolicyHistoryPanel) export() {
	if len(p.shown) == 0 {
		p.app.setStatus("Nothing to export")
		return
	}
	p.app.exportRows("Export Policy History", "policy-history.txt", func() (string, int) { return p.exportText(), len(p.shown) })
}

// exportText renders the shown rows as the tab-separated file's contents.
func (p *PolicyHistoryPanel) exportText() string {
	var b strings.Builder
	b.WriteString(strings.Join(policyHistoryExportColumns, "\t"))
	b.WriteByte('\n')
	for _, r := range p.shown {
		b.WriteString(strings.Join(r.cells, "\t"))
		b.WriteByte('\n')
	}
	return b.String()
}

// showPolicyHistoryFor opens Policy History on sc for a policy, or for all with
// an empty name. One panel per server: another policy re-points it.
func (a *App) showPolicyHistoryFor(sc *db.ServerConn, policy string) {
	if !a.requireConn(sc) {
		return
	}
	idx := a.panels.FindIndex(func(p layout.Panel) bool {
		h, ok := p.(*PolicyHistoryPanel)
		return ok && h.conn == sc
	})
	if idx < 0 {
		h := NewPolicyHistoryPanel(a, sc, policy)
		idx = a.panels.AddPanel(h)
		h.Load()
	} else {
		a.panels.PanelAt(idx).(*PolicyHistoryPanel).ShowPolicy(policy)
	}
	a.panels.SetActiveIndex(idx)
	a.focusPanels()
}

// policyHistory is one read's result. policies is nil when they could not be
// read.
type policyHistory struct {
	policies  []string
	rows      []policyHistoryRow
	truncated bool
}

// readPolicyHistory runs on the read goroutine. The policies come first: the
// history is asked for by id, and the tree knows only names.
func readPolicyHistory(ctx context.Context, sc *db.ServerConn, policy string, failedOnly bool) (policyHistory, error) {
	var h policyHistory
	pm := sc.Server.Policies()
	policies, err := pm.Policies(ctx)
	if err != nil {
		return h, err
	}
	filter := gosmo.PolicyHistoryFilter{FailedOnly: failedOnly, Max: policyHistoryLimit}
	h.policies = make([]string, 0, len(policies))
	for _, p := range policies {
		h.policies = append(h.policies, p.Name)
		if p.Name == policy {
			filter.PolicyID = p.ID
		}
	}
	if policy != "" && filter.PolicyID == 0 {
		return h, fmt.Errorf("the policy %q no longer exists", policy)
	}
	evaluations, err := pm.History(ctx, filter)
	if err != nil {
		return h, err
	}
	targets, err := pm.HistoryDetails(ctx, filter)
	if err != nil {
		return h, err
	}
	h.truncated = len(evaluations) == policyHistoryLimit || len(targets) == policyHistoryLimit
	h.rows = policyHistoryRows(evaluations, targets, len(targets) == policyHistoryLimit)
	return h, nil
}
