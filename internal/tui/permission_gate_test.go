package tui

import (
	"context"
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// probedConn returns a connection whose capability probe has run, with the
// named server and database permissions answered.
func probedConn(t *testing.T, dbName string, granted, denied, dbGranted, dbDenied []string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, capabilityResponses(true, granted, denied, dbGranted, dbDenied)...)
	sc.ProbeCapabilities(sc.Server.Context())
	if dbName != "" {
		sc.DatabaseCapabilities(context.Background(), dbName)
	}
	return sc
}

// TestAnActionIsWithheldOnlyOnAMeasuredDenial is the rule the whole gate layer
// rests on. Three of these four cases are "unknown" in some form, and every one
// of them must leave the action offered: gating on Has instead would empty the
// menus of a sysadmin whose probe timed out.
func TestAnActionIsWithheldOnlyOnAMeasuredDenial(t *testing.T) {
	denied := probedConn(t, "", nil, []string{"ALTER ANY LOGIN"}, nil, nil)
	if gate.Allows(denied, "", gate.AlterAnyLogin) {
		t.Error("an action was offered though the server denied the right it needs")
	}

	granted := probedConn(t, "", []string{"ALTER ANY LOGIN"}, nil, nil, nil)
	if !gate.Allows(granted, "", gate.AlterAnyLogin) {
		t.Error("an action was withheld from a login that holds the right")
	}

	// Never probed, and a right this instance does not define: both unknown.
	unprobed, _ := newGConn(t)
	if !gate.Allows(unprobed, "", gate.AlterAnyLogin) {
		t.Error("an unprobed connection lost an action — unknown must fail open")
	}
	if !gate.Allows(denied, "", gate.Right{Name: "NO SUCH PERMISSION"}) {
		t.Error("a permission this instance does not define was treated as a denial")
	}
	if gate.Allows(nil, "", gate.AlterAnyLogin) != true {
		t.Error("a nil connection withheld an action")
	}
}

// TestAnyOneRightIsEnough — the lists are alternatives, not a conjunction:
// dropping a database needs CONTROL on it *or* ALTER ANY DATABASE, and a login
// with the second must keep the item.
func TestAnyOneRightIsEnough(t *testing.T) {
	f := probedConn(t, "appdb", []string{"ALTER ANY DATABASE"}, nil, nil, []string{"CONTROL", "ALTER"})

	if !gate.Allows(f, "appdb", gate.ControlDB, gate.AlterAnyDatabase) {
		t.Error("withheld though one of the two rights is granted")
	}
	if gate.Allows(f, "appdb", gate.ControlDB, gate.AlterDatabase) {
		t.Error("offered though every right it names is denied")
	}
}

// TestAnInaccessibleDatabaseDeniesEveryDatabaseRight. Such a database answers
// "unknown" to every permission — there was nothing to ask inside it — and
// unknown fails open, which would leave Back Up and Delete offered on exactly
// the databases the login cannot open at all.
func TestAnInaccessibleDatabaseDeniesEveryDatabaseRight(t *testing.T) {
	sc, _ := newGConn(t, capabilityResponses(false, nil, nil, nil, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "backup_test")

	if gate.Allows(sc, "backup_test", gate.BackupDatabase) {
		t.Error("Back Up was offered on a database this login cannot open")
	}
	// And the fail-open value from a probe that never ran still fails open.
	if !gate.Allows(sc, "never_probed", gate.BackupDatabase) {
		t.Error("a database nobody has asked about lost an action")
	}
}

// TestADatabaseGateNeverProbes. Enabled predicates run while a menu is being
// drawn, on the UI goroutine; a probe there blocks the whole application on a
// slow server. The gate must read the cache and nothing else.
func TestADatabaseGateNeverProbes(t *testing.T) {
	sc, inst := newGConn(t, capabilityResponses(true, nil, nil, nil, []string{"BACKUP DATABASE"})...)
	sc.ProbeCapabilities(sc.Server.Context())

	before := inst.QueryCount()
	if !gate.Allows(sc, "appdb", gate.BackupDatabase) {
		t.Error("an unprobed database withheld an action")
	}
	if got := inst.QueryCount(); got != before {
		t.Errorf("the gate issued %d queries, want none", got-before)
	}
}

// TestGateKeepsTheExistingPredicate — "no rights" and "nothing selected" are
// both reasons to withhold, and neither may cancel the other out.
func TestGateKeepsTheExistingPredicate(t *testing.T) {
	f := probedConn(t, "", []string{"ALTER ANY LOGIN"}, nil, nil, nil)

	item := gate.Item(controls.MenuItem{Label: "New Login...", Enabled: func() bool { return false }},
		f, "", gate.AlterAnyLogin)
	if item.Enabled() {
		t.Error("gate discarded the predicate the item already had")
	}
}

// TestAWithheldItemSaysWhat. A disabled menu item cannot be selected or
// clicked, so there is no keypress left to answer with a status message — the
// note in the shortcut column is the only chance to say why.
func TestAWithheldItemSaysWhat(t *testing.T) {
	f := probedConn(t, "", nil, []string{"ALTER ANY LOGIN"}, nil, nil)

	item := gate.Item(controls.MenuItem{Label: "New Login..."}, f, "", gate.AlterAnyLogin)
	if !strings.Contains(item.Note, "ALTER ANY LOGIN") {
		t.Errorf("Note = %q, want the missing right named", item.Note)
	}
}

// TestAWithheldItemDoesNotBlameThePermissionForSomeoneElsesReason. gate ANDs
// its own predicate with whatever the item already had, so an item can be grey
// for a reason the note does not describe. Every AG replica menu is like this:
// the two failover items and Remove Replica carry Enabled: secondary, and on
// the primary they read "needs ALTER ANY AVAILABILITY GROUP" — a right a
// sysadmin holding it in full would go and ask for, to no effect.
func TestAWithheldItemDoesNotBlameThePermissionForSomeoneElsesReason(t *testing.T) {
	// Holds the right; withheld only by the item's own predicate.
	f := probedConn(t, "", []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil, nil)

	onPrimary := gate.Item(controls.MenuItem{
		Label:   "Fail Over to This Replica...",
		Enabled: func() bool { return false },
	}, f, "", gate.AlterAnyAG)

	if onPrimary.Enabled() {
		t.Fatal("the item's own predicate was discarded")
	}
	if onPrimary.NoteWhen == nil || onPrimary.NoteWhen() {
		t.Error("the permission note is shown on an item the permission does not withhold")
	}

	// The other direction: the right is denied and the item's own predicate is
	// satisfied, so the note is exactly the reason.
	denied := probedConn(t, "", nil, []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil)
	onSecondary := gate.Item(controls.MenuItem{
		Label:   "Fail Over to This Replica...",
		Enabled: func() bool { return true },
	}, denied, "", gate.AlterAnyAG)

	if onSecondary.Enabled() {
		t.Fatal("the gate did not withhold an action whose right is denied")
	}
	if onSecondary.NoteWhen == nil || !onSecondary.NoteWhen() {
		t.Error("the permission note is withheld on an item the permission is withholding")
	}
}

// TestTheActivityMonitorGateReadsTheConnectionItWouldOpen. The Tools menu item
// and the toolbar button both name no connection: showActivityMonitor resolves
// one with connOrFirst, which falls back to connections[0] when the Object
// Explorer has no selection. The gate read selectedServerConn instead, which
// is nil in exactly that state — so with nothing selected the item was offered
// on a fail-open nil while the action went to a connection whose right is
// denied, and the user got the server's refusal instead of a grey item.
func TestTheActivityMonitorGateReadsTheConnectionItWouldOpen(t *testing.T) {
	a := newTestApp()
	// Not addTestConn: registering a root selects it, and the state this is
	// about is a connection open with nothing selected in the tree.
	denied := probedConn(t, "", nil,
		[]string{"VIEW SERVER STATE", "VIEW SERVER PERFORMANCE STATE", "VIEW SERVER SECURITY STATE"},
		nil, nil)
	a.connections = append(a.connections, denied)

	if a.explorer.Selected() != nil {
		t.Fatal("the fixture selected a node; this test is about nothing being selected")
	}
	if got := a.activeServerConn(); got != denied {
		t.Fatalf("activeServerConn = %v, want the connection connOrFirst would return", got)
	}

	// Through the real predicates, not gate.Allows directly: the bug was in
	// which connection these two hand it, so a test that picks the connection
	// itself cannot see it.
	if item := menuItemLabelled(t, a.buildMenus(), "Tools", "Activity Monitor"); item.enabledNow() {
		t.Error("the Tools menu offers Activity Monitor on a connection the server has refused")
	}
	if btn := toolbarButtonTipped(t, a.buildToolbar(), "Activity Monitor"); btn.enabledNow() {
		t.Error("the toolbar offers Activity Monitor on a connection the server has refused")
	}

	// The gate and the action must not be able to drift apart again.
	if a.connOrFirst() != a.activeServerConn() {
		t.Error("the action's target and the gate's target are different connections")
	}
}

// menuItemLabelled finds one item by menu header and label.
func menuItemLabelled(t *testing.T, menus []controls.Menu, menu, label string) gatedItem {
	t.Helper()
	for _, m := range menus {
		if m.Label != menu {
			continue
		}
		for _, it := range m.Items {
			if it.Label == label {
				return gatedItem{it.Enabled}
			}
		}
	}
	t.Fatalf("no %q item in the %q menu", label, menu)
	return gatedItem{}
}

// toolbarButtonTipped finds one toolbar button by its tooltip.
func toolbarButtonTipped(t *testing.T, buttons []controls.ToolbarButton, tooltip string) gatedItem {
	t.Helper()
	for _, b := range buttons {
		if b.Tooltip == tooltip {
			return gatedItem{b.Enabled}
		}
	}
	t.Fatalf("no toolbar button tooltipped %q", tooltip)
	return gatedItem{}
}

// gatedItem is whichever of the two carries the predicate under test.
type gatedItem struct{ enabled func() bool }

func (g gatedItem) enabledNow() bool { return g.enabled == nil || g.enabled() }

// TestActiveServerConnDoesNotTouchTheStatusBar. It is called from an Enabled
// predicate, which runs while a menu is being drawn — connOrFirst reports a
// missing connection there, and doing that on every frame would overwrite
// whatever the status bar was saying.
func TestActiveServerConnDoesNotTouchTheStatusBar(t *testing.T) {
	a := newTestApp()
	a.setStatus("something the user needs to read")

	if got := a.activeServerConn(); got != nil {
		t.Fatalf("activeServerConn = %v with nothing connected, want nil", got)
	}
	if a.statusText != "something the user needs to read" {
		t.Errorf("statusText = %q: the gate overwrote the status bar", a.statusText)
	}

	// connOrFirst is the arm that does report it, and still must.
	if a.connOrFirst() != nil || a.statusText != notConnectedMessage {
		t.Errorf("connOrFirst left statusText = %q, want %q", a.statusText, notConnectedMessage)
	}
}

// TestRequiresTextNamesTheRoleToo, because "ALTER SETTINGS" is not what an
// administrator grants — serveradmin is.
func TestRequiresTextNamesTheRoleToo(t *testing.T) {
	got := gate.RequiresText(gate.AlterSettings)
	for _, want := range []string{"ALTER SETTINGS", "serveradmin"} {
		if !strings.Contains(got, want) {
			t.Errorf("gate.RequiresText = %q, want it to mention %q", got, want)
		}
	}
	if got := gate.RequiresText(gate.ControlDB, gate.AlterAnyDatabase); !strings.Contains(got, " or ") {
		t.Errorf("gate.RequiresText = %q, want alternatives joined with \"or\"", got)
	}
}

// TestRequiresTextNamesEachRoleOnce: the alternatives for one action mostly
// share a role, and repeating it made three things to ask for read as six.
func TestRequiresTextNamesEachRoleOnce(t *testing.T) {
	got := gate.RequiresText(gate.DatabaseWriteRights()...)
	want := "Requires ALTER, CONTROL or ALTER ANY DATABASE (db_owner, dbcreator)."
	if got != want {
		t.Errorf("gate.RequiresText = %q, want %q", got, want)
	}
	if strings.Count(got, "db_owner") != 1 {
		t.Errorf("gate.RequiresText = %q, want db_owner named once", got)
	}
}

// TestRequiresTextKeepsARolelessRightOutOfTheRoleClause. A schema-scoped ALTER
// is granted on the schema and no role carries it, so listing it inside the
// parenthesised roles would send the user after a role that does not confer it.
func TestRequiresTextKeepsARolelessRightOutOfTheRoleClause(t *testing.T) {
	got := gate.RequiresText(objectOpRights(NodeTable)...)
	want := "Requires ALTER, CONTROL or ALTER ANY SCHEMA (db_owner, db_ddladmin) " +
		"or ALTER on the object's schema or ALTER on the object itself."
	if got != want {
		t.Errorf("gate.RequiresText = %q, want %q", got, want)
	}
	// Alone, each is the whole sentence — no empty parentheses, no stray "or".
	if got, want := gate.RequiresText(gate.AlterOnSchema), "Requires ALTER on the object's schema."; got != want {
		t.Errorf("gate.RequiresText = %q, want %q", got, want)
	}
	if got, want := gate.RequiresText(gate.AlterOnObject), "Requires ALTER on the object itself."; got != want {
		t.Errorf("gate.RequiresText = %q, want %q", got, want)
	}
}

// TestRequiresTextFitsTheReadOnlyBanner. The banner is one line on an 80-column
// terminal's dialog, and the sentence is appended to a 51-character prefix.
func TestRequiresTextFitsTheReadOnlyBanner(t *testing.T) {
	// Only what a page's requires list actually carries: a context menu's
	// rights never reach the banner, they become gateOn's short Note.
	for _, rights := range [][]gate.Right{
		gate.DatabaseWriteRights(),
		{gate.ControlServer},
		{gate.AlterAnyLogin, gate.AlterAnyServerRole},
	} {
		if n := len(readOnlyBannerPrefix + gate.RequiresText(rights...)); n > 120 {
			t.Errorf("banner for %v is %d columns, want <= 120", rights, n)
		}
	}

	// The two sets that cannot fit one line, and are allowed not to. A page
	// gated on either names five alternatives or spells out two msdb
	// memberships, and dropping any of them would send a reader after a
	// permission that is not the one they can actually be granted. The note
	// wraps — gate.ObjectWriteRights() takes three lines in Table Properties'
	// ~83-column form, verified live — so the cost is vertical space. The cap
	// is here because propsheet's Shrinkable clips a note's *trailing* lines
	// when the form is tight, and those are the lines carrying the permission
	// names; the first line, which says the page is read-only at all, always
	// survives.
	for _, rights := range [][]gate.Right{gate.ObjectWriteRights(), gate.AgentWriteRights()} {
		if n := len(readOnlyBannerPrefix + gate.RequiresText(rights...)); n > 200 {
			t.Errorf("banner for %v is %d columns, want <= 200", rights, n)
		}
	}
}

// -- the read-only Properties page -------------------------------------------

// TestPageReadOnlyReasonNamesTheRight, and stays silent whenever the answer
// was not measured.
func TestPageReadOnlyReasonNamesTheRight(t *testing.T) {
	ctx := context.Background()

	denied := probedConn(t, "", nil, []string{"ALTER SETTINGS"}, nil, nil)
	page := withRequires(propPage{title: "Memory"}, "", gate.AlterSettings)
	got := pageReadOnlyReason(ctx, denied, page)
	if !strings.Contains(got, "ALTER SETTINGS") {
		t.Errorf("reason = %q, want the right named", got)
	}

	granted := probedConn(t, "", []string{"ALTER SETTINGS"}, nil, nil, nil)
	if got := pageReadOnlyReason(ctx, granted, page); got != "" {
		t.Errorf("reason = %q for a login that holds the right, want none", got)
	}

	unprobed, _ := newGConn(t)
	if got := pageReadOnlyReason(ctx, unprobed, page); got != "" {
		t.Errorf("reason = %q without a probe, want none — unknown must fail open", got)
	}

	if got := pageReadOnlyReason(ctx, denied, propPage{title: "General"}); got != "" {
		t.Errorf("reason = %q for a page that declares no rights, want none", got)
	}
}

// TestADatabasePageIsReadOnlyOnAnInaccessibleDatabase. Database Properties
// opens on one and every read fails; leaving Apply live on top of that is the
// worst combination on offer.
func TestADatabasePageIsReadOnlyOnAnInaccessibleDatabase(t *testing.T) {
	sc, _ := newGConn(t, capabilityResponses(false, nil, []string{"ALTER ANY DATABASE"}, nil, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())

	page := withRequires(propPage{title: "Options"}, "backup_test", gate.DatabaseWriteRights()...)
	if got := pageReadOnlyReason(context.Background(), sc, page); got == "" {
		t.Error("a page on a database this login cannot open is still writable")
	}

	// The server-scope alternative genuinely does apply to a database the
	// login cannot connect to — ALTER DATABASE ... SET OFFLINE needs no
	// CONNECT — so holding it must keep the page writable.
	held, _ := newGConn(t, capabilityResponses(false, []string{"ALTER ANY DATABASE"}, nil, nil, nil)...)
	held.ProbeCapabilities(held.Server.Context())
	if got := pageReadOnlyReason(context.Background(), held, page); got != "" {
		t.Errorf("reason = %q though the login holds ALTER ANY DATABASE", got)
	}
}

// -- the menus themselves ----------------------------------------------------

// gatedLabels returns the labels of the items in items that are enabled right
// now, and of those that are not.
func gatedLabels(items []controls.MenuItem) (on, off []string) {
	for _, it := range items {
		if it.Divider {
			continue
		}
		if it.Enabled == nil || it.Enabled() {
			on = append(on, it.Label)
		} else {
			off = append(off, it.Label)
		}
	}
	return on, off
}

// TestADatabaseMenuWithholdsTheWritesTheLoginCannotDo is the wiring test: the
// helpers above prove the predicate, this proves it is actually attached.
// Right-clicking a database a login can only read offered Back Up, Restore,
// Take Offline, Rename and Delete, every one of which fails at the server.
func TestADatabaseMenuWithholdsTheWritesTheLoginCannotDo(t *testing.T) {
	a := newTestApp()
	sc := probedConn(t, "appdb", nil,
		[]string{"ALTER ANY DATABASE", "CREATE ANY DATABASE"},
		nil, []string{"BACKUP DATABASE", "ALTER", "CONTROL", "ALTER ANY SCHEMA"})
	node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", DBState: "ONLINE", conn: sc}}

	on, off := gatedLabels(a.contextMenuItemsForNode(node))
	for _, want := range []string{"Back Up Database...", "Restore Database...", "Take Database Offline"} {
		if !slices.Contains(off, want) {
			t.Errorf("%q is still offered to a login denied every right it needs", want)
		}
	}
	// Reading is untouched.
	for _, want := range []string{"New Query", "View Backup History", "Script Database Security", "Properties..."} {
		if !slices.Contains(on, want) {
			t.Errorf("%q was withheld, and it only reads", want)
		}
	}
}

// TestADatabaseMenuKeepsEverythingForAnAdministrator is the other direction,
// and the one a too-eager gate fails.
func TestADatabaseMenuKeepsEverythingForAnAdministrator(t *testing.T) {
	a := newTestApp()
	sc := probedConn(t, "appdb",
		[]string{"ALTER ANY DATABASE", "CREATE ANY DATABASE", "CONTROL SERVER"}, nil,
		[]string{"BACKUP DATABASE", "ALTER", "CONTROL"}, nil)
	node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", DBState: "ONLINE", conn: sc}}
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.session, qp.database = sc, new(query.Session), "master"
	a.panels.AddPanel(qp)

	_, off := gatedLabels(a.contextMenuItemsForNode(node))
	if len(off) != 0 {
		t.Errorf("items withheld from a login that holds every right: %v", off)
	}
}

// TestTheLoginsFolderWithholdsNewLogin covers the server scope, which needs no
// cache priming at all.
func TestTheLoginsFolderWithholdsNewLogin(t *testing.T) {
	a := newTestApp()
	denied := probedConn(t, "", nil, []string{"ALTER ANY LOGIN"}, nil, nil)
	node := &explorerNode{label: "Logins", data: nodeData{Type: NodeLogins, conn: denied}}

	_, off := gatedLabels(a.contextMenuItemsForNode(node))
	if !slices.Contains(off, "New Login...") {
		t.Error("New Login... is offered to a login without ALTER ANY LOGIN")
	}

	granted := probedConn(t, "", []string{"ALTER ANY LOGIN"}, nil, nil, nil)
	node.data.conn = granted
	if on, _ := gatedLabels(a.contextMenuItemsForNode(node)); !slices.Contains(on, "New Login...") {
		t.Error("New Login... was withheld from a securityadmin")
	}
}

// TestAnAlternateSatisfiesADatabaseRight. Every database-scope right declared
// today has an empty alt, so this exercises the branch with a local literal —
// the case it guards against is the next 2022-style permission split landing at
// database scope, which would otherwise be honoured at server scope and
// silently ignored here.
//
// The alternate has to be a name gosmo actually probes at database scope
// (permission_gate_names_test.go says why), so BACKUP LOG stands in for the
// narrower half of a split BACKUP DATABASE.
func TestAnAlternateSatisfiesADatabaseRight(t *testing.T) {
	split := gate.Right{Name: "BACKUP DATABASE", Role: "db_backupoperator", DB: true,
		Alt: []string{"BACKUP LOG"}}

	// The named right is denied and the alternate granted: the login can still
	// do the thing, so the action stays.
	holdsAlt := probedConn(t, "appdb", nil, nil, []string{"BACKUP LOG"}, []string{"BACKUP DATABASE"})
	if !gate.Allows(holdsAlt, "appdb", split) {
		t.Error("an action was withheld from a login holding the alternate permission")
	}

	// Both denied — the alternates must not turn the gate into a no-op.
	holdsNeither := probedConn(t, "appdb", nil, nil, nil, []string{"BACKUP DATABASE", "BACKUP LOG"})
	if gate.Allows(holdsNeither, "appdb", split) {
		t.Error("an action was offered though the named right and its alternate are both denied")
	}

	// Accessibility outranks the alternate: an inaccessible database answered
	// nothing at all, so an unknown alternate must not reopen what Permits
	// closed on the named right.
	sc, _ := newGConn(t, capabilityResponses(false, nil, nil, nil, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")
	if gate.Allows(sc, "appdb", split) {
		t.Error("an alternate permission reopened an action on a database the login cannot open")
	}
}

// schemaProbedConn is probedConn for a login whose only rights are on schemas:
// nothing at server scope, nothing database-wide, ALTER on the schemas named.
func schemaProbedConn(t *testing.T, dbName string, schemaGranted, schemaDenied []string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, capabilityResponsesWithSchemas(true, nil, nil, nil,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"}, schemaGranted, schemaDenied)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), dbName)
	return sc
}

// TestAlterOnOneSchemaKeepsTheObjectOpsInThatSchema. The gap this closes: a
// login granted ALTER on one schema holds no database-wide permission at all,
// so every right the object-ops gate used to ask about reads as denied and
// Rename/Move/Delete disappeared from objects the server would have let it
// rename. The other half matters as much — the items must still go on an
// object in a schema it was not granted.
func TestAlterOnOneSchemaKeepsTheObjectOpsInThatSchema(t *testing.T) {
	sc := schemaProbedConn(t, "appdb", []string{"Sales"}, []string{"dbo"})
	rights := objectOpRights(NodeTable)

	if !gate.AllowsOn(sc, "appdb", "Sales", "Orders", rights...) {
		t.Error("an object in the granted schema lost its Rename/Move/Delete")
	}
	if gate.AllowsOn(sc, "appdb", "dbo", "Orders", rights...) {
		t.Error("an object in a schema the login has no ALTER on kept them")
	}
	// A schema nobody probed is unknown, and unknown fails open.
	if !gate.AllowsOn(sc, "appdb", "Archive", "Orders", rights...) {
		t.Error("an unprobed schema withheld the items — unknown must fail open")
	}
	// And a database-wide right still answers on its own, with no schema.
	wide := probedConn(t, "appdb", nil, nil, []string{"ALTER"}, nil)
	if !gate.AllowsOn(wide, "appdb", "dbo", "Orders", rights...) {
		t.Error("a database-wide ALTER stopped permitting the object ops")
	}
}

// TestASchemaScopedRightGrantsNothingWithoutASchema. A schema-scoped right is
// asked about only when the caller says which schema; with none it must add
// nothing — neither withholding what the database-wide rights allow, nor
// offering what they deny.
func TestASchemaScopedRightGrantsNothingWithoutASchema(t *testing.T) {
	sc := schemaProbedConn(t, "appdb", []string{"Sales"}, nil)

	if gate.Allows(sc, "appdb", gate.AlterOnSchema) {
		t.Error("a schema-scoped right answered yes with no schema to ask about")
	}
	if gate.AllowsOn(sc, "", "Sales", "Orders", gate.AlterOnSchema) {
		t.Error("a schema-scoped right answered yes with no database to ask in")
	}
}

// TestObjectOpsOnASchemaNodeIgnoreItsOwnName. ALTER on a schema does not
// permit dropping or renaming the schema itself — that is CONTROL on it, or
// ALTER ANY SCHEMA. Answering with the node's own name would offer three items
// the server then refuses.
func TestObjectOpsOnASchemaNodeIgnoreItsOwnName(t *testing.T) {
	schemaNode := &explorerNode{data: nodeData{Type: NodeSchema, Name: "Sales", Schema: "Sales", DBName: "appdb"}}
	if got := objectOpSchema(schemaNode); got != "" {
		t.Errorf("objectOpSchema on a schema node = %q, want \"\"", got)
	}
	table := &explorerNode{data: nodeData{Type: NodeTable, Name: "Orders", Schema: "Sales", DBName: "appdb"}}
	if got := objectOpSchema(table); got != "Sales" {
		t.Errorf("objectOpSchema on a table = %q, want its schema", got)
	}
}

// TestTheMenuItemsThemselvesFollowTheSchemaGrant — through objectOpsMenuItems,
// not gate.AllowsOn: the gate is only useful if the items the tree builds ask
// about the schema the node is in, and a builder that passed "" would pass
// every test above.
//
// Move to Schema is left out: ALTER on the source schema permits the rename
// and the drop and is refused the transfer (Msg 15151, probed on win10cli
// 2026-09-17), so it is the one item a schema grant does not answer for. Its
// table is TestTheClassOneTransferGateMatchesWhatTheServerAllowed.
func TestTheMenuItemsThemselvesFollowTheSchemaGrant(t *testing.T) {
	sc := schemaProbedConn(t, "appdb", []string{"Sales"}, []string{"dbo"})
	a := &App{}

	for _, tt := range []struct {
		schema string
		want   bool
	}{{"Sales", true}, {"dbo", false}} {
		node := &explorerNode{data: nodeData{
			Type: NodeTable, Name: "Orders", Schema: tt.schema, DBName: "appdb", conn: sc,
		}}
		items := a.objectOpsMenuItems(node)
		if len(items) == 0 {
			t.Fatalf("schema %s: a table offered no object-ops items at all", tt.schema)
		}
		for _, it := range items {
			if it.Label == "Move to Schema..." {
				continue // asks CONTROL on the object; see the comment above
			}
			if got := it.Enabled == nil || it.Enabled(); got != tt.want {
				t.Errorf("schema %s: %q enabled = %v, want %v", tt.schema, it.Label, got, tt.want)
			}
		}
	}
}

// TestAnInaccessibleDatabaseWithholdsTheSchemaScopedRightToo. A database the
// login cannot open answers unknown for every schema, because there was
// nothing inside it to ask — and unknown fails open everywhere else. The
// accessibility fold is what stops Rename/Move/Delete being offered on the
// objects of a database that cannot even be connected to; the schema-scoped
// right needs it as much as the database-wide ones do.
func TestAnInaccessibleDatabaseWithholdsTheSchemaScopedRightToo(t *testing.T) {
	sc, _ := newGConn(t, capabilityResponsesWithSchemas(false, nil, nil, nil, nil, nil, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "shut")

	if gate.AllowsOn(sc, "shut", "Sales", "Orders", gate.AlterOnSchema) {
		t.Error("a schema-scoped right was allowed in a database the login cannot open")
	}
	if gate.AllowsOn(sc, "shut", "Sales", "Orders", objectOpRights(NodeTable)...) {
		t.Error("the object ops were offered in a database the login cannot open")
	}
}

// agentConn returns a connection whose server probe has run and whose msdb
// probe has answered the given role memberships.
func agentConn(t *testing.T, granted, denied, roleIn, roleNotIn []string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, capabilityResponsesWithRoles(true, granted, denied, roleIn, roleNotIn)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "msdb")
	return sc
}

// TestAnUnprobedMsdbKeepsEverySQLAgentAction is the case a membership right
// exists to get right, and the only one the permission rights cannot fail on.
//
// InRole answers false for a role that was never asked about exactly as it
// does for one the login is not in. Believing that false would withhold New
// Job, New Schedule, New Alert and New Operator from every login on every
// connection whose msdb probe had not landed — including the sysadmin's, since
// a sysadmin is not a member of any SQLAgent* role either (verified live
// 2026-08-27). Only gosmo's DatabaseCapabilities.Probed separates the two.
func TestAnUnprobedMsdbKeepsEverySQLAgentAction(t *testing.T) {
	// Probed at server scope and denied everything there, so nothing but the
	// membership rights can be what keeps the action.
	sc, _ := newGConn(t, capabilityResponses(true, nil, []string{"CONTROL SERVER"}, nil, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())

	if !gate.Allows(sc, "", gate.AgentWriteRights()...) {
		t.Error("a connection whose msdb probe has not run lost every SQL Agent action")
	}
	if !gate.Allows(nil, "", gate.AgentWriteRights()...) {
		t.Error("a nil connection withheld the SQL Agent actions")
	}
}

// TestSQLAgentActionsFollowMsdbRoleMembership. The narrowest role is the whole
// test: IS_ROLEMEMBER resolves the nesting, so a member of
// SQLAgentOperatorRole reads 1 for SQLAgentUserRole (verified live
// 2026-08-27), and Reader/Operator need no separate check.
func TestSQLAgentActionsFollowMsdbRoleMembership(t *testing.T) {
	in := agentConn(t, nil, []string{"CONTROL SERVER"},
		[]string{"SQLAgentUserRole"}, []string{"db_owner"})
	if !gate.Allows(in, "", gate.AgentWriteRights()...) {
		t.Error("a member of SQLAgentUserRole was refused the SQL Agent actions")
	}

	out := agentConn(t, nil, []string{"CONTROL SERVER"},
		nil, []string{"SQLAgentUserRole", "db_owner"})
	if gate.Allows(out, "", gate.AgentWriteRights()...) {
		t.Error("a login in no msdb Agent role kept the SQL Agent actions")
	}

	owner := agentConn(t, nil, []string{"CONTROL SERVER"},
		[]string{"db_owner"}, []string{"SQLAgentUserRole"})
	if !gate.Allows(owner, "", gate.AgentWriteRights()...) {
		t.Error("msdb db_owner was refused the SQL Agent actions")
	}
}

// TestASysadminKeepsTheSQLAgentActions. A sysadmin maps to dbo, and dbo is a
// member of no SQLAgent* role — IS_ROLEMEMBER answered 0 for all three on the
// live instance. The set carries CONTROL SERVER for exactly this login, and
// without it the gate would withhold the Agent actions from the one user who
// certainly may perform them.
func TestASysadminKeepsTheSQLAgentActions(t *testing.T) {
	sc := agentConn(t, []string{"CONTROL SERVER"}, nil,
		nil, []string{"SQLAgentUserRole", "db_owner"})
	if !gate.Allows(sc, "", gate.AgentWriteRights()...) {
		t.Error("a sysadmin lost the SQL Agent actions to its own msdb role membership")
	}
}

// TestTheSQLAgentMenusFollowTheGate drives the menus themselves rather than
// gate.Allows, because a gate that is never wired to an item withholds
// nothing and every test above still passes.
func TestTheSQLAgentMenusFollowTheGate(t *testing.T) {
	items := []struct {
		nodeType NodeType
		label    string
	}{
		{NodeAgentUserJobs, "New Job..."},
		{NodeAgentSchedules, "New Schedule..."},
		{NodeAgentEventAlerts, "New Alert..."},
		{NodeAgentOperators, "New Operator..."},
		// The leaves' writes (R6). A node's IsEnabled is false here, so the
		// toggle reads "Enable …".
		{NodeAgentJob, "Start Job"},
		{NodeAgentJob, "Stop Job"},
		{NodeAgentJob, "Enable Job"},
		{NodeAgentJob, "Delete Job..."},
		{NodeAgentSchedule, "Enable Schedule"},
		{NodeAgentSchedule, "Delete Schedule..."},
		{NodeAgentAlert, "Enable Alert"},
		{NodeAgentAlert, "Delete Alert..."},
		{NodeAgentOperator, "Enable Operator"},
		{NodeAgentOperator, "Delete Operator..."},
	}
	for _, it := range items {
		nodeType, label := it.nodeType, it.label
		denied := agentConn(t, nil, []string{"CONTROL SERVER"},
			nil, []string{"SQLAgentUserRole", "db_owner"})
		if enabledInMenu(t, denied, nodeType, label) {
			t.Errorf("%s stayed enabled for a login in no msdb Agent role", label)
		}
		allowed := agentConn(t, nil, []string{"CONTROL SERVER"},
			[]string{"SQLAgentUserRole"}, []string{"db_owner"})
		if !enabledInMenu(t, allowed, nodeType, label) {
			t.Errorf("%s was withheld from a member of SQLAgentUserRole", label)
		}
	}
}

// enabledInMenu builds the node's context menu and reports whether the named
// item is enabled. A missing item fails the test rather than reading as
// disabled, which would let a renamed label pass silently.
func enabledInMenu(t *testing.T, sc *db.ServerConn, nodeType NodeType, label string) bool {
	t.Helper()
	app := &App{}
	node := &explorerNode{data: nodeData{Type: nodeType, conn: sc}}
	for _, it := range app.nodeMenuItems(node) {
		if it.Label != label {
			continue
		}
		return it.Enabled == nil || it.Enabled()
	}
	t.Fatalf("%s is not in the menu for node type %v", label, nodeType)
	return false
}

// TestEverySQLAgentNodeTypeIsSeenAsOne pins isAgentNode against the four node
// types whose menus gate on msdb. The range in tree_node.go is contiguous, and
// a new Agent node added outside it would silently stop priming msdb — after
// which the gates read an unprobed database and fail open forever.
func TestEverySQLAgentNodeTypeIsSeenAsOne(t *testing.T) {
	for _, nt := range []NodeType{
		NodeAgentJobs, NodeAgentUserJobs, NodeAgentSchedules,
		NodeAgentEventAlerts, NodeAgentOperators, NodeAgentErrorLog,
	} {
		if !isAgentNode(nt) {
			t.Errorf("node type %v is not recognised as a SQL Agent node", nt)
		}
	}
	for _, nt := range []NodeType{NodeManagement, NodeLinkedServers, NodeDatabase} {
		if isAgentNode(nt) {
			t.Errorf("node type %v was mistaken for a SQL Agent node", nt)
		}
	}
}

// TestTheSQLAgentNoteNamesTheNarrowestRight. gate puts only rights[0] in the
// note, so the order of an alternatives list is what the user is sent to ask
// for. Led with CONTROL SERVER the note read "needs CONTROL SERVER" on the
// live run — telling someone who wants to create a job to go and ask for
// sysadmin, when membership of one msdb role is what they need.
func TestTheSQLAgentNoteNamesTheNarrowestRight(t *testing.T) {
	if got := gate.AgentWriteRights()[0].Name; got != "SQLAgentUserRole" {
		t.Errorf("the note would say %q; the narrowest sufficient right must come first", got)
	}
	if !slices.ContainsFunc(gate.AgentWriteRights(), func(r gate.Right) bool {
		return r.Name == "CONTROL SERVER"
	}) {
		t.Error("CONTROL SERVER left the set — a sysadmin is in no SQLAgent* role and would lose the actions")
	}
}

// objectProbedConn returns a connection denied every database- and
// schema-scope right, with only the named objects carrying an explicit grant.
// That is the shape of the principal this right exists for: one granted ALTER
// on a single table and holding nothing at any wider scope.
func objectProbedConn(t *testing.T, dbName string, objGranted, objDenied []string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, capabilityResponsesWithObjects(true,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"},
		[]string{"Sales", "dbo"}, objGranted, objDenied)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), dbName)
	return sc
}

// TestAlterOnOneObjectKeepsTheObjectOpsOnThatObject is the gap this right
// closes, verified live on 2026-08-27: a login granted ALTER on one table
// reads 0 for ALTER at both database and schema scope, so every wider right
// denied and Rename/Move/Delete went from an object SQL Server would have let
// it alter.
func TestAlterOnOneObjectKeepsTheObjectOpsOnThatObject(t *testing.T) {
	sc := objectProbedConn(t, "appdb", []string{"Sales.Orders"}, nil)
	rights := objectOpRights(NodeTable)

	if !gate.AllowsOn(sc, "appdb", "Sales", "Orders", rights...) {
		t.Error("the granted object lost its Rename/Move/Delete")
	}
	// The other half, and the one that makes the right worth having rather
	// than merely harmless: a different object in the same schema must still
	// lose them.
	if gate.AllowsOn(sc, "appdb", "Sales", "Customers", rights...) {
		t.Error("an object with no grant of its own kept the object ops")
	}
	if gate.AllowsOn(sc, "appdb", "dbo", "Orders", rights...) {
		t.Error("an object of the same name in another schema kept the object ops")
	}
}

// TestAnObjectRightNeverWidensWhatIsOffered. ObjectPermissions is sparse — an
// object nobody granted anything on has no row — so reading it as "not denied
// means allowed" would permit every write in the database. The right must add
// permission only where a row actually says so.
func TestAnObjectRightNeverWidensWhatIsOffered(t *testing.T) {
	sc := objectProbedConn(t, "appdb", nil, nil)

	if gate.AllowsOn(sc, "appdb", "Sales", "Orders", gate.AlterOnObject) {
		t.Error("an object with no row was treated as granted — the map is sparse, not exhaustive")
	}
	if gate.AllowsOn(sc, "appdb", "Sales", "Orders", objectOpRights(NodeTable)...) {
		t.Error("adding the object right resurrected object ops the wider rights had withheld")
	}
	// An explicit deny is a row, and must not read as a grant either.
	denied := objectProbedConn(t, "appdb", nil, []string{"Sales.Orders"})
	if gate.AllowsOn(denied, "appdb", "Sales", "Orders", gate.AlterOnObject) {
		t.Error("an explicitly denied object was treated as granted")
	}
}

// TestAnObjectScopedRightGrantsNothingWithoutAnObject — the counterpart to
// TestASchemaScopedRightGrantsNothingWithoutASchema. Asked without the pieces
// it needs, the right must add nothing rather than answer from whatever is at
// hand.
func TestAnObjectScopedRightGrantsNothingWithoutAnObject(t *testing.T) {
	sc := objectProbedConn(t, "appdb", []string{"Sales.Orders"}, nil)

	if gate.Allows(sc, "appdb", gate.AlterOnObject) {
		t.Error("an object-scoped right answered yes with no object to ask about")
	}
	if gate.AllowsOn(sc, "appdb", "Sales", "", gate.AlterOnObject) {
		t.Error("an object-scoped right answered yes with an empty object name")
	}
	if gate.AllowsOn(sc, "", "Sales", "Orders", gate.AlterOnObject) {
		t.Error("an object-scoped right answered yes with no database to ask in")
	}
	if gate.AllowsOn(sc, "appdb", "", "Orders", gate.AlterOnObject) {
		t.Error("an object-scoped right answered yes with no schema to qualify the object")
	}
}

// TestObjectOpsOnASchemaNodeIgnoreItsOwnObjectName. objectOpName excludes a
// schema node for the reason objectOpSchema does: a schema is not an object,
// and passing its name would let a *table* called "Sales" answer for the
// schema "Sales".
func TestObjectOpsOnASchemaNodeIgnoreItsOwnObjectName(t *testing.T) {
	node := &explorerNode{data: nodeData{Type: NodeSchema, Name: "Sales", Schema: "Sales", DBName: "appdb"}}
	if got := objectOpName(node); got != "" {
		t.Errorf("objectOpName on a schema node = %q, want \"\"", got)
	}
	table := &explorerNode{data: nodeData{Type: NodeTable, Name: "Orders", Schema: "Sales", DBName: "appdb"}}
	if got := objectOpName(table); got != "Orders" {
		t.Errorf("objectOpName on a table = %q, want \"Orders\"", got)
	}
}

// TestTheObjectOpMenuItemsFollowTheObjectGrant drives the menu rather than
// gate.AllowsOn: a right that is never threaded to the call sites changes
// nothing, and every test above still passes.
//
// The grant here is ALTER on the object, so Move to Schema is left out for the
// third time: ALTER on the object was refused the transfer live (Msg 15151,
// win10cli 2026-09-17) and the item is correctly withheld from this principal.
// See TestTheClassOneTransferGateMatchesWhatTheServerAllowed.
func TestTheObjectOpMenuItemsFollowTheObjectGrant(t *testing.T) {
	sc := objectProbedConn(t, "appdb", []string{"Sales.Orders"}, nil)
	app := &App{}
	enabled := func(name string) map[string]bool {
		node := &explorerNode{data: nodeData{
			Type: NodeTable, Name: name, Schema: "Sales", DBName: "appdb", conn: sc,
		}}
		out := map[string]bool{}
		for _, it := range app.objectOpsMenuItems(node) {
			out[it.Label] = it.Enabled == nil || it.Enabled()
		}
		return out
	}
	granted, other := enabled("Orders"), enabled("Customers")
	if len(granted) == 0 {
		t.Fatal("the object-ops menu is empty; the test is addressing the wrong node type")
	}
	for label, ok := range granted {
		if label == "Move to Schema..." {
			continue // asks CONTROL on the object; see the comment above
		}
		if !ok {
			t.Errorf("%s was withheld on the object the login was granted ALTER on", label)
		}
		if other[label] {
			t.Errorf("%s stayed enabled on an object with no grant of its own", label)
		}
	}
}

// TestAnObjectScopedPageAnswersForTheObject. Before the page's read-only check
// and the menus' gate shared one rule (gate.RightsAllow), this check knew only about
// database- and server-scope rights: a principal granted ALTER on the one table
// reads 0 for every wider permission there is, so every right in
// gate.ObjectWriteRights() denied and the page they can write opened with a banner
// telling them they cannot.
func TestAnObjectScopedPageAnswersForTheObject(t *testing.T) {
	ctx := context.Background()
	page := withRequiresOn(propPage{title: "Change Tracking"}, "HealthClinic", "dbo", "Patient", gate.ObjectWriteRights()...)

	denied := []string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"}
	granted, _ := newGConn(t, capabilityResponsesWithObjects(true, denied, []string{"dbo"}, []string{"dbo.Patient"}, nil)...)
	granted.ProbeCapabilities(granted.Server.Context())
	if got := pageReadOnlyReason(ctx, granted, page); got != "" {
		t.Errorf("reason = %q though the login holds ALTER on dbo.Patient", got)
	}

	// The same login on a table it was not granted: the object map is sparse,
	// so silence there must not be read as a grant.
	other := withRequiresOn(propPage{title: "Change Tracking"}, "HealthClinic", "dbo", "Visit", gate.ObjectWriteRights()...)
	if got := pageReadOnlyReason(ctx, granted, other); got == "" {
		t.Error("a page on a table with no grant anywhere is still writable")
	}

	elsewhere, _ := newGConn(t, capabilityResponsesWithObjects(true, denied, []string{"dbo"}, nil, []string{"dbo.Patient"})...)
	elsewhere.ProbeCapabilities(elsewhere.Server.Context())
	if got := pageReadOnlyReason(ctx, elsewhere, page); got == "" {
		t.Error("a page on an object the login is denied ALTER on is still writable")
	}
}

// TestAnAgentPageAnswersForMsdbMembership. SQL Agent's rights are memberships
// of an msdb role, which HAS_PERMS_BY_NAME cannot be asked about — read as a
// server permission they come back unknown, and the banner never appears for
// anyone.
func TestAnAgentPageAnswersForMsdbMembership(t *testing.T) {
	ctx := context.Background()
	page := withRequires(propPage{title: "General"}, "", gate.AgentWriteRights()...)

	member, _ := newGConn(t, capabilityResponsesWithRoles(true, nil, []string{"CONTROL SERVER"}, []string{"SQLAgentUserRole"}, []string{"db_owner"})...)
	member.ProbeCapabilities(member.Server.Context())
	if got := pageReadOnlyReason(ctx, member, page); got != "" {
		t.Errorf("reason = %q for a member of SQLAgentUserRole", got)
	}

	outsider, _ := newGConn(t, capabilityResponsesWithRoles(true, nil, []string{"CONTROL SERVER"}, nil, []string{"SQLAgentUserRole", "db_owner"})...)
	outsider.ProbeCapabilities(outsider.Server.Context())
	if got := pageReadOnlyReason(ctx, outsider, page); got == "" {
		t.Error("an Agent page is writable for a login in neither msdb role and denied CONTROL SERVER")
	}
}

// serverRoleConn returns a connection whose server probe has answered the
// given fixed-server-role memberships. Roles come back tagged "R" where a
// permission is tagged "P", both out of the same IS_SRVROLEMEMBER query.
func serverRoleConn(t *testing.T, granted, denied, roleIn, roleNotIn []string) *db.ServerConn {
	t.Helper()
	resp := capabilityResponses(true, granted, denied, nil, nil)
	for i, r := range resp {
		if r.match != "IS_SRVROLEMEMBER" {
			continue
		}
		for _, n := range roleIn {
			r.rows = append(r.rows, []driver.Value{"R", n, int64(1)})
		}
		for _, n := range roleNotIn {
			r.rows = append(r.rows, []driver.Value{"R", n, int64(0)})
		}
		resp[i] = r
	}
	sc, _ := newGConn(t, resp...)
	sc.ProbeCapabilities(sc.Server.Context())
	return sc
}

// TestBackupDeviceActionsFollowDiskadminMembership. sp_addumpdevice and
// sp_dropdevice are permitted by membership of diskadmin and by no server
// *permission* at all, which is why gate.DiskAdmin is a serverRole right.
// Gating on CONTROL SERVER instead would withhold the family from the one
// principal it is for.
func TestBackupDeviceActionsFollowDiskadminMembership(t *testing.T) {
	in := serverRoleConn(t, nil, []string{"CONTROL SERVER"},
		[]string{"diskadmin"}, []string{"sysadmin"})
	if !gate.Allows(in, "", gate.DiskAdmin) {
		t.Error("a member of diskadmin was refused the backup device actions")
	}

	out := serverRoleConn(t, nil, []string{"CONTROL SERVER"},
		nil, []string{"diskadmin", "sysadmin"})
	if gate.Allows(out, "", gate.DiskAdmin) {
		t.Error("a login in neither diskadmin nor sysadmin kept the backup device actions")
	}

	// A sysadmin is a member of no other fixed server role — IS_SRVROLEMEMBER
	// answers 0 for diskadmin — while being permitted everything diskadmin
	// carries. Asking only about the named role withholds the family from the
	// one login that certainly may use it.
	admin := serverRoleConn(t, nil, nil, []string{"sysadmin"}, []string{"diskadmin"})
	if !gate.Allows(admin, "", gate.DiskAdmin) {
		t.Error("a sysadmin lost the backup device actions to its own diskadmin membership")
	}
}

// A server-role right cannot fail open on its own: InServerRole answers false
// for a role never asked about exactly as it does for a login that is not in
// it. Only Capabilities.Probed separates the two, and believing the false
// would withhold New Backup Device from everyone on an unprobed connection.
func TestAnUnprobedServerKeepsTheBackupDeviceActions(t *testing.T) {
	sc, _ := newGConn(t) // never probed
	if !gate.Allows(sc, "", gate.DiskAdmin) {
		t.Error("a connection whose capability probe has not run lost the backup device actions")
	}
	if !gate.Allows(nil, "", gate.DiskAdmin) {
		t.Error("a nil connection withheld the backup device actions")
	}
}

// A gate that is never wired to the menu item withholds nothing, and every
// test above still passes.
func TestTheNewBackupDeviceMenuItemFollowsTheGate(t *testing.T) {
	denied := serverRoleConn(t, nil, []string{"CONTROL SERVER"},
		nil, []string{"diskadmin", "sysadmin"})
	if enabledInMenu(t, denied, NodeBackupDevices, "New Backup Device...") {
		t.Error("New Backup Device stayed enabled for a login in neither diskadmin nor sysadmin")
	}
	allowed := serverRoleConn(t, nil, []string{"CONTROL SERVER"},
		[]string{"diskadmin"}, []string{"sysadmin"})
	if !enabledInMenu(t, allowed, NodeBackupDevices, "New Backup Device...") {
		t.Error("New Backup Device was withheld from a member of diskadmin")
	}
}

// Enable/Disable on a server trigger is an immediate write ON ALL SERVER, and
// CONTROL SERVER is what SQL Server checks for it. A menu item that is offered
// and then fails is the failure mode the gate exists to prevent — the gate has
// to be wired to the item, which every other test here would still pass
// without.
func TestTheServerTriggerToggleFollowsControlServer(t *testing.T) {
	// enabledInMenu builds a node with IsEnabled unset, so the toggle is
	// labelled Enable.
	denied := serverRoleConn(t, nil, []string{"CONTROL SERVER"}, nil, []string{"sysadmin"})
	if enabledInMenu(t, denied, NodeServerTrigger, "Enable") {
		t.Error("the toggle stayed enabled for a login with neither CONTROL SERVER nor sysadmin")
	}
	allowed := serverRoleConn(t, []string{"CONTROL SERVER"}, nil, nil, []string{"sysadmin"})
	if !enabledInMenu(t, allowed, NodeServerTrigger, "Enable") {
		t.Error("the toggle was withheld from a login holding CONTROL SERVER")
	}
}

// Start/Stop/Disable on an endpoint is an immediate ALTER ENDPOINT, and ALTER
// ANY ENDPOINT is what SQL Server checks for it. A menu item that is offered
// and then fails is the failure mode the gate exists to prevent — and the gate
// has to be wired to all three items, which one test on one item would miss.
func TestTheEndpointStateItemsFollowAlterAnyEndpoint(t *testing.T) {
	denied := serverRoleConn(t, nil, []string{"ALTER ANY ENDPOINT"}, nil, []string{"sysadmin"})
	allowed := serverRoleConn(t, []string{"ALTER ANY ENDPOINT"}, nil, nil, []string{"sysadmin"})
	for _, label := range []string{"Start", "Stop", "Disable"} {
		if enabledInMenu(t, denied, NodeEndpoint, label) {
			t.Errorf("%s stayed enabled for a login with neither ALTER ANY ENDPOINT nor sysadmin", label)
		}
		if !enabledInMenu(t, allowed, NodeEndpoint, label) {
			t.Errorf("%s was withheld from a login holding ALTER ANY ENDPOINT", label)
		}
	}
}

// Enable/Disable on an audit or a specification is an immediate ALTER, and
// ALTER ANY SERVER AUDIT is what SQL Server checks for it — a right nothing
// before this family probed, so a typo here would read CapabilityUnknown
// forever and gate nothing. The New items on both folders take the same right.
func TestTheAuditItemsFollowAlterAnyServerAudit(t *testing.T) {
	denied := serverRoleConn(t, nil, []string{"ALTER ANY SERVER AUDIT"}, nil, []string{"sysadmin"})
	allowed := serverRoleConn(t, []string{"ALTER ANY SERVER AUDIT"}, nil, nil, []string{"sysadmin"})
	for _, tc := range []struct {
		node  NodeType
		label string
	}{
		// enabledInMenu builds a node with IsEnabled unset, so the toggle
		// reads "Enable" on both leaves.
		{NodeAudit, "Enable"},
		{NodeServerAuditSpecification, "Enable"},
		{NodeAudits, "New Audit..."},
		{NodeServerAuditSpecifications, "New Server Audit Specification..."},
	} {
		if enabledInMenu(t, denied, tc.node, tc.label) {
			t.Errorf("%q stayed enabled for a login with neither ALTER ANY SERVER AUDIT nor sysadmin", tc.label)
		}
		if !enabledInMenu(t, allowed, tc.node, tc.label) {
			t.Errorf("%q was withheld from a login holding ALTER ANY SERVER AUDIT", tc.label)
		}
	}
}

// -- Rename/Delete on a node that lives outside a database ----------------------

// deniedEverythingConn is a probed connection holding no server permission, no
// fixed server role and no msdb role — the principal every Rename/Delete on a
// server-level object must be withheld from.
func deniedEverythingConn(t *testing.T) *db.ServerConn {
	t.Helper()
	resp := capabilityResponsesWithRoles(true, nil, serverScopedRightNames(), nil, msdbRoleNames())
	for i, r := range resp {
		if r.match != "IS_SRVROLEMEMBER" {
			continue
		}
		for _, n := range []string{"sysadmin", "diskadmin", "securityadmin"} {
			r.rows = append(r.rows, []driver.Value{"R", n, int64(0)})
		}
		resp[i] = r
	}
	sc, _ := newGConn(t, resp...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "msdb")
	return sc
}

func serverScopedRightNames() []string {
	var names []string
	for _, rights := range serverScopedOpRights {
		for _, r := range rights {
			if !r.DB && !r.Membership && !r.ServerRole && !slices.Contains(names, r.Name) {
				names = append(names, r.Name)
				names = append(names, r.Alt...)
			}
		}
	}
	return names
}

func msdbRoleNames() []string {
	var names []string
	for _, rights := range serverScopedOpRights {
		for _, r := range rights {
			if r.Membership && !slices.Contains(names, r.Name) {
				names = append(names, r.Name)
			}
		}
	}
	return names
}

// databaseScopedOpTypes is every objectOps node type that lives inside a
// database, and so carries a DBName the gate can measure. It exists only to be
// the other half of a total classification: a new objectOps entry in neither
// this list nor serverScopedOpRights fails the test below, which is what stops
// the next server-level family arriving with Delete ungated.
var databaseScopedOpTypes = []NodeType{
	NodeDatabase, NodeDatabaseSnapshot, NodeTable, NodeView, NodeStoredProcedure, NodeFunction,
	NodeTrigger, NodeSequence, NodeSynonym, NodeColumn, NodeIndex,
	NodeStatistic, NodeKey, NodeForeignKey, NodeCheck, NodePartitionFunction,
	NodePartitionScheme, NodeSecurityPolicy, NodeColumnMasterKey,
	NodeColumnEncryptionKey, NodeUser, NodeDatabaseRole, NodeApplicationRole, NodeSchema,
	NodeDatabaseAuditSpecification, NodeDatabaseTrigger,
	NodeDatabaseScopedCredential, NodeCertificate, NodeAsymmetricKey, NodeSymmetricKey,
	NodeUserDefinedDataType, NodeUserDefinedTableType, NodeUserDefinedType,
	NodeXMLSchemaCollection, NodeRule, NodeDefault, NodeAssembly,
	NodePlanGuide, NodeExternalDataSource, NodeExternalFileFormat,
	NodeExternalLibrary,
	NodeMessageType, NodeContract, NodeBrokerQueue, NodeBrokerService,
	NodeRoute, NodeRemoteServiceBinding, NodeBrokerPriority,
	NodeFullTextCatalog, NodeFullTextStoplist, NodeSearchPropertyList,
}

// TestServerScopedOpsAreGated is the meta-test §2 of the 2026-09-02 review
// asked for. objectOpRights fell through to gate.ObjectWriteRights() for everything
// but NodeDatabase, and every one of those rights is database-, schema- or
// object-scoped — so with the empty DBName a server-level node carries,
// gate.RightsAllow took its "no database to ask about" branch and answered yes for
// a principal holding nothing. Delete and Rename were offered on every login,
// credential, audit, endpoint and Agent job, then refused by the server.
func TestServerScopedOpsAreGated(t *testing.T) {
	sc := deniedEverythingConn(t)
	for nodeType := range objectOps {
		_, server := serverScopedOpRights[nodeType]
		database := slices.Contains(databaseScopedOpTypes, nodeType)
		switch {
		case server && database:
			t.Errorf("objectOps[%v] is classified both server- and database-scoped", nodeType)
		case !server && !database:
			t.Errorf("objectOps[%v] is in neither serverScopedOpRights nor databaseScopedOpTypes; "+
				"a server-level node with no entry is offered Delete unconditionally", nodeType)
		case !server:
			continue
		}
		// The empty dbName is what the node actually carries, and is the whole
		// bug: asked with it, a database-scoped right set answers yes.
		if gate.AllowsOn(sc, "", "", "obj", objectOpRights(nodeType)...) {
			t.Errorf("objectOps[%v] offers Rename/Delete to a principal holding nothing", nodeType)
		}
	}
}

// schemaScopedOpTypes is the part of databaseScopedOpTypes whose nodes carry a
// schema, so that gate.ObjectWriteRights()' schema and object arms have a securable
// to ask about. Everything else in databaseScopedOpTypes is schemaless and is
// what TestSchemalessDatabaseOpsAreGated holds to an explicit entry.
var schemaScopedOpTypes = []NodeType{
	NodeTable, NodeView, NodeStoredProcedure, NodeFunction, NodeTrigger,
	NodeSequence, NodeSynonym, NodeColumn, NodeIndex, NodeStatistic, NodeKey,
	NodeForeignKey, NodeCheck, NodeSecurityPolicy, NodeUserDefinedDataType,
	NodeUserDefinedTableType, NodeUserDefinedType, NodeXMLSchemaCollection,
	NodeRule, NodeDefault,
	// The queue is the one Service Broker family with a schema; the other six
	// are schemaless and are held to an explicit entry by the test below.
	NodeBrokerQueue,
}

// TestSchemalessDatabaseOpsAreGated is TestServerScopedOpsAreGated one scope
// in. A database-level node with no schema falls to gate.ObjectWriteRights(), whose
// schema and object arms then have nothing to ask about, leaving ALTER and
// CONTROL on the database and ALTER ANY SCHEMA — and ALTER ANY SCHEMA permits
// none of these drops. Probed live 2026-09-10: it was refused DROP ASSEMBLY,
// every external family, both partition objects, both Always Encrypted keys,
// the database DDL trigger and a SQL plan guide, while the narrow right that
// does permit each was never asked. A new schemaless family arriving without
// an entry fails here.
func TestSchemalessDatabaseOpsAreGated(t *testing.T) {
	// A database, a snapshot and a schema carry no schema for their own
	// reasons, and each has a deliberate set: the two server-side database
	// rights, and ALTER ANY SCHEMA — which does permit DROP SCHEMA.
	exempt := []NodeType{NodeDatabase, NodeDatabaseSnapshot, NodeSchema}
	for _, nodeType := range databaseScopedOpTypes {
		if slices.Contains(schemaScopedOpTypes, nodeType) || slices.Contains(exempt, nodeType) {
			continue
		}
		_, principal := principalOpRights[nodeType]
		_, dbScoped := dbScopedOpRights[nodeType]
		if !principal && !dbScoped {
			t.Errorf("%v has no schema and no entry in principalOpRights or dbScopedOpRights; "+
				"it falls to gate.ObjectWriteRights(), which asks ALTER ANY SCHEMA and not the right that permits it",
				nodeType)
			continue
		}
		rights := objectOpRights(nodeType)
		if slices.ContainsFunc(rights, func(r gate.Right) bool { return r.Name == gate.AlterAnySchema.Name }) {
			t.Errorf("%v's rights name ALTER ANY SCHEMA, which permits no schemaless drop", nodeType)
		}
		// A principal holding ALTER ANY SCHEMA and answering 0 for every right
		// in the set, at the right's own scope — the live shape of the
		// refusal. A name left unanswered would read unknown and fail open.
		var zero, serverZero []string
		securables := map[string]bool{}
		for _, r := range rights {
			switch {
			case r.Securable != "":
				securables[gosmo.DatabaseSecurableKey(r.Securable, "", "obj")] = false
			case r.DB:
				zero = append(zero, r.Name)
			default:
				serverZero = append(serverZero, r.Name)
			}
		}
		sc, _ := newGConn(t, withSecurableAnswers(
			capabilityResponses(true, nil, serverZero, []string{"ALTER ANY SCHEMA"}, zero), securables)...)
		sc.ProbeCapabilities(sc.Server.Context())
		sc.DatabaseCapabilities(context.Background(), "appdb")
		if gate.AllowsOn(sc, "appdb", "", "obj", rights...) {
			t.Errorf("%v offers Delete to a principal holding only ALTER ANY SCHEMA", nodeType)
		}
	}
}

// TestTheNarrowRightPermitsASchemalessDrop is the other half: the narrow right
// alone, with the database-wide ALTER and CONTROL both answering 0, keeps
// Delete — the shape a WITHOUT LOGIN user granted only that right had when it
// ran each drop live on majors 13 and 17.
func TestTheNarrowRightPermitsASchemalessDrop(t *testing.T) {
	for _, tc := range []struct {
		node  NodeType
		right string
	}{
		{NodeAssembly, "ALTER ANY ASSEMBLY"},
		{NodeExternalDataSource, "ALTER ANY EXTERNAL DATA SOURCE"},
		{NodeExternalFileFormat, "ALTER ANY EXTERNAL FILE FORMAT"},
		{NodeExternalLibrary, "ALTER ANY EXTERNAL LIBRARY"},
		{NodePartitionFunction, "ALTER ANY DATASPACE"},
		{NodePartitionScheme, "ALTER ANY DATASPACE"},
		{NodeColumnMasterKey, "ALTER ANY COLUMN MASTER KEY"},
		{NodeColumnEncryptionKey, "ALTER ANY COLUMN ENCRYPTION KEY"},
		{NodeDatabaseTrigger, "ALTER ANY DATABASE DDL TRIGGER"},
	} {
		sc := probedConn(t, "appdb", nil, nil, []string{tc.right}, []string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"})
		if !gate.AllowsOn(sc, "appdb", "", "obj", objectOpRights(tc.node)...) {
			t.Errorf("%v: Delete withheld from a principal holding %s", tc.node, tc.right)
		}
		if got := objectOpRights(tc.node)[0].Name; got != tc.right {
			t.Errorf("%v: the withheld item's note names %q, want the narrow %q", tc.node, got, tc.right)
		}
	}
}

// TestAPlanGuidesDeleteFollowsItsScope. sp_control_plan_guide checks ALTER on
// the routine for an OBJECT-scoped guide and ALTER on the database for the
// other two, verified live 2026-09-10 on majors 13, 14 and 17 — so one right
// set for the type would be wrong for one scope or the other.
func TestAPlanGuidesDeleteFollowsItsScope(t *testing.T) {
	objectGuide := nodeData{Type: NodePlanGuide, DBName: "appdb", Name: "pg_obj",
		ScopeSchema: "dbo", ScopeName: "GetClaims"}
	sqlGuide := nodeData{Type: NodePlanGuide, DBName: "appdb", Name: "pg_sql"}
	allows := func(sc *db.ServerConn, n nodeData) bool {
		return gate.AllowsOn(sc, n.DBName, objectDataSchema(n), objectDataObject(n), objectDataRights(n)...)
	}
	conn := func(dbDenied, schemaDenied, objGranted, objDenied []string) *db.ServerConn {
		responses := capabilityResponsesWithObjects(true, dbDenied, schemaDenied, objGranted, objDenied)
		// planGuideWriteRights' server-scope member, answered as a login
		// without it reads — unanswered, it would fail open.
		for i, r := range responses {
			if r.match == "IS_SRVROLEMEMBER" {
				responses[i].rows = append(r.rows, []driver.Value{"P", "ALTER ANY DATABASE", int64(0)})
			}
		}
		sc, _ := newGConn(t, responses...)
		sc.ProbeCapabilities(sc.Server.Context())
		sc.DatabaseCapabilities(context.Background(), "appdb")
		return sc
	}
	wide := []string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"}

	// ALTER on the routine and nothing else: the OBJECT guide drops, the SQL
	// guide is refused (Msg 10518).
	onRoutine := conn(wide, []string{"dbo"}, []string{"dbo.GetClaims"}, nil)
	if !allows(onRoutine, objectGuide) {
		t.Error("an OBJECT guide's Delete withheld from a principal holding ALTER on its routine")
	}
	if allows(onRoutine, sqlGuide) {
		t.Error("a SQL guide's Delete offered to a principal holding ALTER on one routine")
	}
	// The guide's own name is no securable: a grant on an object that happens
	// to share it answers for nothing.
	if objectDataObject(objectGuide) != "GetClaims" || objectDataSchema(sqlGuide) != "" {
		t.Error("a plan guide's securable is not its routine")
	}

	// A DENY of ALTER on the routine refuses the OBJECT guide's drop to a
	// principal holding ALTER on the database.
	denied := conn(nil, nil, nil, []string{"dbo.GetClaims"})
	if allows(denied, objectGuide) {
		t.Error("an OBJECT guide's Delete offered though ALTER is denied on its routine")
	}
	if !allows(denied, sqlGuide) {
		t.Error("a DENY on one routine withheld a SQL guide's Delete")
	}

	// The tree's menu asks the same rule for Disable as for Delete: the
	// server's DISABLE is sp_control_plan_guide too, and was run live under
	// ALTER on the routine alone.
	a := newTestApp()
	for _, tc := range []struct {
		scopeSchema, scopeName string
		want                   bool
	}{{"dbo", "GetClaims", true}, {"", "", false}} {
		node := opTestNode(onRoutine, NodePlanGuide, "", "pg", "")
		node.data.IsEnabled = true
		node.data.ScopeSchema, node.data.ScopeName = tc.scopeSchema, tc.scopeName
		seen := 0
		for _, it := range a.contextMenuItemsForNode(node) {
			if it.Label != "Disable" && it.Label != "Delete..." {
				continue
			}
			seen++
			if got := it.Enabled == nil || it.Enabled(); got != tc.want {
				t.Errorf("scope %q: %s enabled = %v, want %v", tc.scopeName, it.Label, got, tc.want)
			}
		}
		if seen != 2 {
			t.Errorf("scope %q: found %d of Disable/Delete... in the menu, want 2", tc.scopeName, seen)
		}
	}
}

// The rights must also be the ones the matching New-X item names, or a login
// permitted to create an object of the type is refused the item that deletes
// it (and the reverse — the pair reads as arbitrary).
func TestServerScopedOpRightsMatchTheNewItemRights(t *testing.T) {
	for _, tc := range []struct {
		node  NodeType
		right gate.Right
	}{
		{NodeLogin, gate.AlterAnyLogin},
		{NodeServerRole, gate.AlterAnyServerRole},
		{NodeCredential, gate.AlterAnyCredential},
		{NodeAudit, gate.AlterAnyAudit},
		{NodeServerAuditSpecification, gate.AlterAnyAudit},
		{NodeBackupDevice, gate.DiskAdmin},
		{NodeEndpoint, gate.AlterAnyEndpoint},
	} {
		rights := objectOpRights(tc.node)
		if len(rights) != 1 || rights[0].Name != tc.right.Name {
			t.Errorf("objectOpRights(%v) = %v, want [%s]", tc.node, rights, tc.right.Name)
		}
	}
	for _, n := range []NodeType{NodeAgentJob, NodeAgentSchedule, NodeAgentAlert, NodeAgentOperator} {
		got, want := rightNames(objectOpRights(n)), rightNames(gate.AgentWriteRights())
		if !slices.Equal(got, want) {
			t.Errorf("objectOpRights(%v) = %v, want %v", n, got, want)
		}
	}
}

func rightNames(rights []gate.Right) []string {
	names := make([]string, len(rights))
	for i, r := range rights {
		names[i] = r.Name
	}
	return names
}

// columnDeniedConn is objectProbedConn with a DENY on named columns as well —
// "schema.object.column" each.
func columnDeniedConn(t *testing.T, dbName string, objGranted, colDenied []string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, withDeniedColumns(capabilityResponsesWithObjects(true,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"},
		[]string{"Sales", "dbo"}, objGranted, nil), colDenied...)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), dbName)
	return sc
}

// TestADenyOnAColumnWithholdsTheObjectOps. A column-scope DENY beats every
// wider grant exactly as an object-scope one does — the table's own grant of
// ALTER included — so an action touching the whole object must be withheld,
// and the reason it names must be the column rather than a right the login
// already holds.
//
// Only a table-wide action is gated this way: nothing gossms writes is scoped
// to named columns, so there is no case where the denied column could be left
// out of the statement.
func TestADenyOnAColumnWithholdsTheObjectOps(t *testing.T) {
	sc := columnDeniedConn(t, "appdb", []string{"Sales.Orders"}, []string{"Sales.Orders.SSN"})

	if gate.AllowsOn(sc, "appdb", "Sales", "Orders", gate.AlterOnObject) {
		t.Error("a column denial did not withhold the action — the table's grant answered for it")
	}
	r, at, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", gate.AlterOnObject)
	if !denied || at.Column != "SSN" {
		t.Fatalf("gate.DeniedOn = %q, %+v, %v; want ALTER, column SSN, true", r.Name, at, denied)
	}
	if got, want := gate.DeniedText(r, at), "ALTER is denied on column SSN of this object."; got != want {
		t.Errorf("gate.DeniedText = %q, want %q", got, want)
	}
	// The object's own sentence is unchanged where the DENY is on the object.
	if got, want := gate.DeniedText(r, gate.Site{}), "ALTER is denied on this object."; got != want {
		t.Errorf("gate.DeniedText for an object denial = %q, want %q", got, want)
	}
	// And the denial stays on the object it was recorded for: a sibling table
	// keeps whatever the wider scopes gave it.
	if _, _, denied := gate.DeniedOn(sc, "appdb", "Sales", "Customers", gate.AlterOnObject); denied {
		t.Error("a column denial on one table read as a denial on another")
	}
}

// TestADenyOnASchemaWithholdsTheObjectOps. The gate closed for objects and for
// columns and stayed blind at schema scope, where SQL Server resolves a DENY
// over a database-wide grant just as firmly: a login with ALTER on the database
// and DENY ALTER ON SCHEMA::Sales was offered every rename, move and drop in
// that schema and met Msg 297 on each.
//
// The distinction the test turns on is that the login *holds* the wider rights.
// A set-up where it holds nothing would pass with the schema check deleted.
func TestADenyOnASchemaWithholdsTheObjectOps(t *testing.T) {
	sc, _ := newGConn(t, withDeniedSchemas(capabilityResponsesWithObjects(true,
		nil, nil, nil, nil), "Sales")...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	if gate.AllowsOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...) {
		t.Error("a schema denial did not withhold the action — the database-wide grant answered for it")
	}
	r, at, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...)
	if !denied || at.Schema != "Sales" {
		t.Fatalf("gate.DeniedOn = %q, %+v, %v; want ALTER, schema Sales, true", r.Name, at, denied)
	}
	if got, want := gate.DeniedText(r, at), "ALTER is denied on schema Sales."; got != want {
		t.Errorf("gate.DeniedText = %q, want %q", got, want)
	}
	// A schema with no DENY row keeps whatever the wider scopes gave it. dbo is
	// in the same probe and answers HAS_PERMS_BY_NAME 0 for ALTER, which is what
	// every schema never granted anything answers — reading that as a denial
	// would withhold the action on the whole database.
	if _, _, denied := gate.DeniedOn(sc, "appdb", "dbo", "Orders", gate.ObjectWriteRights()...); denied {
		t.Error("a schema HAS_PERMS_BY_NAME answered 0 for read as an explicit denial")
	}
	if !gate.AllowsOn(sc, "appdb", "dbo", "Orders", gate.ObjectWriteRights()...) {
		t.Error("an ungranted schema withheld the action the database-wide grant permits")
	}
}

// TestASysadminIsExemptFromASchemaDenial. The probe reads permissions through
// public, so a DENY made to public is recorded for a sysadmin too — and SQL
// Server applies it to nobody. gate.ObjectDenial's sysadmin exemption covers the
// schema question for the same reason it covers the object one.
func TestASysadminIsExemptFromASchemaDenial(t *testing.T) {
	sc, _ := newGConn(t, withDeniedSchemas(sysadminCapabilityResponses(), "Sales")...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	if _, _, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...); denied {
		t.Error("a sysadmin was withheld by a DENY the server would not apply to it")
	}
	if !gate.AllowsOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...) {
		t.Error("a sysadmin was refused an action on a denied schema")
	}
}

// TestADatabaseDenialWithholdsAnObjectGrant is the gap the database arm of
// gate.ObjectDenial closes, verified live on 2026-09-04: with
// GRANT ALTER ON OBJECT::dbo.t1 and DENY ALTER at database scope, the server
// answers HAS_PERMS_BY_NAME('dbo.t1','OBJECT','ALTER') = 0 and refuses the
// ALTER. SQL Server resolves the wider DENY over the narrower GRANT — only a
// *column* grant overrides an object DENY, and that runs the other way.
//
// The distinction the test turns on is that the login *holds* the object
// grant. A set-up where it holds nothing would pass with the database check
// deleted, because the object arm would have had nothing to answer with.
func TestADatabaseDenialWithholdsAnObjectGrant(t *testing.T) {
	sc, _ := newGConn(t, withDatabaseDenials(capabilityResponsesWithObjects(true,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"},
		[]string{"Sales", "dbo"}, []string{"Sales.Orders"}, nil), "ALTER")...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	// Without the database arm this is the object arm answering yes on
	// HasOnObject, for a write the server refuses.
	if gate.AllowsOn(sc, "appdb", "Sales", "Orders", objectOpRights(NodeTable)...) {
		t.Error("a database-scope denial did not withhold the action — the object grant answered for it")
	}
	r, at, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", objectOpRights(NodeTable)...)
	if !denied || at.Database != "appdb" {
		t.Fatalf("gate.DeniedOn = %q, %+v, %v; want ALTER, database appdb, true", r.Name, at, denied)
	}
	if got, want := gate.DeniedText(r, at), "ALTER is denied on database appdb."; got != want {
		t.Errorf("gate.DeniedText = %q, want %q", got, want)
	}
}

// TestNotHoldingADatabaseRightIsNotADenial is the other half, and the one that
// makes the arm safe: HAS_PERMS_BY_NAME answers 0 both for a permission
// explicitly denied and for one simply never granted, and the second is the
// *ordinary* state of a principal granted ALTER on one table. Reading it as a
// denial would take the write away from exactly the principal it was granted
// to — which is why the arm asks gosmo's DeniedOnDatabase and not Permits.
func TestNotHoldingADatabaseRightIsNotADenial(t *testing.T) {
	// Identical to the test above but for the missing "D:ALTER" row.
	sc, _ := newGConn(t, capabilityResponsesWithObjects(true,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"},
		[]string{"Sales", "dbo"}, []string{"Sales.Orders"}, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	if _, _, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", objectOpRights(NodeTable)...); denied {
		t.Error("a permission HAS_PERMS_BY_NAME answered 0 for read as an explicit denial")
	}
	if !gate.AllowsOn(sc, "appdb", "Sales", "Orders", objectOpRights(NodeTable)...) {
		t.Error("the object grant lost its Rename/Move/Delete to a denial that does not exist")
	}
}

// TestASysadminIsExemptFromADatabaseDenial. The probe reads permissions through
// public, so a DENY made to public is recorded for a sysadmin too — and SQL
// Server applies it to nobody. gate.ObjectDenial's sysadmin exemption covers the
// database question for the same reason it covers the object and schema ones.
func TestASysadminIsExemptFromADatabaseDenial(t *testing.T) {
	sc, _ := newGConn(t, withDatabaseDenials(sysadminCapabilityResponses(), "ALTER")...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	if _, _, denied := gate.DeniedOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...); denied {
		t.Error("a sysadmin was withheld by a DENY the server would not apply to it")
	}
	if !gate.AllowsOn(sc, "appdb", "Sales", "Orders", gate.ObjectWriteRights()...) {
		t.Error("a sysadmin was refused an action in a database denied the right")
	}
}

// TestTheMenuNoteNamesTheDatabaseDenial. gate's note is a second switch over
// gate.Site, separate from gate.DeniedText, and a site it has no case for falls
// through to "denied on this object" — which sends the user to the object's
// permissions to remove a DENY that is not there. It shipped that way for the
// database case and was caught only by reading the live menu, so it is pinned
// here rather than left to the next live run.
func TestTheMenuNoteNamesTheDatabaseDenial(t *testing.T) {
	sc, _ := newGConn(t, withDatabaseDenials(capabilityResponsesWithObjects(true,
		[]string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"},
		[]string{"Sales", "dbo"}, []string{"Sales.Orders"}, nil), "ALTER")...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")

	app := &App{}
	node := &explorerNode{data: nodeData{
		Type: NodeTable, Name: "Orders", Schema: "Sales", DBName: "appdb", conn: sc,
	}}
	items := app.objectOpsMenuItems(node)
	if len(items) == 0 {
		t.Fatal("the object-ops menu is empty; the test is addressing the wrong node type")
	}
	var checked int
	for _, it := range items {
		// Move to Schema is withheld here for want of CONTROL on the object,
		// not by the database DENY of ALTER, so its note names a right — the
		// one thing this test is about the absence of everywhere else.
		if it.Label == "Move to Schema..." {
			continue
		}
		if it.Enabled != nil && !it.Enabled() && it.Note != "" {
			checked++
			if it.Note != "ALTER denied on database appdb" {
				t.Errorf("%s note = %q, want it to name the database the DENY is on", it.Label, it.Note)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no withheld item carried a note — the database denial did not reach the menu")
	}
}

// TestDbAccessadminKeepsRenameAndDeleteOnAUser is the gap principalOpRights
// closes, verified live on win10cli 2026-09-04: a member of db_accessadmin
// drops a user, and reads HAS_PERMS_BY_NAME 0 for ALTER, CONTROL and
// ALTER ANY SCHEMA on the database alike. Every right in gate.ObjectWriteRights()
// is one of those three or is scoped to a schema or an object, and a user is
// neither — so the two items were withheld from exactly the fixed role that
// exists to perform them, while User Properties, gating on ALTER ANY USER,
// stayed writable on the same node. db_securityadmin and a database role are
// the same case one name over.
func TestDbAccessadminKeepsRenameAndDeleteOnAUser(t *testing.T) {
	for _, tc := range []struct {
		node  NodeType
		right string
	}{
		{NodeUser, "ALTER ANY USER"},
		{NodeDatabaseRole, "ALTER ANY ROLE"},
	} {
		// The narrow right and nothing else, with the three wide ones the old
		// set asked about all answered 0 — the live shape exactly.
		sc := probedConn(t, "appdb", nil, nil,
			[]string{tc.right}, []string{"ALTER", "CONTROL", "ALTER ANY SCHEMA"})
		// The empty schema is what a user node actually carries.
		if !gate.AllowsOn(sc, "appdb", "", "bob", objectOpRights(tc.node)...) {
			t.Errorf("%v: Rename/Delete withheld from a principal holding %s", tc.node, tc.right)
		}
		// The other half: holding none of them still withholds, or the entry
		// would just be another unconditional yes.
		none := probedConn(t, "appdb", nil, nil, nil,
			[]string{tc.right, "ALTER", "CONTROL", "ALTER ANY SCHEMA"})
		if gate.AllowsOn(none, "appdb", "", "bob", objectOpRights(tc.node)...) {
			t.Errorf("%v: Rename/Delete offered to a principal holding nothing", tc.node)
		}
	}
}

// principalDeniedConn is a login holding ALTER ANY USER at database scope with
// a class-4 DENY of ALTER recorded on the named principals — the live shape
// exactly: HAS_PERMS_BY_NAME says 1 at database scope, and only the catalog
// rows say the write is refused on those two.
func principalDeniedConn(t *testing.T, denied ...string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, withPrincipalDenials(
		capabilityResponses(true, nil, nil,
			[]string{"ALTER ANY USER", "ALTER ANY ROLE"}, []string{"ALTER", "CONTROL"}),
		"ALTER", denied...)...)
	sc.ProbeCapabilities(sc.Server.Context())
	sc.DatabaseCapabilities(context.Background(), "appdb")
	return sc
}

// TestAPrincipalDenialWithholdsRenameAndDeleteOnThatUser is the class-4 arm's
// reason, verified live on majors 13, 14 and 17 (2026-09-04, identical on all
// three): a principal holding ALTER ANY USER at database scope is refused both
// ALTER USER ... WITH NAME and DROP USER on a user carrying DENY ALTER, and
// HAS_PERMS_BY_NAME still answers 1 for ALTER ANY USER throughout — so nothing
// but the catalog rows can tell the gate to withhold.
func TestAPrincipalDenialWithholdsRenameAndDeleteOnThatUser(t *testing.T) {
	sc := principalDeniedConn(t, "bob")
	rights := objectOpRights(NodeUser)
	// A user node carries an empty schema and its own name as the object.
	if gate.AllowsOn(sc, "appdb", "", "bob", rights...) {
		t.Error("Rename/Delete offered on a user carrying a class-4 DENY")
	}
	// The other half, and the one that keeps the arm safe: the denial is on
	// bob alone, and every other user is still writable through the same
	// database-wide grant.
	if !gate.AllowsOn(sc, "appdb", "", "carol", rights...) {
		t.Error("a denial on one user withheld the action on every other")
	}
}

// TestARoleDenialWithholdsNoRenameOrDrop pins the asymmetry rather than an
// omission. gosmo records class-4 DENY rows for database roles as well — they
// are the same class and the catalog does not distinguish them — but SQL Server
// checks ALTER ANY ROLE at database scope for DROP ROLE and ALTER ROLE ... WITH
// NAME and performs both with the DENY in place, verified live on all three
// majors. Gating the explorer's Rename/Delete on it would withhold two items
// the server allows, so gate.AlterAnyDBRole deliberately declares no
// deniedOnPrincipal.
//
// Rename and drop only: the same DENY *does* withhold ADD/DROP MEMBER, which
// is gate.AlterAnyDBRoleMembers' reason — see
// TestARoleDenialWithholdsMembershipButNotTheRename.
func TestARoleDenialWithholdsNoRenameOrDrop(t *testing.T) {
	sc := principalDeniedConn(t, "auditors")
	if !gate.AllowsOn(sc, "appdb", "", "auditors", objectOpRights(NodeDatabaseRole)...) {
		t.Error("a class-4 DENY on a role withheld Rename/Delete, which SQL Server permits")
	}
}

// TestATableSharingAUsersNameIsNotDenied. gate.ObjectDenial is asked about a table
// by name just as it is about a user, so the arm has to be discriminated by the
// right rather than by the node — a table called "bob" beside a denied user
// "bob" is the collision that makes that non-obvious.
func TestATableSharingAUsersNameIsNotDenied(t *testing.T) {
	sc := principalDeniedConn(t, "bob")
	if !gate.AllowsOn(sc, "appdb", "Sales", "bob", objectOpRights(NodeTable)...) {
		t.Error("a table sharing a denied user's name lost its Rename/Move/Delete")
	}
}

// TestTheMenuNoteNamesTheDeniedPrincipal. Two switches over gate.Site need
// every new case, not one — gate.DeniedText and the note switch in gateOn — and
// missing the second is invisible to every other test, which is how the
// database case shipped reading "denied on this object". The note must also
// name the class-4 permission rather than the right: the DENY row says ALTER,
// while the right asked about is the database-wide ALTER ANY USER.
//
// "principal", not "user": class 4 records database roles as well, and the
// Members page asks this same question about a role (see
// gate.AlterAnyDBRoleMembers). The gate is handed a name and cannot tell which
// it is, so the sentence must be true of both.
func TestTheMenuNoteNamesTheDeniedPrincipal(t *testing.T) {
	sc := principalDeniedConn(t, "bob")
	rights := objectOpRights(NodeUser)
	item := gate.ItemOn(controls.MenuItem{Label: "Delete..."}, sc, "appdb", "", "bob", rights...)
	if want := "ALTER denied on principal bob"; item.Note != want {
		t.Errorf("menu note = %q, want %q", item.Note, want)
	}
	r, at, denied := gate.DeniedOn(sc, "appdb", "", "bob", rights...)
	if !denied {
		t.Fatal("gate.DeniedOn reported no denial")
	}
	if want := "ALTER is denied on principal bob."; gate.DeniedText(r, at) != want {
		t.Errorf("gate.DeniedText = %q, want %q", gate.DeniedText(r, at), want)
	}
}

// TestARoleDenialWithholdsMembershipButNotTheRename is the split the two
// ALTER ANY ROLE rights exist for, and the reason it cannot be decided per
// object: under DENY ALTER ON ROLE::r, verified live 2026-09-04 on majors 13
// and 17, the server refuses ALTER ROLE r ADD MEMBER and allows both
// ALTER ROLE r WITH NAME and DROP ROLE r — with HAS_PERMS_BY_NAME reporting 0
// for ALTER on the role throughout.
//
// Gating the whole dialog on the DENY would take away a rename the server
// performs; gating none of it offers a membership edit the server refuses with
// Msg 15151 after the user has ticked the boxes.
func TestARoleDenialWithholdsMembershipButNotTheRename(t *testing.T) {
	sc := principalDeniedConn(t, "sales_role")

	if gate.AllowsOn(sc, "appdb", "", "sales_role", gate.AlterAnyDBRoleMembers) {
		t.Error("Members offered on a role carrying a class-4 DENY")
	}
	if !gate.AllowsOn(sc, "appdb", "", "sales_role", gate.AlterAnyDBRole) {
		t.Error("the plain right withheld a rename the server allows")
	}
	// The denial is on that role alone; every other role is still editable
	// through the same database-wide grant.
	if !gate.AllowsOn(sc, "appdb", "", "hr_role", gate.AlterAnyDBRoleMembers) {
		t.Error("a denial on one role withheld membership on every other")
	}
}

// TestUserMembershipDeclaresNoUserDenialArm pins a deliberate absence. With
// ALTER ANY ROLE, ALTER ROLE <user-defined> ADD/DROP MEMBER u succeeds under DENY
// ALTER or DENY CONTROL ON USER::u (probed on majors 13, 14 and 17, 2026-12-22).
// An earlier probe read a refusal off db_datareader, which only db_owner may
// change, DENY or no DENY.
func TestUserMembershipDeclaresNoUserDenialArm(t *testing.T) {
	sc := principalDeniedConn(t, "bob")
	pages := userPropPages(nil, sc, "appdb", "bob")
	page := func(title string) propPage {
		i := slices.IndexFunc(pages, func(p propPage) bool { return p.title == title })
		if i < 0 {
			t.Fatalf("Database User Properties has no %q page", title)
		}
		return pages[i]
	}
	if got := pageReadOnlyReason(t.Context(), sc, page("Membership")); got != "" {
		t.Errorf("Membership is read-only for a user carrying a class-4 DENY: %q", got)
	}
	// The same DENY does withhold the rename: the fixture's denial is live.
	if pageReadOnlyReason(t.Context(), sc, page("General")) == "" {
		t.Error("General is editable for a user carrying a class-4 DENY")
	}
}

// TestMembershipPagesAreGatedOnThePrincipalTheyEdit pins the wiring
// TestARoleDenialWithholdsMembershipButNotTheRename cannot see. It asks
// gate.AllowsOn directly; what actually
// reaches it on a Properties dialog is the page's own requires/requiresObject,
// and a page left on withRequires — no object — asks the class-4 question about
// nothing and withholds nothing, silently.
func TestMembershipPagesAreGatedOnThePrincipalTheyEdit(t *testing.T) {
	sc, _ := newGConn(t)

	for _, tc := range []struct {
		what   string
		pages  []propPage
		title  string
		object string
	}{
		{"Database Role Properties", rolePropPages(nil, sc, "appdb", "sales_role"), "Members", "sales_role"},
	} {
		i := slices.IndexFunc(tc.pages, func(p propPage) bool { return p.title == tc.title })
		if i < 0 {
			t.Fatalf("%s has no %q page", tc.what, tc.title)
		}
		p := tc.pages[i]
		if p.requiresObject != tc.object {
			t.Errorf("%s > %s asks about object %q, want %q — the class-4 arm is never reached",
				tc.what, tc.title, p.requiresObject, tc.object)
		}
		if !slices.ContainsFunc(p.requires, func(r gate.Right) bool { return r.DeniedOnPrincipal != "" }) {
			t.Errorf("%s > %s declares no right carrying deniedOnPrincipal, so a DENY on %s is invisible to it",
				tc.what, tc.title, tc.object)
		}
	}
}

// serverDeniedConn is principalDeniedConn at server scope: a connection whose
// login holds the three server-wide ALTER ANY rights and carries one explicit
// class-101/105 DENY per name given, on the securable kind named.
//
// It is not a sysadmin — capabilityResponses scripts no role rows — which
// matters, because gate.ObjectDenial's first act is to let a sysadmin past every
// arm below it.
func serverDeniedConn(t *testing.T, kind gosmo.ServerSecurableKind, denied ...string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConn(t, withServerDenials(
		capabilityResponses(true,
			[]string{"ALTER ANY LOGIN", "ALTER ANY SERVER ROLE", "ALTER ANY ENDPOINT"}, nil, nil, nil),
		kind, "ALTER", denied...)...)
	sc.ProbeCapabilities(sc.Server.Context())
	return sc
}

// TestALoginDenialWithholdsEveryWriteOnTheLogin. The login's class-101 DENY is
// all-or-nothing — DENY ALTER ON LOGIN::x refuses ALTER LOGIN and DROP LOGIN
// alike, verified live on majors 13 and 17 — so the single arm on
// gate.AlterAnyLogin has to reach Properties, Rename and Delete together.
//
// The server-wide ALTER ANY LOGIN reads *granted* throughout, which is the
// whole point: nothing but the catalog read can tell that the write will fail,
// and before this arm existed the user filled in the rename dialog and met
// Msg 15151.
func TestALoginDenialWithholdsEveryWriteOnTheLogin(t *testing.T) {
	sc := serverDeniedConn(t, gosmo.ServerSecurableLogin, "gate_login")

	if !gate.Allows(sc, "", gate.AlterAnyLogin) {
		t.Fatal("the server-wide grant did not read back; this fixture no longer isolates the DENY")
	}
	if gate.AllowsOn(sc, "", "", "gate_login", objectOpRights(NodeLogin)...) {
		t.Error("Rename/Delete offered on a login carrying a class-101 DENY")
	}
	if gate.AllowsOn(sc, "", "", "gate_login", gate.AlterAnyLogin) {
		t.Error("Login Properties offered on a login carrying a class-101 DENY")
	}
	// The denial is on that login alone; every other one is still editable
	// through the same server-wide grant.
	if !gate.AllowsOn(sc, "", "", "other_login", objectOpRights(NodeLogin)...) {
		t.Error("a denial on one login withheld the writes on every other")
	}
}

// TestAServerRoleDenialWithholdsMembershipButNotTheRename is the split the two
// ALTER ANY SERVER ROLE rights exist for, and the server-scope twin of
// TestARoleDenialWithholdsMembershipButNotTheRename: under
// DENY ALTER ON SERVER ROLE::r, verified live on majors 13 and 17, the server
// refuses ADD/DROP MEMBER and allows both ALTER SERVER ROLE ... WITH NAME and
// DROP SERVER ROLE.
//
// Gating the whole dialog on the DENY would take away a rename the server
// performs; gating none of it offers a membership edit it refuses with
// Msg 15151 after the user has ticked the boxes.
func TestAServerRoleDenialWithholdsMembershipButNotTheRename(t *testing.T) {
	sc := serverDeniedConn(t, gosmo.ServerSecurableServerRole, "gate_role")

	if gate.AllowsOn(sc, "", "", "gate_role", gate.AlterAnyServerRoleMembers) {
		t.Error("Members offered on a server role carrying a class-101 DENY")
	}
	if !gate.AllowsOn(sc, "", "", "gate_role", gate.AlterAnyServerRole) {
		t.Error("the plain right withheld a rename the server allows")
	}
	if !gate.AllowsOn(sc, "", "", "gate_role", objectOpRights(NodeServerRole)...) {
		t.Error("Rename/Delete withheld on a server role, which the server permits under this DENY")
	}
	if !gate.AllowsOn(sc, "", "", "other_role", gate.AlterAnyServerRoleMembers) {
		t.Error("a denial on one server role withheld membership on every other")
	}
}

// TestALoginDenialDoesNotWithholdAServerRoleOrEndpointOfTheSameName. The three
// kinds share one class-101/105 map and are told apart by gosmo's key alone,
// so the arm has to be discriminated by the right's declared kind — and the
// consequence of getting it wrong is not symmetric: a login's all-or-nothing
// answer read for a server role would grey a rename the server performs.
func TestALoginDenialDoesNotWithholdAServerRoleOrEndpointOfTheSameName(t *testing.T) {
	sc := serverDeniedConn(t, gosmo.ServerSecurableLogin, "shared")

	if gate.AllowsOn(sc, "", "", "shared", gate.AlterAnyLogin) {
		t.Fatal("the login's own denial did not read back")
	}
	if !gate.AllowsOn(sc, "", "", "shared", gate.AlterAnyServerRoleMembers) {
		t.Error("a login's DENY withheld a server role's membership edits")
	}
	if !gate.AllowsOn(sc, "", "", "shared", gate.AlterAnyEndpoint) {
		t.Error("a login's DENY withheld an endpoint's ALTER")
	}
}

// TestAnEndpointDenialWithholdsItsStateChanges. The endpoint's class is 105
// rather than 101 and its refusal is Msg 6004 rather than 15151, but the arm
// is the same shape: Start/Stop/Disable and Delete all write ALTER/DROP
// ENDPOINT, and the server-wide ALTER ANY ENDPOINT does not survive the DENY.
func TestAnEndpointDenialWithholdsItsStateChanges(t *testing.T) {
	sc := serverDeniedConn(t, gosmo.ServerSecurableEndpoint, "gate_ep")

	if gate.AllowsOn(sc, "", "", "gate_ep", gate.AlterAnyEndpoint) {
		t.Error("an endpoint's writes were offered under a class-105 DENY")
	}
	if !gate.AllowsOn(sc, "", "", "other_ep", gate.AlterAnyEndpoint) {
		t.Error("a denial on one endpoint withheld the writes on every other")
	}
	// New Endpoint names no securable, so the arm is never asked and the
	// folder item stays offered — a DENY on one endpoint says nothing about
	// creating another.
	if !gate.Allows(sc, "", gate.AlterAnyEndpoint) {
		t.Error("a DENY on one endpoint withheld New Endpoint, which it does not refuse")
	}
}

// TestASysadminIsNotWithheldByAServerDenial. The probe's principal set includes
// public, so a DENY made to public is recorded for a sysadmin too — whose write
// SQL Server then performs anyway. gate.ObjectDenial's first act is the bypass, and
// the server arm sits above the dbName guard, which is exactly where a new arm
// can end up on the wrong side of it.
func TestASysadminIsNotWithheldByAServerDenial(t *testing.T) {
	// capabilityResponsesWithRoles scripts *database* role rows; sysadmin is a
	// fixed server role and has to be answered by the server probe, so the row
	// goes in by hand.
	responses := withServerDenials(
		capabilityResponses(true, []string{"ALTER ANY LOGIN"}, nil, nil, nil),
		gosmo.ServerSecurableLogin, "ALTER", "gate_login")
	for i, r := range responses {
		if r.match == "IS_SRVROLEMEMBER" {
			r.rows = append(r.rows, []driver.Value{"R", "sysadmin", int64(1)})
			responses[i] = r
		}
	}
	sc, _ := newGConn(t, responses...)
	sc.ProbeCapabilities(sc.Server.Context())

	if !gate.AllowsOn(sc, "", "", "gate_login", gate.AlterAnyLogin) {
		t.Error("a sysadmin was withheld by a server-class DENY the server ignores for them")
	}
}

// TestTheMenuNoteNamesTheDeniedServerSecurable. Two switches over gate.Site
// need every new case, not one — gate.DeniedText and the note switch in gateOn —
// and missing the second is invisible to every other test, which is how the
// class-4 case shipped reading "denied on this object".
//
// The sentence names the *kind* where the class-4 one says the vaguer
// "principal": the right declared which securable it asked about, and "denied
// on gate_login" would not tell a login from an endpoint beside it.
func TestTheMenuNoteNamesTheDeniedServerSecurable(t *testing.T) {
	sc := serverDeniedConn(t, gosmo.ServerSecurableLogin, "gate_login")
	rights := objectOpRights(NodeLogin)
	item := gate.ItemOn(controls.MenuItem{Label: "Delete..."}, sc, "", "", "gate_login", rights...)
	if want := "ALTER denied on login gate_login"; item.Note != want {
		t.Errorf("menu note = %q, want %q", item.Note, want)
	}
	r, at, denied := gate.DeniedOn(sc, "", "", "gate_login", rights...)
	if !denied {
		t.Fatal("gate.DeniedOn reported no denial")
	}
	if want := "ALTER is denied on login gate_login."; gate.DeniedText(r, at) != want {
		t.Errorf("gate.DeniedText = %q, want %q", gate.DeniedText(r, at), want)
	}
}

// TestServerScopedPagesAreGatedOnTheSecurableTheyEdit pins the wiring the tests
// above cannot see — TestMembershipPagesAreGatedOnThePrincipalTheyEdit at
// server scope. They ask gate.AllowsOn directly; what actually reaches it on a
// Properties dialog is the page's own requires/requiresObject, and a page left
// on withRequires — no object — asks the server-class question about nothing
// and withholds nothing, silently.
func TestServerScopedPagesAreGatedOnTheSecurableTheyEdit(t *testing.T) {
	sc, _ := newGConn(t)

	for _, tc := range []struct {
		what   string
		pages  []propPage
		title  string
		object string
	}{
		{"Login Properties", loginPropPages(nil, sc, "gate_login"), "General", "gate_login"},
		{"Login Properties", loginPropPages(nil, sc, "gate_login"), "Status", "gate_login"},
		{"Server Role Properties", serverRolePropPages(sc, "gate_role"), "Members", "gate_role"},
	} {
		i := slices.IndexFunc(tc.pages, func(p propPage) bool { return p.title == tc.title })
		if i < 0 {
			t.Fatalf("%s has no %q page", tc.what, tc.title)
		}
		p := tc.pages[i]
		if p.requiresObject != tc.object {
			t.Errorf("%s > %s asks about object %q, want %q — the server-class arm is never reached",
				tc.what, tc.title, p.requiresObject, tc.object)
		}
		if !slices.ContainsFunc(p.requires, func(r gate.Right) bool { return r.DeniedOnServer != "" }) {
			t.Errorf("%s > %s declares no right carrying deniedOnServer, so a DENY on %s is invisible to it",
				tc.what, tc.title, tc.object)
		}
	}
}

// TestLoginServerRolesDeclaresNoServerDenialArm pins a deliberate absence, the
// way TestARoleDenialWithholdsNoRenameOrDrop does one scope down. Login
// Properties > Server Roles writes ALTER SERVER ROLE r ADD/DROP MEMBER, and at
// server scope, as at database scope, a DENY on the *login* being added
// does not refuse it: measured on majors 13 and 17, 2026-09-05. A login-kind
// arm here would grey a page the server writes.
func TestLoginServerRolesDeclaresNoServerDenialArm(t *testing.T) {
	sc, _ := newGConn(t)
	pages := loginPropPages(nil, sc, "gate_login")
	i := slices.IndexFunc(pages, func(p propPage) bool { return p.title == "Server Roles" })
	if i < 0 {
		t.Fatal("Login Properties has no Server Roles page")
	}
	if slices.ContainsFunc(pages[i].requires, func(r gate.Right) bool { return r.DeniedOnServer != "" }) {
		t.Error("Login Properties > Server Roles declares a server-class DENY arm; " +
			"the server permits a denied login to be added to an undenied role")
	}
}

// TestAnAvailabilityGroupDenialWithholdsEveryGroupWrite. The class-108 DENY is
// the login's all-or-nothing shape: probed live on the two-node cluster
// 2026-09-05, every ALTER AVAILABILITY GROUP — the options SET, ADD/REMOVE
// DATABASE, MODIFY REPLICA and FAILOVER — is refused Msg 15151 while the
// server-wide ALTER ANY AVAILABILITY GROUP reads 1.
func TestAnAvailabilityGroupDenialWithholdsEveryGroupWrite(t *testing.T) {
	sc, _ := newGConn(t, withAGAnswers(
		capabilityResponses(true, []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil, nil),
		[]string{"AAG2"}, []string{"AAG1"})...)
	sc.ProbeCapabilities(sc.Server.Context())

	if !gate.Allows(sc, "", gate.AlterAnyAG) {
		t.Fatal("the server-wide grant did not read back; this fixture no longer isolates the DENY")
	}
	if gate.AllowsOn(sc, "", "", "AAG1", gate.AlterAnyAG) {
		t.Error("a group's writes were offered under a class-108 DENY")
	}
	if !gate.AllowsOn(sc, "", "", "AAG2", gate.AlterAnyAG) {
		t.Error("a denial on one group withheld the writes on every other")
	}
	// New Availability Group names no group, so the arm is never asked — a
	// DENY on one group says nothing about creating another.
	if !gate.Allows(sc, "", gate.AlterAnyAG) {
		t.Error("a DENY on one group withheld New Availability Group")
	}
}

// TestAGroupIsNotDeniedWhenTheWideRightIsMissing pins the guard that makes the
// class-108 arm readable at all. gosmo answers this scope with
// HAS_PERMS_BY_NAME, whose 0 means "denied on this group" *or* "holds nothing
// here" — so the arm fires only while the server-wide right is held. Without
// the guard every login lacking ALTER ANY AVAILABILITY GROUP is told the group
// is denied instead of which right to ask for.
func TestAGroupIsNotDeniedWhenTheWideRightIsMissing(t *testing.T) {
	sc, _ := newGConn(t, withAGAnswers(
		capabilityResponses(true, nil, []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil),
		nil, []string{"AAG1"})...)
	sc.ProbeCapabilities(sc.Server.Context())

	if _, _, denied := gate.DeniedOn(sc, "", "", "AAG1", gate.AlterAnyAG); denied {
		t.Error("a login holding no availability-group right was told the group is denied")
	}
	item := gate.ItemOn(controls.MenuItem{Label: "Add Database..."}, sc, "", "", "AAG1", gate.AlterAnyAG)
	if want := "needs ALTER ANY AVAILABILITY GROUP"; item.Note != want {
		t.Errorf("menu note = %q, want %q", item.Note, want)
	}
}

// TestTheMenuNoteNamesTheDeniedAvailabilityGroup. gate.Site's third new case,
// and the third pair of switches that has to grow together — see
// TestTheMenuNoteNamesTheDeniedServerSecurable.
func TestTheMenuNoteNamesTheDeniedAvailabilityGroup(t *testing.T) {
	sc, _ := newGConn(t, withAGAnswers(
		capabilityResponses(true, []string{"ALTER ANY AVAILABILITY GROUP"}, nil, nil, nil),
		nil, []string{"AAG1"})...)
	sc.ProbeCapabilities(sc.Server.Context())

	item := gate.ItemOn(controls.MenuItem{Label: "Delete Availability Group..."}, sc, "", "", "AAG1", gate.AlterAnyAG)
	if want := "ALTER denied on availability group AAG1"; item.Note != want {
		t.Errorf("menu note = %q, want %q", item.Note, want)
	}
	r, at, denied := gate.DeniedOn(sc, "", "", "AAG1", gate.AlterAnyAG)
	if !denied {
		t.Fatal("gate.DeniedOn reported no denial")
	}
	if want := "ALTER is denied on availability group AAG1."; gate.DeniedText(r, at) != want {
		t.Errorf("gate.DeniedText = %q, want %q", gate.DeniedText(r, at), want)
	}
}

// TestAvailabilityGroupPagesAreGatedOnTheGroupTheyEdit is
// TestServerScopedPagesAreGatedOnTheSecurableTheyEdit for class 108: a page
// left on plain withRequires asks the group question about "" and withholds
// nothing, silently.
func TestAvailabilityGroupPagesAreGatedOnTheGroupTheyEdit(t *testing.T) {
	sc, _ := newGConn(t)

	for _, tc := range []struct {
		what  string
		pages []propPage
	}{
		{"Availability Group Properties", agPropPages(sc, "AAG1")},
		{"AG Listener Properties", agListenerPropPages(sc, "AAG1", "ubuaag")},
	} {
		for _, p := range tc.pages {
			if len(p.requires) == 0 {
				continue
			}
			if !slices.ContainsFunc(p.requires, func(r gate.Right) bool { return r.DeniedOnAG != "" }) {
				continue
			}
			if p.requiresObject != "AAG1" {
				t.Errorf("%s > %s asks about object %q, want \"AAG1\" — the class-108 arm is never reached",
					tc.what, p.title, p.requiresObject)
			}
		}
	}
}
