//go:build livedb

package tui

import (
	"context"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
	"github.com/radix29/tuikit/layout"
)

var liveValueTreeProfile = flag.String("live-value-tree-profile", "", "saved profile for the live value tree test")

// Show Value on the JSON and XML payloads of HealthClinic's health.HealthLogs,
// a standing fixture the test creates when missing and leaves in place: the tree for
// nested, pretty-printed, escaped, duplicate-key and ~50 KB values, a member's
// raw JSON or an element's markup on Copy, the plain popup for text and broken
// JSON, the text panel over 100 KB, and a top-level FOR JSON / FOR XML result
// as one value, not its 2,033-character chunk rows. Writes only that fixture.
//
//	go test -tags livedb ./internal/tui -run TestLiveValueTree -v -live-value-tree-profile SqlServer
func TestLiveValueTree(t *testing.T) {
	if *liveValueTreeProfile == "" {
		t.Skip("no -live-value-tree-profile")
	}
	cfg, err := readLiveIndexKeysConfig()
	if err != nil {
		t.Fatal(err)
	}
	opts, err := cfg.ProfileByName(*liveValueTreeProfile)
	if err != nil {
		t.Fatal(err)
	}
	opts.Database = "HealthClinic"
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	sc, err := db.Connect(ctx, opts, db.RoleExplorer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sc.Close)
	var database string
	var logs int
	pool := sc.Server.DB()
	if err := pool.QueryRowContext(ctx, "SELECT DB_NAME()").Scan(&database); err != nil || database != "HealthClinic" {
		t.Fatalf("DB_NAME() = %q, %v", database, err)
	}
	if _, err := pool.ExecContext(ctx, healthLogsSetup); err != nil {
		t.Fatalf("health.HealthLogs setup: %v", err)
	}
	if err := pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM health.HealthLogs").Scan(&logs); err != nil || logs != 16 {
		t.Fatalf("%d health.HealthLogs, %v; want the 16 healthLogsSetup inserts", logs, err)
	}

	a, s := newStatusTestApp(t, 120, 40)
	a.setScreen(liveScreen{presentingScreen{s}, make(chan tcell.Event, 1)})
	a.connections = append(a.connections, sc)
	t.Cleanup(func() {
		for a.panels.Count() > 0 {
			a.closePanelAt(a.panels.Count() - 1)
		}
	})
	qp := a.openQueryWithTextThen(sc, "HealthClinic", "", nil)
	wait := func(what string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !done() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: timed out; status %q", what, a.statusText)
			}
			a.drainPending()
			time.Sleep(5 * time.Millisecond)
		}
	}
	wait("connect", func() bool { return qp.session != nil && qp.connectingTo == "" })
	d := a.valueTreeDialog()
	// show runs sql in qp and Show Values its first cell, as a double-click
	// does, after closing whatever the last one opened.
	show := func(sql string) {
		t.Helper()
		if d.Visible() {
			d.Hide()
		}
		qp.results.DismissOverlay()
		a.panels.SetActiveIndex(a.panels.FindIndex(func(p layout.Panel) bool { return p == qp }))
		a.focusPanels()
		qp.editor.SetText(sql)
		qp.Execute()
		wait(sql, func() bool { return !qp.executing })
		if rows := qp.results.Data().Rows; rows == nil || rows.Len() != 1 && !strings.Contains(sql, " FOR ") {
			t.Fatalf("%q: want one row; status %q", sql, a.statusText)
		}
		qp.results.SetSelectedCell(0, 0)
		qp.results.ShowValue()
		a.modals.Sync()
	}
	payload := func(source string) string {
		return "SELECT Payload FROM health.HealthLogs WHERE Source = N'" + source + "'"
	}
	tree := func(what string, rows int) {
		t.Helper()
		if !d.Visible() || d.tree.RowCount() != rows {
			t.Fatalf("%s: tree %v, rows %d, want %d; status %q", what, d.Visible(), d.tree.RowCount(), rows, a.statusText)
		}
	}
	keys := func(ks ...tcell.Key) {
		for _, k := range ks {
			d.HandleKey(treeKey(k))
		}
		a.modals.Sync()
	}
	copied := func(what, want string) {
		t.Helper()
		if text, ok := core.ClipboardCopyText(a.activeClipboardTarget()); !ok || text != want {
			t.Errorf("%s: copied %q, %v; want %q", what, text, ok, want)
		}
	}

	show(payload("vitals"))
	tree("vitals", 6)
	if d.Title() != "Payload" {
		t.Errorf("title %q", d.Title())
	}
	keys(tcell.KeyDown, tcell.KeyDown)
	copied("vitals name", `"Đorđe Šćepanović"`)
	keys(tcell.KeyDown, tcell.KeyRight, tcell.KeyDown, tcell.KeyRight)
	copied("vitals.bp", `{"sys": 128, "dia": 84}`)

	show(payload("pretty"))
	tree("pretty", 4)
	keys(tcell.KeyDown, tcell.KeyDown, tcell.KeyRight, tcell.KeyDown)
	copied("pretty allergies[0]", `"penicillin"`)

	show(payload("escapes"))
	tree("escapes", 4)
	keys(tcell.KeyDown)
	if n := d.tree.SelectedNode(); n == nil || strings.ContainsAny(n.Label, "\n\t") {
		t.Errorf("escapes text row %+v is not one line", n)
	}
	copied("escapes text", `"line1\nline2\t\"quoted\" \\ backslash \u00e9 \ud83d\ude00"`)

	show(payload("dupkeys"))
	tree("dupkeys", 3)
	show(payload("empty"))
	tree("empty", 6)
	show(payload("array"))
	tree("array", 7)
	show(payload("numbers"))
	tree("numbers", 4)
	keys(tcell.KeyDown)
	copied("numbers big", "123456789012345678901234567890")
	show(payload("medium"))
	tree("medium (~50 KB)", 601)

	// XML, in nvarchar (sniffed) and as the xml type (declared).
	show(payload("xml-visit"))
	tree("xml-visit", 7)
	keys(tcell.KeyDown, tcell.KeyDown, tcell.KeyDown)
	copied("xml-visit patient", "<patient>Đorđe Šćepanović</patient>")
	show("SELECT CAST(Payload AS xml) AS Payload FROM health.HealthLogs WHERE Source = N'xml-visit'")
	tree("xml-visit as xml", 7)
	show(payload("xml-rows"))
	tree("xml-rows fragment", 3)

	// Plain text, an unclosed (so not JSON-shaped) value and NULL stay in the
	// grid's popup: no tree, no panel.
	for _, source := range []string{"plain", "broken", "null"} {
		panels := a.panels.Count()
		show(payload(source))
		if d.Visible() || !qp.results.OverlayActive() || a.panels.Count() != panels {
			t.Errorf("%s: tree %v, popup %v, panels %d -> %d", source, d.Visible(), qp.results.OverlayActive(), panels, a.panels.Count())
		}
	}

	// JSON- or XML-shaped but invalid: the text, saying why.
	for _, tc := range []struct{ sql, status string }{
		{`SELECT N'{"a": }' AS Payload`, "Not valid JSON — opened as text"},
		{`SELECT N'<a><b></a>' AS Payload`, "Not valid XML — opened as text"},
	} {
		panels := a.panels.Count()
		show(tc.sql)
		if d.Visible() || a.panels.Count() != panels+1 || a.statusText != tc.status {
			t.Errorf("%s: tree %v, panels %d -> %d, status %q", tc.sql, d.Visible(), panels, a.panels.Count(), a.statusText)
		}
	}

	panels := a.panels.Count()
	show(payload("bulk"))
	if d.Visible() || a.panels.Count() != panels+1 || a.statusText != "Value too large for the tree (> 100 KB) — opened as text" ||
		!strings.HasSuffix(a.activeQueryPanel().Title(), ".json") {
		t.Fatalf("bulk (~300 KB): tree %v, panels %d -> %d, status %q", d.Visible(), panels, a.panels.Count(), a.statusText)
	}

	// Top-level FOR JSON over every valid payload but bulk, ~50 KB with
	// medium: the grid keeps the server's ~25 chunk rows, as SSMS does, and
	// Show Value on the last one opens the whole document.
	show("SELECT LogId, Source, JSON_QUERY(Payload) AS Payload FROM health.HealthLogs " +
		"WHERE ISJSON(Payload) = 1 AND Source <> N'bulk' ORDER BY LogId FOR JSON PATH")
	if n := qp.results.Data().Rows.Len(); n < 2 {
		t.Fatalf("FOR JSON came back as %d row(s), want its chunks", n)
	}
	d.Hide()
	qp.results.SetSelectedCell(qp.results.Data().Rows.Len()-1, 0)
	qp.results.ShowValue()
	a.modals.Sync()
	tree("top-level FOR JSON", 1+10)
	if d.Title() != "JSON" {
		t.Errorf("FOR JSON title %q", d.Title())
	}
	keys(tcell.KeyDown, tcell.KeyRight, tcell.KeyDown, tcell.KeyDown)
	copied("FOR JSON [0].Source", `"vitals"`)

	panels = a.panels.Count()
	show("SELECT TOP 500 name, object_id FROM sys.all_objects ORDER BY object_id FOR XML PATH")
	tree("top-level FOR XML", 1+500)
	if a.panels.Count() != panels || d.Title() != "XML" {
		t.Errorf("top-level FOR XML: panels %d -> %d, title %q", panels, a.panels.Count(), d.Title())
	}

	// Cut at Max fetch rows, the joined chunks are a fragment: it still opens
	// whole, as JSON text, saying why — not the grid's popup of one chunk.
	a.cfg.MaxFetchRows = 3
	t.Cleanup(func() { a.cfg.MaxFetchRows = 0 })
	panels = a.panels.Count()
	show("SELECT TOP 300 o.object_id, o.name, c.name AS col FROM sys.all_objects o " +
		"JOIN sys.all_columns c ON c.object_id = o.object_id ORDER BY o.object_id, c.column_id FOR JSON PATH")
	if p := a.activeQueryPanel(); d.Visible() || a.panels.Count() != panels+1 || p == nil ||
		len(p.editor.Text()) < 3*2000 || a.statusText != "Incomplete JSON: the result was cut at Max fetch rows (3)" {
		t.Errorf("FOR JSON cut at Max fetch rows: tree %v, panels %d -> %d, status %q", d.Visible(), panels, a.panels.Count(), a.statusText)
	}
}

// healthLogsSetup creates the fixture TestLiveValueTree reads, each part once:
// a JSON payload per Source, a broken one, plain text, a NULL, ~50 KB and
// ~300 KB FOR JSON arrays, an XML document and an XML fragment.
const healthLogsSetup = `IF DB_NAME() <> N'HealthClinic' THROW 50000, 'wrong database', 1;
IF SCHEMA_ID(N'health') IS NULL EXEC (N'CREATE SCHEMA health');
IF OBJECT_ID(N'health.HealthLogs') IS NULL
BEGIN
CREATE TABLE health.HealthLogs (
    LogId    int IDENTITY PRIMARY KEY,
    LoggedAt datetime2(0) NOT NULL DEFAULT SYSDATETIME(),
    Source   nvarchar(50) NOT NULL,
    Payload  nvarchar(max) NULL
);
INSERT health.HealthLogs (Source, Payload) VALUES
(N'vitals',    N'{"patientId": 1042, "name": "Đorđe Šćepanović", "vitals": {"bp": {"sys": 128, "dia": 84}, "pulse": 72, "spo2": 0.97, "tempC": 36.8}, "flags": ["ok"], "note": null}'),
(N'labs',      N'{"patientId": 2001, "panel": "CBC", "results": [{"code": "WBC", "value": 6.1, "unit": "10^9/L"}, {"code": "HGB", "value": 13.9, "unit": "g/dL"}, {"code": "PLT", "value": 250, "unit": "10^9/L", "range": [150, 400]}], "verified": true}'),
(N'pretty',    N'{
    "patientId": 3003,
    "allergies": [
        "penicillin",
        "latex"
    ],
    "contacts": {
        "phone": "+381 11 123 4567",
        "email": "pacijent@example.com"
    }
}'),
(N'escapes',   N'{"text": "line1\nline2\t\"quoted\" \\ backslash \u00e9 \ud83d\ude00", "emoji": "🩺💊", "cjk": "病院"}'),
(N'empty',     N'{"orders": [], "meta": {}, "tags": [[]], "zero": 0, "f": false}'),
(N'array',     N'[{"visit": 1, "dx": "J06.9"}, {"visit": 2, "dx": "I10"}, 3, "four", null, true]'),
(N'dupkeys',   N'{"status": "admitted", "status": "discharged"}'),
(N'numbers',   N'{"big": 123456789012345678901234567890, "neg": -0.000001, "exp": 6.02e23}'),
(N'deep',      N'{"a": {"b": {"c": {"d": {"e": {"f": {"g": [1, [2, [3, [4]]]]}}}}}}}'),
(N'broken',    N'{"patientId": 9, "vitals": [1, 2'),
(N'plain',     N'Patient discharged at 14:05'),
(N'null',      NULL);
INSERT health.HealthLogs (Source, Payload)
SELECT N'bulk', (SELECT TOP 3000 o.object_id AS id, o.name, o.type_desc AS type, o.create_date AS created
                 FROM sys.all_objects o ORDER BY o.object_id FOR JSON PATH);
INSERT health.HealthLogs (Source, Payload)
SELECT N'medium', (SELECT TOP 600 o.object_id AS id, o.name, o.type_desc AS type
                   FROM sys.all_objects o ORDER BY o.object_id FOR JSON PATH);
END;
IF NOT EXISTS (SELECT 1 FROM health.HealthLogs WHERE Source = N'xml-visit')
INSERT health.HealthLogs (Source, Payload) VALUES
(N'xml-visit', N'<visit id="7" xmlns:m="urn:med"><patient>Đorđe Šćepanović</patient><m:dx code="I10">Hypertension</m:dx><!-- checked --><notes>line1&#10;line2 &amp; more</notes></visit>'),
(N'xml-rows',  N'<row><n>a</n></row><row><n>b</n></row>');
`
