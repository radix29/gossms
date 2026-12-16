package tui

import (
	"database/sql/driver"
	"testing"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
)

// The Details page's Sampling method is the last update's actual ratio,
// RowsSampled/Rows — never PersistedSamplePercent, the policy a later
// automatic update reuses.
func TestStatisticSamplingMethodUsesActualRatio(t *testing.T) {
	for _, tc := range []struct {
		name string
		hdr  gosmo.StatisticHeader
		want string
	}{
		{"never updated", gosmo.StatisticHeader{}, "Not yet computed"},
		{"half sampled, no persisted policy", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 50}, "Sample 50.0 %"},
		{"half sampled, other persisted policy", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 50, PersistedSamplePercent: 25}, "Sample 50.0 %"},
		{"full scan", gosmo.StatisticHeader{Updated: "x", Rows: 100, RowsSampled: 100, PersistedSamplePercent: 25}, "Full scan"},
		{"just short of full never rounds up", gosmo.StatisticHeader{Updated: "x", Rows: 100000, RowsSampled: 99999}, "Sample 99.9 %"},
		{"empty table", gosmo.StatisticHeader{Updated: "x"}, "No rows"},
		{"nothing sampled", gosmo.StatisticHeader{Updated: "x", Rows: 100}, "No rows sampled"},
	} {
		if got := statisticSamplingMethod(&tc.hdr); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStatisticColumnsClearMetadataMissingFromTheLaterTableRead(t *testing.T) {
	sc, inst := newGConn(t, dbByNameResp(idxDatabase, 5), idxTableResp(),
		fakeResponse{match: "JOIN   sys.stats_columns", db: idxDatabase, cols: 1,
			rows: [][]driver.Value{{"PlacedAt"}, {"RenamedAfterStatisticRead"}}},
		fabricStatisticResponse(false, true), typedColumnResp())
	form, _ := loadPageG(t, pageStatisticColumns(sc, idxDatabase, idxSchema, idxTable, "ST_Selected"), inst)
	if got := staticValue(t, form, "Data type"); got != "datetime2(0)" {
		t.Fatalf("initial column type = %q, want datetime2(0)", got)
	}

	gridKey(t, plainGrid(t, form), tcell.KeyDown)
	if got := staticValue(t, form, "Selected column"); got != "RenamedAfterStatisticRead" {
		t.Fatalf("selected column = %q, want the column without later metadata", got)
	}
	for _, label := range []string{"Data type", "Nullable", "Computed", "Collation"} {
		if got := staticValue(t, form, label); got != "" {
			t.Errorf("%s = %q, want no metadata from the previous column", label, got)
		}
	}
	assertNoStatementsIn(t, inst, idxDatabase)
}
