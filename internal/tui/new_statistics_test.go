package tui

import (
	"slices"
	"strings"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/propsheet"
)

// New Statistics builds one CREATE STATISTICS request. The part worth pinning
// here is the column order — the leading column is the only one that gets a
// histogram, so a picker that lost the order would build a different
// statistics object from the one the user described.

func nstatDialog(t *testing.T, pf *nstatPrefetch) *NewStatisticsDialog {
	t.Helper()
	d := &NewStatisticsDialog{dbName: "AppDB", schema: "dbo", table: "Orders"}
	d.pages = []string{"General"}
	d.forms = make([]*propsheet.Form, 1)
	d.applyFns = make([]propApply, 1)
	d.buildPages(pf)
	return d
}

func nstatTestPrefetch() *nstatPrefetch {
	return &nstatPrefetch{
		columns: []*gosmo.Column{
			{Name: "OrderID", DataType: gosmo.DataType("int")},
			{Name: "Customer", DataType: gosmo.DataType("nvarchar")},
			{Name: "Placed", DataType: gosmo.DataType("datetime2")},
		},
		existingNames: newNameSet("", "st_orders_existing"),
	}
}

func TestNewStatisticsRequest(t *testing.T) {
	d := nstatDialog(t, nstatTestPrefetch())
	f := d.forms[0]

	editText(t, f, "Name", "ST_Orders_Customer")
	// Added in an order that is neither the table's nor alphabetical.
	chooseSelect(t, f, "Column to add", "Placed")
	clickButton(t, f, "Add")
	chooseSelect(t, f, "Column to add", "Customer")
	clickButton(t, f, "Add")

	editSelect(t, f, "Sampling", "Full scan")
	editText(t, f, "Filter predicate", "[Customer] IS NOT NULL")
	editCheck(t, f, "Do not recompute automatically", true)
	editCheck(t, f, "Incremental (per partition)", true)

	req := d.request()
	if req.Name != "ST_Orders_Customer" {
		t.Errorf("name = %q, want the page's", req.Name)
	}
	if !slices.Equal(req.Columns, []string{"Placed", "Customer"}) {
		t.Errorf("columns = %v, want them in the order they were added", req.Columns)
	}
	if !req.FullScan || req.SamplePercent != 0 {
		t.Errorf("sampling = %+v, want a full scan and no percentage", req)
	}
	if req.FilterDefinition != "[Customer] IS NOT NULL" || !req.NoRecompute || !req.Incremental {
		t.Errorf("request = %+v, want the page's filter and options", req)
	}
}

// The sample percentage only applies when Sampling says so — a percentage
// left in the box under "Server default" must not reach the statement, since
// gosmo refuses a request that carries both.
func TestNewStatisticsSamplePercentOnlyWhenChosen(t *testing.T) {
	d := nstatDialog(t, nstatTestPrefetch())
	f := d.forms[0]
	chooseSelect(t, f, "Column to add", "Customer")
	clickButton(t, f, "Add")
	editText(t, f, "Sample percent", "25")

	if req := d.request(); req.SamplePercent != 0 || req.FullScan {
		t.Errorf("request = %+v, want the server default while Sampling says so", req)
	}
	editSelect(t, f, "Sampling", "Sample percent")
	if req := d.request(); req.SamplePercent != 25 || req.FullScan {
		t.Errorf("request = %+v, want the 25%% sample the page asked for", req)
	}
}

func TestNewStatisticsMoveDownReordersTheColumns(t *testing.T) {
	d := nstatDialog(t, nstatTestPrefetch())
	f := d.forms[0]
	for _, name := range []string{"OrderID", "Customer", "Placed"} {
		chooseSelect(t, f, "Column to add", name)
		clickButton(t, f, "Add")
	}

	// Not the first row: a page that ignored the selection would still pass.
	selectGridRow(t, plainGrid(t, f), 1, "Customer")
	clickButton(t, f, "Move Down")

	if got := d.request().Columns; !slices.Equal(got, []string{"OrderID", "Placed", "Customer"}) {
		t.Errorf("columns = %v, want Customer moved past Placed", got)
	}
	// The selection follows the column it moved, so Remove now takes that one.
	clickButton(t, f, "Remove")
	if got := d.request().Columns; !slices.Equal(got, []string{"OrderID", "Placed"}) {
		t.Errorf("columns = %v, want the moved column removed", got)
	}
}

func TestNewStatisticsPreflight(t *testing.T) {
	pf := nstatTestPrefetch()

	t.Run("no name", func(t *testing.T) {
		d := nstatDialog(t, pf)
		editText(t, d.forms[0], "Name", "")
		assertPreflight(t, d.preflight(), "name is required")
	})
	t.Run("duplicate name", func(t *testing.T) {
		d := nstatDialog(t, pf)
		editText(t, d.forms[0], "Name", "ST_Orders_EXISTING")
		assertPreflight(t, d.preflight(), "already exists")
	})
	t.Run("no columns", func(t *testing.T) {
		d := nstatDialog(t, pf)
		editText(t, d.forms[0], "Name", "ST_New")
		assertPreflight(t, d.preflight(), "at least one column")
	})
}

// A column can only appear once in a statistics object.
func TestNewStatisticsRefusesADuplicateColumn(t *testing.T) {
	d := nstatDialog(t, nstatTestPrefetch())
	f := d.forms[0]
	chooseSelect(t, f, "Column to add", "Customer")
	clickButton(t, f, "Add")
	clickButton(t, f, "Add")

	if got := d.request().Columns; len(got) != 1 {
		t.Errorf("columns = %v, want the duplicate refused", got)
	}
	if hint := formHint(t, f); hint == "" {
		t.Error("nothing was added and the page says nothing about why")
	}
}

// A view without its unique clustered index takes no statistics (Msg 1940),
// so the preflight refuses before the statement goes; an indexed view's and a
// table's pass.
func TestNewStatisticsOnAnUnindexedViewIsRefused(t *testing.T) {
	for _, unindexed := range []bool{true, false} {
		pf := nstatTestPrefetch()
		pf.unindexedView = unindexed
		d := nstatDialog(t, pf)
		chooseSelect(t, d.forms[0], "Column to add", "Customer")
		clickButton(t, d.forms[0], "Add")
		err := d.preflight()
		if unindexed && (err == nil || !strings.Contains(err.Error(), "only on an indexed view")) {
			t.Errorf("unindexed view: preflight = %v, want the indexed-view refusal", err)
		}
		if !unindexed && err != nil {
			t.Errorf("indexed: preflight = %v, want none", err)
		}
	}
}

// AUTO_DROP and PERSIST_SAMPLE_PERCENT (B1, 2026-12-04) reach the request;
// Persist is offered only while Sampling has a sample to persist, since gosmo
// refuses it without one.
func TestNewStatisticsAutoDropAndPersistSample(t *testing.T) {
	d := nstatDialog(t, nstatTestPrefetch())
	f := d.forms[0]
	chooseSelect(t, f, "Column to add", "Customer")
	clickButton(t, f, "Add")

	if checkRow(t, f, "Persist sample percent").Enabled() {
		t.Error("Persist is offered under Server default, which has no sample to persist")
	}
	editSelect(t, f, "Sampling", "Sample percent")
	editCheck(t, f, "Persist sample percent", true)
	editCheck(t, f, "Drop automatically on schema change", true)
	if req := d.request(); !req.PersistSamplePercent || !req.AutoDrop || req.SamplePercent != 50 {
		t.Errorf("request = %+v, want a persisted 50%% sample and AUTO_DROP", req)
	}
	chooseSelect(t, f, "Sampling", "Server default")
	if req := d.request(); req.PersistSamplePercent {
		t.Errorf("request = %+v, want Persist dropped with the sample", req)
	}
}

// On a server without them each option is greyed and the page says why:
// 2017 RTM + GDR (14.0.2150) has neither, 2016 SP3 has Persist only.
func TestNewStatisticsGreysOptionsTheServerLacks(t *testing.T) {
	for _, c := range []struct {
		major, build      int
		autoDrop, persist bool
	}{
		{14, 2150, false, false},
		{13, 6500, false, true},
		{16, 4085, true, true},
	} {
		sc, _ := newGConn(t)
		info := sc.Server.Info()
		info.VersionMajor, info.VersionBuild = c.major, c.build
		d := &NewStatisticsDialog{dbName: "AppDB", schema: "dbo", table: "Orders"}
		d.sc = sc
		d.pages = []string{"General"}
		d.forms = make([]*propsheet.Form, 1)
		d.applyFns = make([]propApply, 1)
		d.buildPages(nstatTestPrefetch())
		f := d.forms[0]
		editSelect(t, f, "Sampling", "Full scan")
		if got := checkRow(t, f, "Drop automatically on schema change").Enabled(); got != c.autoDrop {
			t.Errorf("%d.%d: Drop automatically enabled = %v, want %v", c.major, c.build, got, c.autoDrop)
		}
		if got := checkRow(t, f, "Persist sample percent").Enabled(); got != c.persist {
			t.Errorf("%d.%d: Persist enabled = %v, want %v", c.major, c.build, got, c.persist)
		}
		if note := nstatNotes(f); (c.autoDrop && c.persist) == strings.Contains(note, "needs SQL Server") {
			t.Errorf("%d.%d: notes %q, want the reason exactly when an option is greyed", c.major, c.build, note)
		}
	}
}

func nstatNotes(f *propsheet.Form) string {
	var out []string
	for _, r := range f.Rows() {
		if n, ok := r.(*propsheet.NoteRow); ok {
			out = append(out, n.Text())
		}
	}
	return strings.Join(out, "\n")
}
