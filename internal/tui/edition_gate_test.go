package tui

import (
	"context"
	"slices"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// probedAzureConn is probedConn for a Managed Instance: every right granted,
// so nothing the tests below see is withheld for a permission reason and the
// edition is the only thing left that can withhold anything.
func probedAzureConn(t *testing.T, dbName string) *db.ServerConn {
	t.Helper()
	sc, _ := newGConnOnAzureMI(t, capabilityResponses(true,
		[]string{"ALTER ANY DATABASE", "CREATE ANY DATABASE", "CONTROL SERVER"}, nil,
		[]string{"BACKUP DATABASE", "ALTER", "CONTROL"}, nil)...)
	sc.ProbeCapabilities(sc.Server.Context())
	if dbName != "" {
		sc.DatabaseCapabilities(context.Background(), dbName)
	}
	return sc
}

func TestTheEditionGateOnlyFiresOnAzure(t *testing.T) {
	onPrem := probedConn(t, "", []string{"ALTER ANY DATABASE"}, nil, nil, nil)
	item := gateAzure(controls.MenuItem{Label: "Detach Database..."}, onPrem)
	if item.Enabled != nil && !item.Enabled() {
		t.Error("an on-premises instance lost an action to the edition gate")
	}
	if item.Note != "" {
		t.Errorf("Note = %q on an instance the gate does not apply to", item.Note)
	}
	if gateAzure(controls.MenuItem{}, nil).Enabled != nil {
		t.Error("a nil connection was gated — unknown must fail open")
	}
}

// TestAnEditionWithheldItemCarriesTheEditionNote. The note is the only chance
// to say why, and "needs CONTROL" — what the permission gate would have said —
// sends the user after a right that cannot help: MI has no sp_detach_db at all.
// "N/A" says the same thing in the width a menu has.
func TestAnEditionWithheldItemCarriesTheEditionNote(t *testing.T) {
	sc := probedAzureConn(t, "")
	item := gateAzure(gate.Item(controls.MenuItem{Label: "Detach Database..."},
		sc, "", gate.ControlDB, gate.AlterAnyDatabase), sc)

	if item.Enabled() {
		t.Error("Detach Database is still offered on a Managed Instance")
	}
	if item.Note != "N/A" {
		t.Errorf("Note = %q, want the short edition note", item.Note)
	}
	if item.NoteWhen != nil && !item.NoteWhen() {
		t.Error("the edition note is suppressed on the item it describes")
	}
}

// TestAnAzureDatabaseMenuWithholdsWhatTheEditionRefuses is the wiring test:
// every right is granted, so anything grey here is grey for the edition.
func TestAnAzureDatabaseMenuWithholdsWhatTheEditionRefuses(t *testing.T) {
	a := newTestApp()
	sc := probedAzureConn(t, "appdb")
	node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", DBState: "ONLINE", conn: sc}}

	on, off := gatedLabels(a.contextMenuItemsForNode(node))
	for _, want := range []string{"Take Database Offline", "Detach Database..."} {
		if !slices.Contains(off, want) {
			t.Errorf("%q is still offered on a Managed Instance, which refuses it", want)
		}
	}
	for _, want := range []string{"New Query", "View Backup History", "Properties..."} {
		if !slices.Contains(on, want) {
			t.Errorf("%q was withheld, and the edition supports it", want)
		}
	}

	folder := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases, conn: sc}}
	on, off = gatedLabels(a.contextMenuItemsForNode(folder))
	if !slices.Contains(off, "Attach Database...") {
		t.Error("Attach Database is still offered on a Managed Instance")
	}
	// New Database works there — only its file and filegroup fields do not.
	if !slices.Contains(on, "New Database...") {
		t.Error("New Database was withheld, and a bare CREATE DATABASE works on a Managed Instance")
	}
}

// TestNewDatabaseWithholdsTheFileFieldsOnAzure. CREATE DATABASE works on a
// Managed Instance only with no file or filegroup clause at all (Msg 41918),
// which is what a blank file section emits — so the rows are read-only and the
// dialog stays usable, rather than the whole dialog being withheld.
func TestNewDatabaseWithholdsTheFileFieldsOnAzure(t *testing.T) {
	pf := &ndbPrefetch{
		loginNames:    []string{"sa"},
		modelRecovery: "FULL",
		modelCompat:   160,
		defaultOwner:  "sa",
	}

	azure := probedAzureConn(t, "")
	f, _, _, _, _ := buildNewDatabaseGeneralPage(azure, pf)
	for _, label := range []string{"Logical name", "Path", "Initial size", "Growth", "Recovery model"} {
		if editableRowNamed(f, label) {
			t.Errorf("%q is still editable on a Managed Instance", label)
		}
	}
	// The identity fields are the whole point of the page and must survive.
	for _, label := range []string{"Database name", "Collation", "Compatibility level"} {
		if !editableRowNamed(f, label) {
			t.Errorf("%q was withheld, and a Managed Instance accepts it", label)
		}
	}

	onPrem := probedConn(t, "", nil, nil, nil, nil)
	f, _, _, _, _ = buildNewDatabaseGeneralPage(onPrem, pf)
	for _, label := range []string{"Logical name", "Path", "Recovery model"} {
		if !editableRowNamed(f, label) {
			t.Errorf("%q lost its editor on an on-premises instance", label)
		}
	}
}

// editableRowNamed reports whether the form has an editable row with this
// label: focusable and not under its own read-only gate, which is the
// observable difference the edition gate makes. Focusable alone no longer
// tells: a read-only row still takes focus so Ctrl+C can copy it.
func editableRowNamed(f *propsheet.Form, label string) bool {
	for _, r := range f.Rows() {
		type labeled interface{ Label() string }
		l, ok := r.(labeled)
		if !ok || l.Label() != label {
			continue
		}
		type gated interface{ ReadOnly() bool }
		if g, ok := r.(gated); ok && g.ReadOnly() {
			continue
		}
		if r.Focusable() {
			return true
		}
	}
	return false
}

// TestAnOnPremDatabaseMenuKeepsEverything is the other direction, and the one
// a gate wired to the wrong predicate fails.
func TestAnOnPremDatabaseMenuKeepsEverything(t *testing.T) {
	a := newTestApp()
	sc := probedConn(t, "appdb",
		[]string{"ALTER ANY DATABASE", "CREATE ANY DATABASE", "CONTROL SERVER"}, nil,
		[]string{"BACKUP DATABASE", "ALTER", "CONTROL"}, nil)
	node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, DBName: "appdb", DBState: "ONLINE", conn: sc}}
	qp := NewQueryPanel(a, "Query 1")
	qp.conn, qp.session, qp.database = sc, new(query.Session), "master"
	a.panels.AddPanel(qp)

	if _, off := gatedLabels(a.contextMenuItemsForNode(node)); len(off) != 0 {
		t.Errorf("items withheld on an on-premises instance: %v", off)
	}
}

// New Login and New User offer an Entra principal on the same servers: every
// Azure edition, whatever version it reports, and SQL Server 2022 or later.
func TestEntraPrincipalsOffered(t *testing.T) {
	tests := []struct {
		name    string
		info    *gosmo.ServerInfo
		offered bool
	}{
		{"no server info", nil, true},
		{"2016", &gosmo.ServerInfo{VersionMajor: 13, EngineEdition: 3}, false},
		{"2017", &gosmo.ServerInfo{VersionMajor: 14, EngineEdition: 2}, false},
		{"2019", &gosmo.ServerInfo{VersionMajor: 15, EngineEdition: 3}, false},
		{"2022", &gosmo.ServerInfo{VersionMajor: 16, EngineEdition: 3}, true},
		{"2025", &gosmo.ServerInfo{VersionMajor: 17, EngineEdition: 3}, true},
		{"Managed Instance reports 12", &gosmo.ServerInfo{VersionMajor: 12, EngineEdition: 8}, true},
		{"Azure SQL Database reports 12", &gosmo.ServerInfo{VersionMajor: 12, EngineEdition: 5}, true},
	}
	for _, tt := range tests {
		if got := entraPrincipalsOffered(tt.info); got != tt.offered {
			t.Errorf("%s: entraPrincipalsOffered = %v, want %v", tt.name, got, tt.offered)
		}
	}
}

// New Login's Authentication group follows entraPrincipalsOffered: gone on
// 2016, there on 2022 and on a Managed Instance.
func TestNewLoginOffersEntraOnlyWhereTheServerTakesIt(t *testing.T) {
	for _, tt := range []struct {
		name    string
		conn    func(*testing.T, ...fakeResponse) (*db.ServerConn, *gFake)
		offered bool
	}{
		{"2016", func(t *testing.T, r ...fakeResponse) (*db.ServerConn, *gFake) {
			return newGConnAtVersion(t, "13.0.6300.2", r...)
		}, false},
		{"2022", newGConn, true},
		{"Managed Instance", newGConnOnAzureMI, true},
	} {
		sc, _ := tt.conn(t)
		form, _, _ := buildNewLoginGeneralPage(sc, &nloginPrefetch{existingNames: newNameSet(""), dbNames: []string{"master"}})
		var auth *propsheet.RadioRow
		for _, r := range form.Rows() {
			if rr, ok := r.(*propsheet.RadioRow); ok && rr.Label() == "Authentication" {
				auth = rr
			}
		}
		if auth == nil {
			t.Fatalf("%s: no Authentication row", tt.name)
		}
		if got := slices.Contains(auth.Options(), "Microsoft Entra Authentication"); got != tt.offered {
			t.Errorf("%s: Entra offered = %v, want %v", tt.name, got, tt.offered)
		}
	}
}
