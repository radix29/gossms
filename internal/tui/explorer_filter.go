package tui

import (
	"fmt"
	"maps"
	"strings"
	"time"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
)

// explorer_filter.go is the model behind Object Explorer's folder filter (SSMS's
// "Filter Settings"): what a folder can be filtered on, how a criterion matches
// a child node, and where filtering happens. The editing dialog is in
// filter_dialog.go.
//
// A filter is applied at fetch time (fetchChildren for the tree, filterObjects
// for the Detail Browser's loaders), not draw time, so changing or clearing one
// always goes through a folder reload. See App.applyNodeFilter.

// filterPropID names one property a folder's children can be filtered on. Each
// maps to a field nodeData already carries, so matching needs no extra round
// trip.
type filterPropID int

const (
	fpName filterPropID = iota
	fpSchema
	fpCreationDate
	fpMemoryOptimized
)

// filterPropKind is a property's value type, deciding the operators offered and
// how its value text is compared.
type filterPropKind int

const (
	filterText filterPropKind = iota
	filterDate
	filterBool
)

// filterProp is one filterable property, as the dialog lists it.
type filterProp struct {
	id   filterPropID
	name string
	kind filterPropKind
}

// filterOp is one comparison a criterion makes.
type filterOp int

const (
	opContains filterOp = iota
	opNotContains
	opEquals
	opNotEquals
	opOn
	opBefore
	opAfter
)

var filterOpNames = map[filterOp]string{
	opContains:    "Contains",
	opNotContains: "Does not contain",
	opEquals:      "Equals",
	opNotEquals:   "Does not equal",
	opOn:          "On",
	opBefore:      "Before",
	opAfter:       "After",
}

func (o filterOp) String() string { return filterOpNames[o] }

// filterOps returns the operators offered for a property of this kind, in dialog
// order; the first is the default, matching SSMS.
func filterOps(kind filterPropKind) []filterOp {
	switch kind {
	case filterDate:
		return []filterOp{opEquals, opOn, opBefore, opAfter}
	case filterBool:
		return []filterOp{opEquals, opNotEquals}
	default:
		return []filterOp{opContains, opNotContains, opEquals, opNotEquals}
	}
}

// filterDateLayout is the one date format a Creation Date criterion accepts. The
// dialog validates it before a filter is built, so matchCriterion never sees a
// parse failure.
const filterDateLayout = "2006-01-02"

// filterProps returns the properties a folder of type t offers, or nil when the
// folder can't be filtered (also how callers decide whether to offer the Filter
// menu items).
//
// Limited to what the folder's own loader already fetches: SSMS offers Owner
// and Durability Type on Tables, but each would cost a per-table query here.
func filterProps(t NodeType) []filterProp {
	name := filterProp{id: fpName, name: "Name", kind: filterText}
	schema := filterProp{id: fpSchema, name: "Schema", kind: filterText}
	created := filterProp{id: fpCreationDate, name: "Creation Date", kind: filterDate}
	memOpt := filterProp{id: fpMemoryOptimized, name: "Is Memory Optimized", kind: filterBool}

	switch t {
	// The four sub-folders offer what Tables offers: each lists sys.tables narrowed
	// by a flag, so the same four properties are populated on every node.
	case NodeTables, NodeSystemTables, NodeFileTables, NodeExternalTables, NodeGraphTables:
		return []filterProp{name, schema, created, memOpt}
	case NodeViews, NodeSystemViews,
		NodeStoredProcedures, NodeSystemProcedures,
		NodeFunctions, NodeSystemFunctions, NodeExternalFunctions:
		return []filterProp{name, schema, created}
	case NodeSequences, NodeSynonyms:
		return []filterProp{name, schema}
	// sys.types records no creation date, so the three type folders backed by it
	// offer none: a Creation Date criterion would match on a zero time and reject
	// every row (see nodeData.CreateDate).
	case NodeUserDefinedDataTypes, NodeUserDefinedTableTypes, NodeUserDefinedTypes:
		return []filterProp{name, schema}
	case NodeXMLSchemaCollections, NodeRules, NodeDefaults:
		return []filterProp{name, schema, created}
	case NodeAssemblies:
		return []filterProp{name, created}
	// Plan guides and the external resource families are schema-less server-side
	// objects; sys.plan_guides is the only one of the four that records a creation
	// date.
	case NodePlanGuides:
		return []filterProp{name, created}
	case NodeSystemDataTypes, NodeExternalDataSources, NodeExternalFileFormats,
		NodeExternalLibraries:
		return []filterProp{name}
	// The six schemaless Service Broker families. None of their catalog views
	// records a creation date, so none offers one (it would match a zero time and
	// reject every row).
	case NodeMessageTypes, NodeContracts, NodeBrokerServices, NodeRoutes,
		NodeRemoteServiceBindings, NodeBrokerPriorities:
		return []filterProp{name}
	// Queues are the one schema-scoped Service Broker family: a sys.objects
	// row of type 'SQ'.
	case NodeBrokerQueues:
		return []filterProp{name, schema}
	case NodeDatabases, NodeSystemDatabases, NodeDatabaseSnapshots, NodeLogins:
		return []filterProp{name, created}
	// A Triggers folder hangs under one table or view, so every row shares that
	// object's schema: a Schema criterion matches all of them or none.
	case NodeTriggers,
		NodeUsers, NodeDatabaseRoles, NodeApplicationRoles, NodeSchemas, NodeServerRoles,
		NodePartitionFunctions, NodePartitionSchemes,
		NodeFullTextCatalogs, NodeFullTextStoplists, NodeSearchPropertyLists,
		NodeColumnMasterKeys, NodeColumnEncryptionKeys:
		return []filterProp{name}
	case NodeSecurityPolicies:
		return []filterProp{name, schema}
	// Facets offers none, as in SSMS; its labels are display names, not Name.
	case NodePolicies, NodeSystemPolicies, NodePolicyConditions, NodeSystemPolicyConditions:
		return []filterProp{name, created}
	case NodeCredentials, NodeAudits, NodeServerAuditSpecifications,
		NodeDatabaseAuditSpecifications, NodeDatabaseScopedCredentials,
		NodeServerTriggers, NodeDatabaseTriggers:
		return []filterProp{name, created}
	// sys.symmetric_keys is the one key-management view that records a creation
	// date.
	case NodeSymmetricKeys:
		return []filterProp{name, created}
	case NodeBackupDevices, NodeEndpoints, NodeCertificates, NodeAsymmetricKeys,
		NodeEventSessions,
		NodeResourcePools, NodeWorkloadGroups, NodeExternalResourcePools:
		// No Creation Date: none of sys.backup_devices, sys.endpoints,
		// sys.certificates, sys.asymmetric_keys, sys.server_event_sessions or the
		// resource_governor catalogs records one, so it would reject every row.
		return []filterProp{name}
	}
	return nil
}

// filterCriterion is one property/operator/value triple.
type filterCriterion struct {
	prop  filterProp
	op    filterOp
	value string
}

// nodeFilter is a folder's live filter. nil means unfiltered; criteria with an
// empty value are dropped on build, so a non-nil filter has at least one
// criterion.
type nodeFilter struct {
	criteria []filterCriterion
}

// active reports whether f filters anything; nil-safe, so callers can ask it of
// any folder node's Filter field.
func (f *nodeFilter) active() bool { return f != nil && len(f.criteria) > 0 }

// matches reports whether a child node passes every criterion (SSMS's AND
// semantics: each row narrows the folder further).
func (f *nodeFilter) matches(d nodeData) bool {
	if !f.active() {
		return true
	}
	for _, c := range f.criteria {
		if !matchCriterion(c, d) {
			return false
		}
	}
	return true
}

// summary renders the filter for the status line, e.g.
// `Name contains "cust", Schema equals "dbo"`.
func (f *nodeFilter) summary() string {
	if !f.active() {
		return ""
	}
	parts := slicex.Map(f.criteria, func(c filterCriterion) string {
		return fmt.Sprintf("%s %s %q", c.prop.name, strings.ToLower(c.op.String()), c.value)
	})
	return strings.Join(parts, ", ")
}

func matchCriterion(c filterCriterion, d nodeData) bool {
	switch c.prop.kind {
	case filterDate:
		return matchDate(c.op, d.CreateDate, c.value)
	case filterBool:
		return matchBool(c.op, filterBoolValue(c.prop.id, d), c.value)
	default:
		return matchText(c.op, filterTextValue(c.prop.id, d), c.value)
	}
}

// filterTextValue is the child node's value for a text property. Name is the
// bare, schema-free name, as elsewhere in the tree, so filtering on "Name"
// never matches the schema prefix the label carries.
func filterTextValue(id filterPropID, d nodeData) string {
	if id == fpSchema {
		return d.Schema
	}
	return d.Name
}

func filterBoolValue(id filterPropID, d nodeData) bool {
	if id == fpMemoryOptimized {
		return d.IsMemoryOptimized
	}
	return false
}

// matchText is gosmo.MatchText, the client-side twin of the clause pushdown
// sends, so the two halves of one filter cannot disagree on a name: case is
// ignored, and Equals/Not Equals ignore trailing spaces as SQL's `=` does.
// Comparing bytes hid `[Orders ]` from both "equals Orders" (the client
// dropped what the server returned) and "does not equal Orders" (the server
// never returned it). The typed value is trimmed, as pushdown trims it.
func matchText(op filterOp, got, want string) bool {
	top, ok := pushdownTextOp(op)
	if !ok {
		top = gosmo.TextContains
	}
	return gosmo.MatchText(top, got, strings.TrimSpace(want))
}

// matchDate compares by calendar day: a criterion is typed as a date, so
// "Equals 2026-08-13" means the whole day, not midnight. A node with no
// creation date never matches.
func matchDate(op filterOp, got time.Time, want string) bool {
	day, err := parseFilterDate(want)
	if err != nil || got.IsZero() {
		return false
	}
	gotDay := time.Date(got.Year(), got.Month(), got.Day(), 0, 0, 0, 0, time.UTC)
	switch op {
	case opBefore:
		return gotDay.Before(day)
	case opAfter:
		return gotDay.After(day)
	default: // opEquals, opOn
		return gotDay.Equal(day)
	}
}

// parseFilterDate parses a Creation Date criterion's value. Shared with the
// dialog, which rejects an unparseable one before a filter is built.
func parseFilterDate(s string) (time.Time, error) {
	return time.Parse(filterDateLayout, strings.TrimSpace(s))
}

func matchBool(op filterOp, got bool, want string) bool {
	b, err := parseFilterBool(want)
	if err != nil {
		return false
	}
	if op == opNotEquals {
		return got != b
	}
	return got == b
}

// parseFilterBool accepts the spellings a user is likely to type for a
// True/False criterion. Shared with the dialog, which rejects anything else.
func parseFilterBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "1":
		return true, nil
	case "false", "no", "0":
		return false, nil
	}
	return false, fmt.Errorf("expected True or False")
}

// filterChildren drops the children a folder's filter rejects. Container
// children ("System Views" inside Views, "System Databases" inside Databases)
// and error placeholders are always kept: the filter applies to a folder's
// objects, not its sub-folders, and hiding the error node would make a failed
// expand look empty.
func filterChildren(f *nodeFilter, children []*explorerNode) []*explorerNode {
	if !f.active() {
		return children
	}
	out := make([]*explorerNode, 0, len(children))
	for _, c := range children {
		if isContainerNode(c.data.Type) || c.data.Type == NodeError || f.matches(c.data) {
			out = append(out, c)
		}
	}
	return out
}

// filterObjects drops the objects a folder's filter rejects, given a function
// mapping one object to the nodeData fields the criteria read.
//
// The Detail Browser's half of the filter. Its loaders query gosmo directly,
// holding gosmo objects rather than *explorerNode, so they can't use
// filterChildren; filtering the collection before rows are built keeps a
// progressive loader's row indices lined up.
//
// Takes the filter, not the folder node: both halves run on a background
// loader goroutine while the UI goroutine writes node.data.Filter (see
// explorerNode.snapshot), so the caller reads it where that is safe.
func filterObjects[T any](f *nodeFilter, items []T, key func(T) nodeData) []T {
	if !f.active() {
		return items
	}
	out := make([]T, 0, len(items))
	for _, it := range items {
		if f.matches(key(it)) {
			out = append(out, it)
		}
	}
	return out
}

// folderRows builds a folder's Details grid: row gives each object's cells and
// its nodeData, which is appended to objs and is what the folder's filter is
// matched against. So the nodeData must carry every field the folder's filter
// offers (filterProps): one that leaves out CreateDate rejects every row.
func folderRows[T any](f *nodeFilter, items []T, objs *[]nodeData, row func(T) ([]string, nodeData)) [][]string {
	rows := make([][]string, 0, len(items))
	for _, it := range items {
		cells, obj := row(it)
		if f.active() && !f.matches(obj) {
			continue
		}
		rows = append(rows, cells)
		*objs = append(*objs, obj)
	}
	return rows
}

// filterKey identifies a filterable folder by what it is, not by the
// *explorerNode holding it, since disconnecting drops the subtree and
// reconnecting builds fresh nodes. Schema and table keep a table-scoped folder
// apart from the database-scoped folder of the same type, and one resource
// pool's Workload Groups folder apart from another's.
type filterKey struct {
	conn   string
	dbName string
	schema string
	table  string
	pool   string
	typ    NodeType
}

func newFilterKey(sc *dbconn.ServerConn, d nodeData) filterKey {
	table := d.TableName
	if table == "" && d.Type == NodeTriggers {
		table = d.Name
	}
	return filterKey{
		conn:   sysCompletionInventoryKey(sc.Opts),
		dbName: d.DBName,
		schema: d.Schema,
		table:  table,
		pool:   d.RGPool,
		typ:    d.Type,
	}
}

// rememberFilter records (nil f forgets) a folder's filter so a reconnect within
// the session comes back filtered, as SSMS does. Nothing is persisted.
func (a *App) rememberFilter(sc *dbconn.ServerConn, d nodeData, f *nodeFilter) {
	if sc == nil {
		return
	}
	a.filterMu.Lock()
	defer a.filterMu.Unlock()
	if !f.active() {
		delete(a.savedFilters, newFilterKey(sc, d))
		return
	}
	if a.savedFilters == nil {
		a.savedFilters = make(map[filterKey]*nodeFilter)
	}
	a.savedFilters[newFilterKey(sc, d)] = f
}

// filterOwner reports which remembered filters belong to folders under the
// object d: all of a database's or snapshot's, a table's or view's Triggers, a
// resource pool's Workload Groups. nil for an object with no such folder.
//
// Databases and pools compare under the server's collation. Schema and table
// compare exactly: their collation is the database's, which no node carries,
// and both sides are the catalog's own spelling.
func filterOwner(sc *dbconn.ServerConn, d nodeData) func(filterKey) bool {
	collation := serverCollation(sc)
	switch d.Type {
	case NodeDatabase, NodeDatabaseSnapshot:
		return func(k filterKey) bool { return k.dbName != "" && gosmo.SameName(collation, k.dbName, d.Name) }
	case NodeTable, NodeView:
		return func(k filterKey) bool {
			return k.table == d.Name && k.schema == d.Schema && gosmo.SameName(collation, k.dbName, d.DBName)
		}
	case NodeResourcePool:
		return func(k filterKey) bool { return k.pool != "" && gosmo.SameName(collation, k.pool, d.Name) }
	}
	return nil
}

// moveFilters takes the filters remembered under the object from to the name
// and schema it now has in to, after a rename or a move to another schema. Any
// already under to were left by an object that is gone, and are forgotten.
//
// Call it before the folder reload: the reload's loader reads them.
func (a *App) moveFilters(sc *dbconn.ServerConn, from, to nodeData) {
	owned := filterOwner(sc, from)
	if owned == nil {
		return
	}
	conn := sysCompletionInventoryKey(sc.Opts)
	stale := filterOwner(sc, to)
	a.filterMu.Lock()
	defer a.filterMu.Unlock()
	moved := make(map[filterKey]*nodeFilter)
	for k, f := range a.savedFilters {
		if k.conn != conn {
			continue
		}
		switch {
		case owned(k):
			delete(a.savedFilters, k)
			if from.Type == NodeDatabase {
				k.dbName = to.Name
			} else {
				k.schema, k.table = to.Schema, to.Name
			}
			moved[k] = f
		case stale(k):
			delete(a.savedFilters, k)
		}
	}
	maps.Copy(a.savedFilters, moved)
}

// forgetFilters drops the filters remembered under the dropped object d, or an
// object created later under its name would open filtered.
func (a *App) forgetFilters(sc *dbconn.ServerConn, d nodeData) {
	owned := filterOwner(sc, d)
	if owned == nil {
		return
	}
	conn := sysCompletionInventoryKey(sc.Opts)
	a.filterMu.Lock()
	defer a.filterMu.Unlock()
	maps.DeleteFunc(a.savedFilters, func(k filterKey, _ *nodeFilter) bool { return k.conn == conn && owned(k) })
}

// restoreFilters reattaches remembered filters to freshly loaded folder nodes.
// Called from fetchChildren on the loading goroutine, because a folder's filter
// must be in place before its children are fetched; restoring afterwards leaves
// the node labelled "(filtered)" over an unfiltered list.
func (a *App) restoreFilters(sc *dbconn.ServerConn, children []*explorerNode) {
	a.filterMu.Lock()
	defer a.filterMu.Unlock()
	if len(a.savedFilters) == 0 {
		return
	}
	for _, c := range children {
		if len(filterProps(c.data.Type)) == 0 {
			continue
		}
		if f, ok := a.savedFilters[newFilterKey(sc, c.data)]; ok {
			c.data.Filter = f
		}
	}
}

// applyNodeFilter installs f (nil to clear) on a folder node and reloads it.
// The reload applies the filter (fetchChildren filters the loader's result),
// and the rebuild repaints the "(filtered)" label suffix even while collapsed.
func (a *App) applyNodeFilter(node *explorerNode, f *nodeFilter) {
	if node == nil || node.Retired() {
		a.setStatus("Folder changed; reopen Filter Settings")
		return
	}
	if !a.requireConn(resolveConn(node)) {
		return
	}
	node.data.Filter = f
	a.rememberFilter(resolveConn(node), node.data, f)
	a.explorer.Reload(node)
	a.explorer.rebuild()
	if f.active() {
		a.setStatus(fmt.Sprintf("Filter applied to %s: %s", node.label, f.summary()))
		return
	}
	a.setStatus(fmt.Sprintf("Filter removed from %s", node.label))
}

// pushdown translates f into the server-side form, reporting false when any
// criterion cannot be expressed there.
//
// An optimisation only: filterChildren and filterObjects still run over the result
// and remain the authority on what a filter means. A translation can change a
// result only by narrowing *further* than the client pass, so every criterion here
// either matches the client's comparison exactly (case-insensitively, whole
// calendar days, values trimmed as matchText trims them) or is refused.
//
// A criterion whose value the client cannot parse is refused rather than dropped:
// dropping would send a wider filter (harmless), but refusing keeps both halves
// reading the same criterion list.
func (f *nodeFilter) pushdown() (gosmo.ObjectFilter, bool) {
	var out gosmo.ObjectFilter
	if !f.active() {
		return out, true
	}
	for _, c := range f.criteria {
		value := strings.TrimSpace(c.value)
		switch c.prop.kind {
		case filterDate:
			day, err := parseFilterDate(value)
			if err != nil {
				return gosmo.ObjectFilter{}, false
			}
			op, ok := pushdownDateOp(c.op)
			if !ok {
				return gosmo.ObjectFilter{}, false
			}
			out.Created = append(out.Created, gosmo.DateCriterion{Op: op, Day: day})
		case filterBool:
			b, err := parseFilterBool(value)
			if err != nil {
				return gosmo.ObjectFilter{}, false
			}
			if c.op == opNotEquals {
				b = !b
			}
			if c.prop.id != fpMemoryOptimized {
				return gosmo.ObjectFilter{}, false
			}
			out.MemoryOptimized = &b
		default:
			op, ok := pushdownTextOp(c.op)
			if !ok {
				return gosmo.ObjectFilter{}, false
			}
			crit := gosmo.TextCriterion{Op: op, Value: value}
			// Each property by name: a text property added later is not a Name, and pushing
			// it down as one would narrow by the wrong column.
			switch c.prop.id {
			case fpSchema:
				out.Schema = append(out.Schema, crit)
			case fpName:
				out.Name = append(out.Name, crit)
			default:
				return gosmo.ObjectFilter{}, false
			}
		}
	}
	return out, true
}

func pushdownTextOp(op filterOp) (gosmo.TextOp, bool) {
	switch op {
	case opContains:
		return gosmo.TextContains, true
	case opNotContains:
		return gosmo.TextNotContains, true
	case opEquals:
		return gosmo.TextEquals, true
	case opNotEquals:
		return gosmo.TextNotEquals, true
	}
	return 0, false
}

// pushdownDateOp maps the date operators. opEquals and opOn are the same
// comparison here as in matchDate (two spellings of one meaning).
func pushdownDateOp(op filterOp) (gosmo.DateOp, bool) {
	switch op {
	case opEquals, opOn:
		return gosmo.DateOn, true
	case opBefore:
		return gosmo.DateBefore, true
	case opAfter:
		return gosmo.DateAfter, true
	}
	return 0, false
}

// serverFilter is what a loader passes to a listing taking an ObjectFilter: f's
// translation, or an empty filter when it can't be pushed down, in which case
// the whole folder is read and filterChildren/filterObjects narrow it.
func serverFilter(f *nodeFilter) gosmo.ObjectFilter {
	out, ok := f.pushdown()
	if !ok {
		return gosmo.ObjectFilter{}
	}
	return out
}
