package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// policy_editor.go is what New Policy and Policy Properties share: the check
// condition, its targets, the evaluation mode with the schedule and server
// restriction that depend on it, and the texts of the Description page. The
// targets' model is policy_targets.go.
//
// The check condition decides the facet, the facet the targets and modes, and
// the mode what else can be set. The lists report every item the arrow keys
// pass, so the editor keeps what the user chose and derives what is shown and
// written from it (effective): passing through a facet without On schedule, or
// through On demand, loses nothing.

// policyChoices is what the server offers the dialogs' lists.
type policyChoices struct {
	conditions []policyChoiceCondition // by name
	schedules  []*gosmo.Schedule
	// scheduleErr says why schedules is empty: a policy administrator need not
	// have an Agent role, and only On schedule needs the list.
	scheduleErr error
	// facet is the one New Policy was opened from, "" otherwise: checks lists
	// its conditions first.
	facet string
}

type policyChoiceCondition struct {
	*gosmo.PolicyCondition
	expr gosmo.PolicyExpr // nil when it does not parse
}

func fetchPolicyChoices(ctx context.Context, sc *db.ServerConn) (*policyChoices, error) {
	conditions, err := sc.Server.Policies().Conditions(ctx)
	if err != nil {
		return nil, err
	}
	ch := &policyChoices{}
	for _, c := range conditions {
		e, _ := c.ParseExpression()
		ch.conditions = append(ch.conditions, policyChoiceCondition{c, e})
	}
	ch.schedules, ch.scheduleErr = sc.Server.Schedules(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ch, nil
}

func (ch *policyChoices) condition(name string) (policyChoiceCondition, bool) {
	i := slices.IndexFunc(ch.conditions, func(c policyChoiceCondition) bool { return c.Name == name })
	if i < 0 {
		return policyChoiceCondition{}, false
	}
	return ch.conditions[i], true
}

// checks are the conditions a policy can check, by facet as in SSMS's tree,
// ch.facet's first. It leaves out SQL Server's own, except keep, and those on a facet with no known
// targets, which cannot be given an object set.
func (ch *policyChoices) checks(keep string) []string {
	var out []policyChoiceCondition
	for _, c := range ch.conditions {
		facet, ok := gosmo.PolicyFacetInfoByName(c.Facet)
		if c.Name == keep || ok && len(facet.Targets) > 0 && !c.IsSystem {
			out = append(out, c)
		}
	}
	rank := func(c policyChoiceCondition) int {
		if c.Facet == ch.facet {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b policyChoiceCondition) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)),
			cmp.Compare(strings.ToLower(policyFacetName(a.Facet)), strings.ToLower(policyFacetName(b.Facet))))
	})
	return conditionNames(out)
}

// restrictions are the conditions that can be a server restriction, SQL
// Server's own included.
func (ch *policyChoices) restrictions() []string {
	return conditionNames(slices.DeleteFunc(slices.Clone(ch.conditions), func(c policyChoiceCondition) bool {
		facet, ok := gosmo.PolicyFacetInfoByName(c.Facet)
		return !ok || !facet.CanRestrictServer
	}))
}

// filters are the conditions that can restrict a level of a target.
func (ch *policyChoices) filters(l gosmo.PolicyFacetTargetLevel) []string {
	return conditionNames(slices.DeleteFunc(slices.Clone(ch.conditions), func(c policyChoiceCondition) bool {
		return c.IsSystem || !l.Accepts(c.Facet, c.expr)
	}))
}

func conditionNames(cs []policyChoiceCondition) []string {
	names := make([]string, len(cs))
	for i, c := range cs {
		names[i] = c.Name
	}
	return names
}

// facetAbout says where ch.facet's conditions are in the list.
func (ch *policyChoices) facetAbout() string {
	name := policyFacetName(ch.facet)
	if !slices.ContainsFunc(ch.checks(""), func(n string) bool {
		c, _ := ch.condition(n)
		return c.Facet == ch.facet
	}) {
		return "There is none on " + name + " yet: New Condition on the facet creates one."
	}
	return "Those on " + name + " are listed first."
}

func (ch *policyChoices) schedule(uid string) *gosmo.Schedule {
	for _, s := range ch.schedules {
		if strings.EqualFold(s.UID, uid) {
			return s
		}
	}
	return nil
}

// scheduleLabel names a schedule in the list, with its id when another has the
// same name: msdb allows it.
func (ch *policyChoices) scheduleLabel(uid string) string {
	if uid == "" {
		return "<None>"
	}
	s := ch.schedule(uid)
	if s == nil {
		return "schedule " + uid
	}
	for _, other := range ch.schedules {
		if other != s && other.Name == s.Name {
			return fmt.Sprintf("%s (ID %d)", s.Name, s.ID)
		}
	}
	return s.Name
}

// policyPick is a drop-down whose items stand for values: a label need not be
// unique, and a condition may be called "Every".
type policyPick[T comparable] struct {
	*propsheet.SelectRow
	values []T
}

func newPolicyPick[T comparable](label string) *policyPick[T] {
	p := &policyPick[T]{SelectRow: propsheet.Select(label, nil, 0)}
	p.SetFitItems(true)
	return p
}

// set gives the list values and selects value, adding it when it is not one of
// them. Never call it from the row's own OnChange (docs/ui-rules.md).
func (p *policyPick[T]) set(values []T, label func(T) string, value T) {
	var none T
	i := slices.Index(values, value)
	switch {
	case i >= 0:
	case value == none:
		// First, or Down from "nothing chosen yet" would reach nothing.
		i, values = 0, slices.Insert(slices.Clone(values), 0, none)
	default:
		i, values = len(values), append(slices.Clone(values), value)
	}
	items := make([]string, len(values))
	for j, v := range values {
		items[j] = label(v)
	}
	p.values = values
	p.SetItems(items)
	p.SetSelected(i)
}

func (p *policyPick[T]) value() (v T) {
	if i := p.Selected(); i >= 0 && i < len(p.values) {
		return p.values[i]
	}
	return v
}

// policySettings is the policy's own row, without its texts.
type policySettings struct {
	condition string
	facet     string
	mode      gosmo.PolicyEvaluationMode
	enabled   bool
	schedule  string // schedule_uid
	root      string
}

func policyIsOnChange(m gosmo.PolicyEvaluationMode) bool {
	return m&(gosmo.PolicyOnChangePrevent|gosmo.PolicyOnChangeLogOnly) != 0
}

func policyIsOnSchedule(m gosmo.PolicyEvaluationMode) bool { return m&gosmo.PolicyOnSchedule != 0 }

// policyEditor edits the General page.
type policyEditor struct {
	choices *policyChoices

	cur, loaded policySettings // as chosen; see effective
	// targets are cur.facet's. byFacet keeps the other facets' while the check
	// condition is changed.
	targets, loadedTargets policyTargets
	byFacet                map[string]policyTargets

	check        *policyPick[string]
	enabled      *propsheet.CheckRow
	grid         *controls.DataGrid
	gridRow      *propsheet.GridRow
	which        *policyPick[string]
	targetsAbout *propsheet.NoteRow
	mode         *policyPick[gosmo.PolicyEvaluationMode]
	modeAbout    *propsheet.NoteRow
	schedule     *policyPick[string]
	occurs       *propsheet.StaticRow
	root         *policyPick[string]
}

// newPolicyEditor edits a policy with settings s and targets, or a new one with
// both zero.
func newPolicyEditor(choices *policyChoices, s policySettings, targets policyTargets) *policyEditor {
	ed := &policyEditor{choices: choices, cur: s, loaded: s,
		targets: targets, loadedTargets: targets.clone(), byFacet: map[string]policyTargets{}}

	ed.check = newPolicyPick[string]("Check condition")
	ed.check.SetOnChange(func(string) { ed.setCondition(ed.check.value()) })
	ed.enabled = propsheet.Check("Enabled", false)
	ed.enabled.SetOnChange(func(v bool) {
		ed.cur.enabled = v
		ed.enabled.SetChecked(v) // the grid row carries the dirt, for every row here
	})

	ed.grid = propsheet.NewCellToggleGrid(policyTargetColumns, 0,
		func() int { return len(ed.targets.lines()) }, ed.toggle,
		func() [][]string { return ed.targets.cells() })
	ed.grid.OnSelectRow = func(int) { ed.showWhich() }
	ed.gridRow = propsheet.NewGridRow(ed.grid, 9)
	ed.gridRow.DirtyFn = ed.dirty
	ed.gridRow.ValidateFn = ed.validate
	ed.gridRow.RevertFn = func() {
		ed.cur, ed.targets = ed.loaded, ed.loadedTargets.clone()
		clear(ed.byFacet)
		ed.showCheck()
		ed.showFacet()
	}
	ed.which = newPolicyPick[string]("Selected line applies to")
	ed.which.SetOnChange(func(string) {
		if l := ed.selectedLevel(); l != nil {
			l.condition = ed.which.value()
			redrawGrid(ed.grid, policyTargetColumns, ed.targets.cells())
		}
	})
	ed.targetsAbout = propsheet.DynamicNote("")

	ed.mode = newPolicyPick[gosmo.PolicyEvaluationMode]("Evaluation mode")
	ed.mode.SetOnChange(func(string) {
		ed.cur.mode = ed.mode.value()
		ed.showMode()
	})
	ed.modeAbout = propsheet.DynamicNote("")
	ed.schedule = newPolicyPick[string]("Schedule")
	ed.schedule.SetOnChange(func(string) {
		ed.cur.schedule = ed.schedule.value()
		ed.showOccurs()
	})
	ed.occurs = propsheet.Static("Schedule details", "")
	ed.root = newPolicyPick[string]("Server restriction")
	ed.root.SetOnChange(func(string) { ed.cur.root = ed.root.value() })
	for _, r := range []*propsheet.SelectRow{ed.check.SelectRow, ed.which.SelectRow, ed.mode.SelectRow, ed.schedule.SelectRow, ed.root.SelectRow} {
		r.SetDirtyTracked(false)
	}

	ed.showCheck()
	ed.showFacet()
	return ed
}

// rows are the editor's form rows, below the policy's name.
func (ed *policyEditor) rows() []propsheet.Row {
	return []propsheet.Row{
		ed.enabled,
		ed.check.SelectRow,
		propsheet.Section("Against targets"),
		ed.targetsAbout,
		ed.gridRow,
		ed.which.SelectRow,
		propsheet.Section("Evaluation"),
		ed.mode.SelectRow,
		ed.modeAbout,
		ed.schedule.SelectRow,
		ed.occurs,
		ed.root.SelectRow,
	}
}

func (ed *policyEditor) facet() *gosmo.PolicyFacetInfo {
	f, _ := gosmo.PolicyFacetInfoByName(ed.cur.facet)
	return f
}

// effective is s without what its facet and mode rule out, which the server
// would refuse: a mode the facet does not support, an enabled policy on demand,
// a schedule on any mode but On schedule, a server restriction on change.
func (ed *policyEditor) effective(s policySettings) policySettings {
	mode := s.mode
	f, known := gosmo.PolicyFacetInfoByName(s.facet)
	if known && !f.Supports(mode) && (s.facet != ed.loaded.facet || mode != ed.loaded.mode) {
		mode = gosmo.PolicyOnDemand
	}
	schedule, root := "", ""
	if policyIsOnSchedule(mode) {
		schedule = s.schedule
	}
	if !policyIsOnChange(mode) {
		root = s.root
	}
	return policySettings{condition: s.condition, facet: s.facet, mode: mode,
		enabled: s.enabled && mode != gosmo.PolicyOnDemand, schedule: schedule, root: root}
}

func (ed *policyEditor) setCondition(name string) {
	c, ok := ed.choices.condition(name)
	if !ok {
		return
	}
	ed.cur.condition = name
	if c.Facet == ed.cur.facet {
		return
	}
	ed.byFacet[ed.cur.facet] = ed.targets
	ed.cur.facet = c.Facet
	if ed.targets, ok = ed.byFacet[c.Facet]; !ok {
		ed.targets = newPolicyTargets(ed.facet())
	}
	ed.showFacet()
}

func (ed *policyEditor) showCheck() {
	label := func(name string) string {
		if c, ok := ed.choices.condition(name); ok {
			return policyFacetName(c.Facet) + ": " + name
		}
		return name
	}
	ed.check.set(ed.choices.checks(ed.loaded.condition), label, ed.cur.condition)
}

// showFacet shows what follows from the check condition.
func (ed *policyEditor) showFacet() {
	resetGrid(ed.grid, policyTargetColumns, ed.targets.cells(), 0)
	ed.showWhich()
	ed.showTargetsAbout()
	ed.mode.set(policyFacetModes(ed.facet()), gosmo.PolicyEvaluationMode.String, ed.effective(ed.cur).mode)
	ed.mode.SetEnabled(ed.cur.condition != "")
	ed.showMode()
}

func (ed *policyEditor) showTargetsAbout() {
	text := "The policy checks each kind of object ticked under Check."
	switch {
	case ed.cur.condition == "" && len(ed.check.values) <= 1:
		text = "There is no condition to check yet. Create one first: Conditions, New Condition."
	case ed.cur.condition == "":
		text = "Choose a check condition: its facet decides the targets."
		if ed.choices.facet != "" {
			text += " " + ed.choices.facetAbout()
		}
	case len(ed.targets) == 0:
		text = "This policy is stored without targets."
	case !ed.targets.anyOn():
		text = "Nothing is ticked under Check, so the policy checks nothing."
	}
	ed.targetsAbout.SetText(text)
}

func (ed *policyEditor) toggle(row int) {
	if l := ed.targets.lines()[row]; l.first {
		ed.targets[l.target].on = !ed.targets[l.target].on
		ed.showTargetsAbout()
	}
}

// selectedLevel is the level the grid's cursor is on, or nil.
func (ed *policyEditor) selectedLevel() *policyTargetLevel {
	lines, i := ed.targets.lines(), ed.grid.SelectedRow()
	if i < 0 || i >= len(lines) || lines[i].level < 0 {
		return nil
	}
	return &ed.targets[lines[i].target].levels[lines[i].level]
}

func (ed *policyEditor) showWhich() {
	l := ed.selectedLevel()
	ed.which.SetEnabled(l != nil)
	if l == nil {
		ed.which.values = nil
		ed.which.SetItems(nil)
		return
	}
	ed.which.set(append([]string{""}, ed.choices.filters(l.PolicyFacetTargetLevel)...),
		func(name string) string { return orDefault(name, policyEvery) }, l.condition)
}

// showMode shows what follows from the evaluation mode.
func (ed *policyEditor) showMode() {
	s := ed.effective(ed.cur)
	ed.enabled.SetChecked(s.enabled)
	ed.enabled.SetEnabled(s.mode != gosmo.PolicyOnDemand)

	about := ""
	switch {
	case s.mode == gosmo.PolicyOnDemand:
		about = "Evaluated only when someone asks for it. Such a policy cannot be enabled."
	case s.mode&gosmo.PolicyOnChangePrevent != 0:
		about = "While enabled, the server rolls back every change that violates the policy, whoever makes it."
	case policyIsOnChange(s.mode):
		about = "While enabled, the server records every change that violates the policy."
	case policyIsOnSchedule(s.mode):
		about = "While enabled, a SQL Server Agent job evaluates the policy and records the result."
	}
	if policyIsOnChange(s.mode) {
		about += " It cannot have a server restriction."
	}
	ed.modeAbout.SetText(about)

	uids := []string{""}
	for _, sch := range ed.choices.schedules {
		uids = append(uids, sch.UID)
	}
	ed.schedule.set(uids, ed.choices.scheduleLabel, s.schedule)
	ed.schedule.SetEnabled(policyIsOnSchedule(s.mode))
	ed.showOccurs()

	ed.root.set(append([]string{""}, ed.choices.restrictions()...),
		func(name string) string { return orDefault(name, "None") }, s.root)
	ed.root.SetEnabled(ed.cur.condition != "" && !policyIsOnChange(s.mode))
}

func (ed *policyEditor) showOccurs() {
	text := ""
	if s := ed.effective(ed.cur); policyIsOnSchedule(s.mode) {
		switch sch := ed.choices.schedule(s.schedule); {
		case sch != nil:
			text = sch.Description()
			if !sch.Enabled {
				text = "Never: the schedule is disabled. " + text
			}
		case ed.choices.scheduleErr != nil:
			text = "The schedules cannot be read: " + flattenLogText(ed.choices.scheduleErr.Error())
		case s.schedule == "":
			text = "Choose a schedule. SQL Server Agent, Schedules creates one."
		}
	}
	ed.occurs.SetValue(text)
}

func (ed *policyEditor) dirty() bool {
	return ed.effective(ed.cur) != ed.effective(ed.loaded) || !ed.targets.equal(ed.loadedTargets)
}

// validate refuses what the server would, and what it should: it takes a
// restriction Microsoft's library cannot read.
func (ed *policyEditor) validate() error {
	s := ed.effective(ed.cur)
	if s.condition == "" {
		return errors.New("choose a check condition")
	}
	if policyIsOnSchedule(s.mode) && s.schedule == "" {
		return errors.New("evaluation on schedule needs a schedule")
	}
	if !policyIsOnChange(s.mode) {
		return nil
	}
	// The server checks the unticked targets too.
	for _, t := range ed.targets {
		restricted := 0
		for _, l := range t.levels {
			if l.condition == "" {
				continue
			}
			restricted++
			if c, ok := ed.choices.condition(l.condition); ok && !l.AcceptsOnChange(c.expr) || restricted > 1 {
				return fmt.Errorf("%s cannot be restricted by %q: evaluation on change allows only a restriction of the database, by its name alone",
					l.Object, l.condition)
			}
		}
	}
	return nil
}

// request is a new policy as edited, without its name and texts.
func (ed *policyEditor) request() gosmo.CreatePolicyRequest {
	s := ed.effective(ed.cur)
	return gosmo.CreatePolicyRequest{Condition: s.condition, Facet: s.facet, Targets: ed.targets.specs(),
		EvaluationMode: s.mode, IsEnabled: s.enabled, ScheduleUID: s.schedule, RootCondition: s.root}
}

// changes is what was edited, for Policy.Alter.
func (ed *policyEditor) changes() gosmo.PolicyChanges {
	s, was := ed.effective(ed.cur), ed.effective(ed.loaded)
	var o gosmo.PolicyChanges
	if s.condition != was.condition {
		o.Condition = &s.condition
	}
	if s.mode != was.mode {
		o.EvaluationMode = &s.mode
	}
	if s.enabled != was.enabled {
		o.IsEnabled = &s.enabled
	}
	if s.schedule != was.schedule {
		o.ScheduleUID = &s.schedule
	}
	if s.root != was.root {
		o.RootCondition = &s.root
	}
	if s.facet != was.facet {
		o.Facet = s.facet
	}
	// The server checks an on-change policy's restrictions only as the levels
	// are written, so a change to such a mode writes them again.
	if o.Facet != "" || !ed.targets.equal(ed.loadedTargets) || o.EvaluationMode != nil && policyIsOnChange(s.mode) {
		o.Targets = ed.targets.specs()
	}
	return o
}

// policyTexts are the Description page's fields.
type policyTexts struct {
	category    *policyPick[string]
	description *propsheet.EditorRow
	helpText    *propsheet.TextRow
	helpLink    *propsheet.TextRow
}

// newPolicyTexts shows p's texts, a new policy's being empty.
func newPolicyTexts(p *gosmo.Policy, categories []*gosmo.PolicyCategory) *policyTexts {
	t := &policyTexts{
		category:    newPolicyPick[string]("Category"),
		description: policyDescriptionRow(p.Description),
		helpText:    propsheet.Text("Text to display", p.HelpText, 50),
		helpLink:    propsheet.Text("Address", p.HelpLink, 50),
	}
	names := []string{""}
	for _, c := range categories {
		names = append(names, c.Name)
	}
	t.category.set(names, func(name string) string { return orDefault(name, policyDefaultCategory) }, p.Category)
	// The procedures' parameters cut a longer text without a word.
	limit := func(r *propsheet.TextRow, n int) {
		r.ShowFromStart()
		r.SetValidate(func(v string) error {
			if got := len(utf16.Encode([]rune(v))); got > n {
				return fmt.Errorf("%s is %d characters long; the server keeps %d", strings.ToLower(r.Label()), got, n)
			}
			return nil
		})
	}
	limit(t.helpText, 4000)
	limit(t.helpLink, 2083)
	return t
}

func (t *policyTexts) rows() []propsheet.Row {
	return []propsheet.Row{
		t.category.SelectRow,
		t.description,
		propsheet.Section("Additional help hyperlink"),
		t.helpText,
		t.helpLink,
	}
}

func (t *policyTexts) changes() gosmo.PolicyChanges {
	var o gosmo.PolicyChanges
	if t.category.Dirty() {
		o.Category = new(t.category.value())
	}
	if t.description.Dirty() {
		o.Description = new(policyDescriptionValue(t.description))
	}
	if t.helpText.Dirty() {
		o.HelpText = new(t.helpText.Value())
	}
	if t.helpLink.Dirty() {
		o.HelpLink = new(t.helpLink.Value())
	}
	return o
}
