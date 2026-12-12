package tui

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/format"
	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/tuikit/core"
)

func TestBlockResourceValuesStayRawWithoutMetadataQueries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, fabric := range []bool{false, true} {
			am := hostedProcMonitor(t, amTabBlock)
			if fabric {
				am = newFabricActivityMonitor(t)
				am.tab = amTabBlock
				am.blk.grid = am.blk.newGrid()
			}
			conn, fake := newGConnFabric(t, fabric)
			pt := am.blk
			am.conn, pt.conn = conn, conn
			before := len(fake.Queries())
			const resource = "OBJECT: 27:532353111:0"
			res := &query.Result{Sets: []query.ResultSet{{
				Columns: []string{"blktree", "wait resource"},
				Rows:    [][]string{{"│  └─ 57", resource}},
			}}}
			for range 2 {
				pt.applyResult(res)
				pt.grid.SetSelectedCell(0, 1)
				if got := pt.grid.SelectedCellsText(); got != resource {
					t.Fatalf("resource Copy = %q, want %q", got, resource)
				}
				source := newBlockGridRows(pt.result.Sets[0])
				if hint := source.CellTooltip(0, 1); hint != "" {
					t.Fatalf("resource hover added metadata enrichment: %q", hint)
				}
				synctest.Wait()
				am.app.drainPending()
			}
			if queries := fake.Queries()[before:]; len(queries) != 0 {
				t.Fatalf("displaying/refreshing resource cells queried metadata: %+v", queries)
			}
			for _, item := range pt.menuItems() {
				if strings.Contains(item.Label, "Object Details") {
					t.Fatal("resource metadata lookup is still offered")
				}
			}
		}
	})
}

func TestBlockResourceHoverIsSuppressedWithoutDisablingSQLHover(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		am := hostedProcMonitor(t, amTabBlock)
		if fabric {
			am = newFabricActivityMonitor(t)
			am.tab = amTabBlock
			am.blk.grid = am.blk.newGrid()
		}
		am.app.cfg.MaxCellLength = 12
		am.SetBounds(0, 0, 120, 35)
		pt := am.blk
		pt.applyResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{"blktree", "wait resource", "sql text"},
			Rows:    [][]string{{"57", "OBJECT: 27:532353111:0", "SELECT long_command FROM table_name RAW_SQL_END"}},
		}}})
		frame := amRender(am, 120, 35)
		header := frame[pt.gridRect.Y]
		for _, tc := range []struct {
			column, marker string
			want           bool
		}{{"wait", "532353111", false}, {"sql text", "RAW_SQL_END", true}} {
			at := strings.Index(header, tc.column)
			if at < 0 {
				t.Fatalf("column %q is not visible", tc.column)
			}
			x := core.DisplayWidth(header[:at]) + 1
			am.HandleMouse(tcell.NewEventMouse(x, pt.gridRect.Y+2, tcell.ButtonNone, 0))
			if got := amRowsContain(amRender(am, 120, 35), tc.marker); got != tc.want {
				t.Fatalf("%s tooltip visible = %v, want %v", tc.column, got, tc.want)
			}
		}
	}
}

func TestBlockTreeShowAndCopyUseOnlySessionID(t *testing.T) {
	for _, tc := range []struct {
		name, tree, display, want string
		fabric                    bool
		tab                       amTab
	}{
		{"native root", "53", "53", "53", false, amTabBlock},
		{"native descendant", "|         |------  0057", "│  └─ 0057", "0057", false, amTabBlock},
		{"Fabric root", "199", "199", "199", true, amTabBlock},
		{"Fabric descendant", "│  └─ 203", "│  └─ 203", "203", true, amTabBlock},
		{"Sessions unchanged", "|------  0057", "|------  0057", "|------  0057", false, amTabSessions},
	} {
		t.Run(tc.name, func(t *testing.T) {
			am := hostedProcMonitor(t, tc.tab)
			if tc.fabric {
				am = newFabricActivityMonitor(t)
				am.setTab(amTabBlock)
			}
			am.app.cfg.MaxCellLength = config.DefaultMaxCellLength
			am.SetBounds(0, 0, 120, 30)
			const sqlText = "SELECT '|------  0057'"
			res := &query.Result{Sets: []query.ResultSet{{
				Columns:     []string{"blktree", "sql text", "waittime"},
				ColumnTypes: []string{"nvarchar", "nvarchar", "bigint"},
				Rows:        [][]string{{"52", "SELECT 1", "0"}, {tc.tree, sqlText, "83000"}},
			}}}
			pt := am.procTab()
			pt.applyResult(res)
			pt.grid.SetSelectedCell(1, 0)
			if !amRowsContain(amRender(am, 120, 30), tc.display) {
				t.Fatal("logical SPID projection changed the visible tree")
			}
			if copied := pt.grid.SelectedCellsText(); copied != tc.want {
				t.Errorf("Copy Value = %q, want %q", copied, tc.want)
			}
			var shown string
			pt.grid.OnShowValue = func(_ int, _, value string) bool {
				shown = value
				return true
			}
			pt.grid.ShowValue()
			if shown != tc.want {
				t.Errorf("Show Value = %q, want %q", shown, tc.want)
			}
			pt.grid.SetSelectedCell(1, 1)
			if copied := pt.grid.SelectedCellsText(); copied != sqlText {
				t.Fatal("tree projection altered another column")
			}
			if res.Sets[0].Rows[1][0] != tc.tree {
				t.Fatal("tree projection mutated the raw query result")
			}
			if tc.tab == amTabBlock && strings.ContainsAny(tc.tree, "|└") {
				if spid, ok := pt.selectedSession(); !ok || spid <= 0 {
					t.Fatal("logical projection lost session identity")
				}
			}
		})
	}
}

func TestBlockNativeTreeUsesCompactConnectedBranches(t *testing.T) {
	set := query.ResultSet{
		Columns: []string{"blktree", "sql text"},
		Rows: [][]string{
			{"70", "SELECT 1"},
			{"|------  71", "SELECT 2"},
			{"|         |------  76", "SELECT 3"},
			{"|         |         |------  82", "SELECT 4"},
			{"|         |         |------  83", "SELECT 5"},
			{"|         |------  77", "SELECT 6"},
			{"|------  72", "SELECT 7"},
			{"|         |------  78", "SELECT 8"},
			{"90", "SELECT 9"},
			{"|------  91", "SELECT 10"},
		},
	}
	want := []string{"70", "├─ 71", "│  ├─ 76", "│  │  ├─ 82", "│  │  └─ 83",
		"│  └─ 77", "└─ 72", "   └─ 78", "90", "└─ 91"}
	source := newBlockGridRows(set)
	for row, expected := range want {
		if got := source.CellPrefix(row, 0) + source.Rows[row][0]; got != expected {
			t.Errorf("row %d: tree = %q, want %q", row, got, expected)
		}
		if source.Rows[row][1] != set.Rows[row][1] || strings.ContainsAny(source.Rows[row][0], "|─└├") {
			t.Errorf("row %d lost SQL or logical session identity", row)
		}
	}
	if set.Rows[3][0] != "|         |         |------  82" {
		t.Fatal("compact rendering mutated the original server result")
	}
}

func TestBlockSQLRemovesOnlyTheLegacyXMLWrapper(t *testing.T) {
	for _, tc := range []struct {
		name, input, kind, want string
	}{
		{"native", "<?query --\r\nSELECT '<&>'\r\n--?>", "xml", "SELECT '<&>'"},
		{"LF", "<?query --\nSELECT 1\n--?>", "xml", "SELECT 1"},
		{"unformatted", "<?query --SELECT 1--?>", "xml", "SELECT 1"},
		{"preserves whitespace", "<?query --\r\n  SELECT 1  \r\n\r\n--?>", "xml", "  SELECT 1  \r\n"},
		{"monitor procedure closes its own PI", "<?query --\nCREATE PROCEDURE dbo.p AS SELECT '<?query --'+@sql+'--?>' AS x WHERE 2&gt;1;\n--?&gt;", "xml", "CREATE PROCEDURE dbo.p AS SELECT '<?query --'+@sql+'--?>' AS x WHERE 2>1;"},
		{"decode only XML text once", "<?query --\nSELECT '&gt;', '--?>'; SELECT '&amp;gt;' WHERE 2&gt;1;\n--?&gt;", "xml", "SELECT '&gt;', '--?>'; SELECT '&gt;' WHERE 2>1;"},
		{"encoded close without a PI end", "<?query --\nSELECT 1\n--?&gt;", "xml", "<?query --\nSELECT 1\n--?&gt;"},
		{"malformed XML tail", "<?query --SELECT '--?>'; &unknown;\n--?&gt;", "xml", "<?query --SELECT '--?>'; &unknown;\n--?&gt;"},
		{"nontext XML tail", "<?query --SELECT '--?>';<actual/>\n--?&gt;", "xml", "<?query --SELECT '--?>';<actual/>\n--?&gt;"},
		{"plain", "SELECT '<?query --x--?>'", "xml", "SELECT '<?query --x--?>'"},
		{"incomplete", "<?query --SELECT 1", "xml", "<?query --SELECT 1"},
		{"Fabric stays raw", "<?query --SELECT 1--?>", "nvarchar(max)", "<?query --SELECT 1--?>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			set := query.ResultSet{
				Columns: []string{"blktree", "sql text"}, ColumnTypes: []string{"nvarchar", tc.kind},
				Rows: [][]string{{"70", tc.input}},
			}
			source := newBlockGridRows(set)
			if got := source.Rows[0][1]; got != tc.want {
				t.Fatalf("SQL text = %q, want %q", got, tc.want)
			}
			if set.Rows[0][1] != tc.input {
				t.Fatal("SQL presentation mutated the original server result")
			}
		})
	}
}

func TestBlockSQLTextShowValueOpensAnUnconnectedSQLEditor(t *testing.T) {
	am := hostedProcMonitor(t, amTabBlock)
	text := "SELECT 1\n" + strings.Repeat("-- more SQL\n", 100)
	raw := "<?query --\r\n" + text + "\r\n--?>"
	set := query.ResultSet{
		Columns: []string{"blktree", "sql text"}, ColumnTypes: []string{"nvarchar", "xml"},
		Rows: [][]string{{"70", raw}},
	}
	am.blk.applyResult(&query.Result{Sets: []query.ResultSet{set}})
	am.blk.grid.SetSelectedCell(0, 1)
	before := am.app.panels.Count()
	am.blk.grid.ShowValue()
	if am.app.panels.Count() != before+1 || am.blk.grid.OverlayActive() {
		t.Fatal("Show Value on sql text did not open a new editor pane instead of the popup")
	}
	qp, ok := am.app.panels.ActivePanel().(*QueryPanel)
	if !ok {
		t.Fatalf("active panel is %T, want *QueryPanel", am.app.panels.ActivePanel())
	}
	if qp.conn != nil {
		t.Fatal("the statement's editor pane was connected to a server")
	}
	if got := qp.editor.Text(); got != text {
		t.Fatalf("editor text = %q, want the complete unwrapped statement", got)
	}
	if qp.lang != format.LangSQL {
		t.Fatalf("editor language = %v, want SQL", qp.lang)
	}
	if copied := am.blk.grid.SelectedCellsText(); copied != text {
		t.Fatalf("SQL copy lost the complete unwrapped text: %q", copied)
	}
	if set.ColumnTypes[1] != "xml" || set.Rows[0][1] != raw {
		t.Fatal("display conversion changed the raw server result")
	}
}

func TestBlockWaitExplanationsSeparateMeaningFromPossibleCauses(t *testing.T) {
	for _, tc := range []struct {
		wait string
		want []string
	}{
		{"LCK_M_S", []string{"Shared (S)", "session 164", "Once granted", "SELECT", "catalog", "DDL"}},
		{"LCK_M_SCH_S", []string{"schema stability (Sch-S)", "data reads/writes", "NOLOCK", "ALTER TABLE", "Separate row/key locks", "other sessions", "Once granted"}},
		{"LCK_M_SCH_M", []string{"Schema modification (Sch-M)", "session 164", "Once granted", "NOLOCK", "ALTER TABLE"}},
		{"LCK_M_U", []string{"Update (U)", "shared readers", "UPDLOCK", "wait for readers"}},
		{"LCK_M_RIn_NL_LOW_PRIORITY", []string{"RangeI-N", "S/U/X key locks do not block", "Low priority"}},
		{"LCK_M_X_ABORT_BLOCKERS", []string{"Exclusive (X)", "may terminate blockers"}},
		{"LCK_M_S_XACT", []string{"mode alone", "Optimized locking"}},
		{"LCK_M_S_XACT_READ", []string{"read must wait", "transaction ID"}},
		{"LCK_M_S_XACT_MODIFY", []string{"write must wait", "transaction ID"}},
	} {
		t.Run(tc.wait, func(t *testing.T) {
			hint := blockWaitTooltip(tc.wait, 164, "", "")
			for _, want := range tc.want {
				if !strings.Contains(strings.ToLower(hint), strings.ToLower(want)) {
					t.Errorf("hint %q does not explain %q", hint, want)
				}
			}
		})
	}
	for wait := range blockLockTemplates {
		hint := blockWaitTooltip(wait, 164, "", "")
		if strings.Contains(hint, "LCK_M_") || len(strings.Fields(hint)) > 70 || len(hint) > 400 {
			t.Errorf("hint for %s is not concise plain English: %q", wait, hint)
		}
		if changed := blockWaitTooltip(wait, 235, "", ""); !strings.Contains(strings.ToLower(changed), "session 235") ||
			strings.ReplaceAll(strings.ToLower(hint), "session 164", "session 235") != strings.ToLower(changed) {
			t.Errorf("hint for %s did not substitute the blocking session: %q", wait, changed)
		}
		for _, blocker := range []int{0, -2} {
			if unknown := strings.ToLower(blockWaitTooltip(wait, blocker, "", "")); strings.Contains(unknown, "session -") ||
				strings.Contains(unknown, "session 0") ||
				(!strings.Contains(unknown, "another lock owner") && !strings.Contains(unknown, "another transaction")) {
				t.Errorf("hint for %s invented a session ID: %q", wait, unknown)
			}
		}
	}
	for _, wait := range []string{"", "LCK_M_UNKNOWN", "PAGEIOLATCH_SH", "LCK_M_S_XACT_LOW_PRIORITY"} {
		if hint := blockWaitTooltip(wait, 0, "", ""); hint != "" {
			t.Errorf("invented explanation for %q: %q", wait, hint)
		}
	}
}

func TestBlockSharedWaitExplainsResourceWithoutResolvingNames(t *testing.T) {
	for _, tc := range []struct {
		resource string
		want     []string
	}{
		{"KEY: 27:72057594000000000 (abc)", []string{"index key", "catalog", "DDL", "Once granted"}},
		{"keylock hobtid=123 dbid=27", []string{"index key", "catalog", "DDL"}},
		{"OBJECT: 27:123:0", []string{"whole object", "row/page writers", "ALTER TABLE"}},
		{"objectlock lockPartition=0 objid=123", []string{"whole object", "row/page writers"}},
		{"PAGE: 27:1:123", []string{"database page", "data or index page", "intent-exclusive (IX)", "Once granted"}},
		{"RID: 27:1:123:0", []string{"heap row", "exclusive", "Once granted"}},
		{"METADATA: database_id = 27", []string{"metadata", "DDL", "Once granted"}},
		{"unknown: 123", []string{"catalog read", "Once granted"}},
	} {
		source := newBlockGridRows(query.ResultSet{
			Columns: []string{"blktree", "type", "wait resource", "blocking_spid"},
			Rows:    [][]string{{"57", "LCK_M_S", tc.resource, "58"}},
		})
		hint := source.CellTooltip(0, 1)
		for _, want := range append(tc.want, "Session 58 is preventing this session from getting") {
			if !strings.Contains(hint, want) {
				t.Errorf("resource %q: hint %q does not explain %q", tc.resource, hint, want)
			}
		}
		if source.CellTooltip(0, 2) != "" || source.Rows[0][2] != tc.resource {
			t.Fatal("resource-specific explanation changed the raw resource or restored its tooltip")
		}
	}
}

func TestBlockKillProcessIsThirdActionAcrossEngines(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		am := hostedProcMonitor(t, amTabBlock)
		if fabric {
			am = newFabricActivityMonitor(t)
			am.tab = amTabBlock
			am.blk.grid = am.blk.newGrid()
		}
		pt := am.blk
		conn, _ := newGConnFabric(t, fabric)
		am.conn, pt.conn = conn, conn
		pt.applyResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{"blktree", "sql text"}, Rows: [][]string{{"│  └─ 203", "ALTER TABLE"}},
		}}})
		items := pt.menuItems()
		if len(items) == 0 || items[0].Label != "Kill Process..." || items[0].Action == nil {
			t.Fatalf("first host action after Copy/Show Value = %+v", items)
		}
		if id, ok := pt.selectedSession(); !ok || id != 203 || pt.grid.OverlayActive() {
			t.Fatal("kill action lost the clean session identity or opened a text preview")
		}
	}
}

func TestBlockKillProcessRejectsInvalidOrNonSessionValues(t *testing.T) {
	for _, value := range []string{"57", "-2", "0", "not a session", "not a session 57", "53; DROP TABLE example", "|------  -4"} {
		_, pt, _ := killTarget(t, sessionRow("SSMS", 4242))
		pt.applyResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{"blktree"}, Rows: [][]string{{value}},
		}}})
		items := pt.menuItems()
		if value == "57" {
			if len(items) == 0 || items[0].Action == nil || items[0].Enabled != nil && !items[0].Enabled() {
				t.Fatal("connected, permitted fixture did not offer a valid session")
			}
			continue
		}
		if len(items) == 0 || items[0].Action != nil || items[0].Enabled == nil || items[0].Enabled() {
			t.Errorf("unsafe command offered for %q: %+v", value, items)
		}
	}
}

func TestBlockWaitHoverExplainsVisibleTypesAcrossEngines(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		am := hostedProcMonitor(t, amTabBlock)
		if fabric {
			am = newFabricActivityMonitor(t)
			am.setTab(amTabBlock)
		}
		am.app.cfg.MaxCellLength = 30
		am.SetBounds(0, 0, 120, 35)
		pt := am.blk
		pt.applyResult(&query.Result{Sets: []query.ResultSet{{
			Columns: []string{"blktree", "type", "blocking_spid"},
			Rows:    [][]string{{"└─ 203", "LCK_M_SCH_S", "199"}},
		}}})
		frame := amRender(am, 120, 35)
		header := frame[pt.gridRect.Y]
		at := strings.Index(header, "type")
		if at < 0 {
			t.Fatal("type column is not visible")
		}
		x := core.DisplayWidth(header[:at])
		am.HandleMouse(tcell.NewEventMouse(x, pt.gridRect.Y+2, tcell.ButtonNone, 0))
		frame = amRender(am, 120, 35)
		for _, want := range []string{"schema stability", "(Sch-S)", "NOLOCK", "Session 199 is preventing"} {
			if !amRowsContain(frame, want) {
				t.Errorf("hover did not explain %q: %v", want, frame)
			}
		}
	}
}

func TestBlockWaitExplainsStructuredSchemaAndCompileResources(t *testing.T) {
	for _, tc := range []struct {
		wait, resource string
		want           []string
		absent         []string
	}{
		{"LCK_M_SCH_S", "objectlock lockPartition=3 objid=674101442 subresource=FULL dbid=8 id=lock14dc22ba980 mode=Sch-M associatedObjectId=674101442",
			[]string{"schema stability (Sch-S) lock on the object", "schema modification (Sch-M) lock is in the way", "ALTER TABLE", "NOLOCK", "queued schema change"},
			[]string{"partition 3", "holds a schema stability", "holds a schema modification"}},
		{"LCK_M_SCH_M", "objectlock objid=123 mode=Sch-S subresource=FULL",
			[]string{"schema modification (Sch-M) lock on the object", "schema stability (Sch-S) lock is in the way", "Once this session gets Sch-M"},
			[]string{"Session 71 holds"}},
		{"LCK_M_SCH_S", "metadatalock subresource=DATABASE classid=1 dbid=8 mode=Sch-M",
			[]string{"lock on metadata", "this metadata resource to remain stable", "scope is not resolved", "NOLOCK"},
			nil},
		{"LCK_M_SCH_M", "metadatalock subresource=DATABASE classid=1 dbid=8",
			[]string{"lock on metadata", "exclusive access", "this metadata resource", "scope is not resolved"},
			nil},
		{"LCK_M_X", "objectlock objid=123 subresource=COMPILE dbid=8 mode=X",
			[]string{"compile lock", "stored-procedure compilation", "does not necessarily mean a data write"},
			[]string{"INSERT, UPDATE and DELETE"}},
		{"LCK_M_SCH_S", "objectlock objid=123 mode=unknown subresource=FULL",
			[]string{"schema stability", "Separate row/key locks"},
			[]string{"lock is in the way"}},
		{"LCK_M_SCH_S", "objectlock mode=Sch-Malformed",
			[]string{"schema stability"},
			[]string{"lock is in the way"}},
	} {
		hint := blockWaitTooltip(tc.wait, 71, tc.resource, "")
		if !strings.HasPrefix(hint, "Session 71 is preventing this session from getting ") || strings.Contains(hint, "\n") {
			t.Errorf("hint is not a natural paragraph about the selected session: %q", hint)
		}

		for _, want := range tc.want {
			if !strings.Contains(hint, want) {
				t.Errorf("%s / %s: %q does not explain %q", tc.wait, tc.resource, hint, want)
			}
		}
		for _, absent := range tc.absent {
			if strings.Contains(hint, absent) {
				t.Errorf("hint invents information: %q", hint)
			}
		}
		if len(hint) > 400 {
			t.Errorf("hint exceeds the concise preview: %q", hint)
		}
	}
}

func TestBlockApplicationWaitDoesNotInventDataOrDefinitionAccess(t *testing.T) {
	for _, resource := range []string{
		"APP: 8:0:[business semaphore]",
		"APPLICATION: 8:0:[business semaphore]",
		"applicationlock hash=abc databasePrincipalId=0 dbid=8 mode=X",
	} {
		for _, mode := range []string{"S", "U", "IS", "IX", "X", "SIX", "UIX"} {
			for _, blocker := range []int{89, 0} {
				hint := blockWaitTooltip("LCK_M_"+mode, blocker, resource, "EXECUTE")
				if !strings.Contains(hint, "application-defined resource") ||
					!strings.Contains(hint, "not a data or object-definition lock") ||
					!strings.Contains(hint, "Session-owned locks survive COMMIT.") ||
					!strings.Contains(hint, "("+mode+")") {
					t.Fatalf("%s / %s lost application resource or ownership semantics: %q", mode, resource, hint)
				}
				if blocker == 0 && !strings.HasPrefix(hint, "Another lock owner") {
					t.Errorf("unknown application-lock ownership became a known transaction: %q", hint)
				}
				if blocker > 0 && !strings.HasPrefix(hint, "Session 89") {
					t.Errorf("lost the reported direct blocker: %q", hint)
				}
				if mode == "S" && !strings.Contains(hint, "S/U requests can coexist") {
					t.Errorf("shared application lock lost its compatibility: %q", hint)
				}
				if len(hint) > 400 {
					t.Errorf("application-lock explanation exceeds preview: %q", hint)
				}
			}
		}
	}
	if hint := blockWaitTooltip("LCK_M_X", 89, "KEY: 8:123 (abc)", "UPDATE"); strings.Contains(hint, "Session-owned") {
		t.Errorf("data-lock explanation acquired application ownership semantics: %q", hint)
	}
}

func TestBlockKeyWaitDoesNotGuessCatalogOrTableIdentity(t *testing.T) {
	for _, tc := range []struct {
		wait, command, want string
	}{
		{"LCK_M_S", "SELECT", "table data or a system catalog entry"},
		{"LCK_M_S", "UPDATE", "table data or catalog metadata"},
		{"LCK_M_X", "CREATE TABLE", "owner is not resolved here"},
	} {
		for _, statement := range []string{
			"SELECT * FROM sys.objects;",
			"SELECT * FROM sys.tables;",
			"SELECT id FROM sales.invoices;",
			"SELECT id FROM reporting.invoice_view;",
			"",
		} {
			source := newBlockGridRows(query.ResultSet{
				Columns: []string{"type", "blocking_spid", "wait resource", "command", "sql text"},
				Rows:    [][]string{{tc.wait, "140", "KEY: 27:123 (abc)", tc.command, statement}},
			})
			hint := source.CellTooltip(0, 0)
			if !strings.Contains(hint, tc.want) {
				t.Errorf("key ownership was not kept general: %q", hint)
			}
			for _, name := range []string{"sys.objects", "sys.tables", "sales.invoices", "reporting.invoice_view"} {
				if strings.Contains(hint, name) {
					t.Errorf("hint guessed a locked object's identity from the query or a fixed example: %q", hint)
				}
			}
		}
	}
}

func TestBlockSchemaWaitDistinguishesDefinitionFromNamedSchema(t *testing.T) {
	for _, tc := range []struct {
		wait, command, resource, want string
		objectScope                   bool
	}{
		{"LCK_M_SCH_M", "ALTER TABLE", "OBJECT: 8:123:0", "exclusive access to this object's definition", true},
		{"LCK_M_SCH_M", "", "OBJECT: 8:123:0", "exclusive access to this object's definition", true},
		{"LCK_M_SCH_M", "", "objectlock objid=123 mode=Sch-S", "object definition", true},
		{"LCK_M_SCH_S", "SELECT", "OBJECT: 8:123:0", "stable object definition", true},
		{"LCK_M_SCH_S", "", "OBJECT: 8:123:0", "stable object definition", true},
		{"LCK_M_SCH_S", "", "objectlock objid=123 mode=Sch-M", "object definition", true},
		{"LCK_M_SCH_M", "", "metadatalock subresource=SCHEMA classid=1 dbid=8", "this metadata resource", false},
		{"LCK_M_SCH_S", "", "metadatalock subresource=DATABASE dbid=8", "this metadata resource", false},
		{"LCK_M_SCH_M", "ALTER TABLE", "METADATA: database_id = 8 SCHEMA(schema_id = 1)", "this metadata resource", false},
		{"LCK_M_SCH_S", "SELECT", "METADATA: database_id = 8 DATABASE", "this metadata resource", false},
		{"LCK_M_SCH_M", "ALTER TABLE", "", "locked resource", false},
		{"LCK_M_X", "DROP TABLE", "OBJECT: 8:123:0", "X-lock wait, not a Sch-M wait", false},
	} {
		hint := blockWaitTooltip(tc.wait, 89, tc.resource, tc.command)
		if !strings.Contains(hint, tc.want) {
			t.Errorf("%s / %s / %s: %q does not explain %q", tc.wait, tc.command, tc.resource, hint, tc.want)
		}
		if strings.Contains(hint, "not an entire named schema") != tc.objectScope {
			t.Errorf("scope was missing or inferred without an OBJECT resource: %q", hint)
		}
		if strings.Contains(hint, "dbo") {
			t.Errorf("scope clarification contains a fixed schema example: %q", hint)
		}
		if tc.objectScope && tc.wait == "LCK_M_SCH_M" &&
			(!strings.Contains(hint, "NOLOCK") || !strings.Contains(strings.ToLower(hint), "once")) {
			t.Errorf("definition wording lost the effect on data access: %q", hint)
		}
		if len(hint) > 400 {
			t.Errorf("scope clarification exceeds the concise preview: %q", hint)
		}
	}
}

func TestBlockTransactionWaitDoesNotRequireSessionToEnd(t *testing.T) {
	for _, wait := range []string{"LCK_M_S_XACT", "LCK_M_S_XACT_READ", "LCK_M_S_XACT_MODIFY"} {
		for _, blocker := range []int{164, 0, -2} {
			hint := blockWaitTooltip(wait, blocker, "XACT: 8:123:0", "")
			if !strings.Contains(hint, "transaction to commit or roll back") ||
				strings.Contains(strings.ToLower(hint), "session 164 to finish") {
				t.Errorf("%s misleadingly requires the session to end: %q", wait, hint)
			}
			if blocker > 0 && !strings.Contains(hint, "Session 164 is blocking it") {
				t.Errorf("%s lost the direct blocker: %q", wait, hint)
			}
		}
	}
}

func TestBlockGeneralHintsDoNotInferStatementOrRowReservation(t *testing.T) {
	for _, tc := range []struct {
		wait, want, absent string
	}{
		{"LCK_M_RS_S", "delay the read", "this SELECT"},
		{"LCK_M_IU", "does not reserve a particular row", "reserves possible updates"},
		{"LCK_M_SIU", "intent to take update locks", "reserve possible updates"},
	} {
		hint := blockWaitTooltip(tc.wait, 164, "", "")
		if !strings.Contains(hint, tc.want) || strings.Contains(hint, tc.absent) {
			t.Errorf("%s inferred more than the lock mode reports: %q", tc.wait, hint)
		}
	}
}

func TestBlockWaitExplanationsFitPreviewWithPriority(t *testing.T) {
	check := func(wait, resource, command string) {
		t.Helper()
		if hint := blockWaitTooltip(wait, 32767, resource, command); len(hint) > 400 {
			t.Errorf("%s / %s / %s exceeds the preview: %q", wait, resource, command, hint)
		}
	}
	for _, suffix := range []string{"", "_LOW_PRIORITY", "_ABORT_BLOCKERS"} {
		for wait := range blockLockTemplates {
			check(wait+suffix, "", "")
		}
		for _, mode := range []string{"S", "U", "IS", "IX", "X", "SIX", "UIX"} {
			for _, resource := range []string{"APP: 8:0:[name]", "APPLICATION: 8:0:[name]", "applicationlock hash=abc dbid=8 mode=X"} {
				check("LCK_M_"+mode+suffix, resource, "")
			}
		}
		for key := range blockCommandTemplates {
			check(key.wait+suffix, key.resource+": 8:123:0", key.command)
			check(key.wait+suffix, strings.ToLower(key.resource)+"lock mode=Sch-S", key.command)
			check(key.wait+suffix, strings.ToLower(key.resource)+"lock mode=Sch-M", key.command)
		}
		for _, wait := range []string{"LCK_M_SCH_S", "LCK_M_SCH_M"} {
			for _, resource := range []string{
				"OBJECT: 8:123:0",
				"objectlock mode=Sch-S",
				"objectlock mode=Sch-M",
				"METADATA: database_id = 8 SCHEMA(schema_id = 1)",
				"metadatalock subresource=DATABASE dbid=8",
			} {
				check(wait+suffix, resource, "")
			}
		}
	}
}

func TestBlockSchemaReadWaitExplainsAlterPreparation(t *testing.T) {
	for _, tc := range []struct {
		statement, resource, columnType string
		alter                           bool
	}{
		{"ALTER TABLE dbo.example ADD v int NULL;", "OBJECT: 27:123:0", "nvarchar", true},
		{"-- prepare schema\r\n; /* SELECT */ aLtEr /* name */ TABLE dbo.example ADD v int NULL;", "OBJECT: 27:123:0", "nvarchar", true},
		{"<?query --\r\nALTER TABLE dbo.example ADD v int NULL;\r\n--?>", "objectlock objid=123 mode=Sch-M", "xml", true},
		{"ALTER TABLE dbo.example ADD v int NULL;", "metadatalock mode=Sch-M", "nvarchar", false},
		{"SELECT 'ALTER TABLE' FROM sys.objects;", "OBJECT: 27:123:0", "nvarchar", false},
		{"/* ALTER TABLE */ SELECT 1;", "", "nvarchar", false},
		{"", "", "nvarchar", false},
	} {
		source := newBlockGridRows(query.ResultSet{
			Columns:     []string{"type", "blocking_spid", "wait resource", "sql text"},
			ColumnTypes: []string{"nvarchar", "int", "nvarchar", tc.columnType},
			Rows:        [][]string{{"LCK_M_SCH_S", "100", tc.resource, tc.statement}},
		})
		hint := source.CellTooltip(0, 0)
		if !strings.HasPrefix(hint, "Session 100 is preventing this session from getting a schema stability (Sch-S) lock") {
			t.Fatalf("changed the requested lock or direct blocker: %q", hint)
		}
		if strings.Contains(hint, "ALTER TABLE needs Sch-S to inspect") != tc.alter {
			t.Errorf("incorrect statement-specific explanation for %q: %q", tc.statement, hint)
		}
		if tc.alter && (!strings.Contains(hint, "It needs Sch-M to change that definition") ||
			!strings.Contains(hint, "This wait is for Sch-S, not Sch-M") ||
			strings.Contains(hint, "prevents schema changes")) {
			t.Errorf("ALTER hint confuses preparation with the later schema change: %q", hint)
		}
		if tc.alter && strings.Contains(tc.resource, "mode=Sch-M") && !strings.Contains(hint, "Sch-M) lock is in the way") {
			t.Errorf("statement-specific hint lost the reported schema conflict: %q", hint)
		}
		if len(hint) > 400 || source.CellTooltip(0, 2) != "" {
			t.Errorf("hint exceeded the preview or restored resource hover: %q", hint)
		}
	}
}

func TestBlockWaitUsesActiveCommandBeforeBatchText(t *testing.T) {
	for _, tc := range []struct {
		command, statement, wait, resource, want string
	}{
		{"INSERT", "SELECT 1;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "INSERT needs a stable object definition"},
		{"SELECT", "EXEC dbo.example;", "LCK_M_S", "KEY: 8:123 (abc)", "SELECT is waiting to read an index key"},
		{"EXECUTE", "/* source */ SELECT * FROM sys.objects;", "LCK_M_S", "KEY: 8:123 (abc)", "SELECT is waiting to read an index key"},
		{" execute ", "-- source\r; iNsErT INTO dbo.example VALUES (1);", "LCK_M_SCH_S", "objectlock mode=Sch-M", "INSERT needs a stable object definition"},
		{"EXEC", "ALTER TABLE dbo.example ADD v int NULL;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "ALTER TABLE needs Sch-S to inspect"},
		{"UPDATE", "SELECT 'DELETE';", "LCK_M_U", "RID: 8:1:123:0", "UPDATE needs a U lock to reserve a heap row"},
		{"DELETE", "UPDATE dbo.example SET v=1;", "LCK_M_U", "ridlock fileid=1 pageid=123", "DELETE needs a U lock to reserve a heap row"},
		{"CREATE TABLE", "", "LCK_M_X", "KEY: 8:123 (abc)", "owner is not resolved here"},
		{"DROP TABLE", "", "LCK_M_X", "OBJECT: 8:123:0", "This is an X-lock wait, not a Sch-M wait"},
		{"DROP TABLE", "", "LCK_M_SCH_S", "OBJECT: 8:123:0", "DROP TABLE needs Sch-S to inspect"},
		{"ALTER TABLE", "", "LCK_M_SCH_M", "objectlock mode=Sch-S", "A schema stability (Sch-S) lock is in the way"},
		{"DROP TABLE", "", "LCK_M_X", "objectlock subresource=COMPILE mode=X", "stored-procedure compilation"},
		{"AWAITING COMMAND", "ALTER TABLE dbo.example ADD v int NULL;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"UNKNOWN TOKEN", "INSERT INTO dbo.example VALUES (1);", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "EXEC dbo.example;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "BEGIN TRAN; DELETE FROM dbo.example;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "SELECT 1; UPDATE dbo.example SET v=1;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "INSERT INTO dbo.example VALUES (1) SELECT 1;", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "SELECT 1; PRINT 'more';", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"EXECUTE", "SELECT '" + strings.Repeat("x", 4096) + "';", "LCK_M_SCH_S", "OBJECT: 8:123:0", "Once granted, Sch-S permits"},
		{"", "SELECT 'DROP TABLE dbo.example';", "LCK_M_SCH_S", "OBJECT: 8:123:0", "SELECT needs a stable object definition"},
	} {
		source := newBlockGridRows(query.ResultSet{
			Columns: []string{"type", "blocking_spid", "wait resource", "command", "sql text"},
			Rows:    [][]string{{tc.wait, "100", tc.resource, tc.command, tc.statement}},
		})
		hint := source.CellTooltip(0, 0)
		if !strings.Contains(hint, tc.want) {
			t.Errorf("command=%q / SQL=%q: %q does not explain %q", tc.command, tc.statement, hint, tc.want)
		}
		if len(hint) > 400 || source.CellTooltip(0, 2) != "" {
			t.Errorf("hint exceeded the preview or restored resource hover: %q", hint)
		}
	}
}
