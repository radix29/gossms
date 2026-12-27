package tui

import (
	"context"
	"slices"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gosmo"
	"github.com/radix29/gosmo/gosmotest"
)

// A step's write that succeeds with only a warning says so in the run's success
// report; a message sent whatever happened does not reach it.
func TestApplyStepsNoteServerWarnings(t *testing.T) {
	const warning = "Warning! The maximum key length for a nonclustered index is 1700 bytes."
	f := gosmotest.New(t)
	f.OnExec("CREATE NONCLUSTERED INDEX", func(gosmotest.Query) gosmotest.Result {
		return gosmotest.Result{Notices: []mssql.Error{
			{Number: 5701, Message: "Changed database context to 'app'."},
			{Number: 1945, Message: warning},
		}}
	})
	tbl := f.Server().DatabaseRef("app").TableRef("dbo", "t")
	notes := &applyNotes{}
	ctx := context.WithValue(t.Context(), applyNotesKey{}, notes)
	_, err := runApplySteps(ctx, []propApply{func(ctx context.Context) error {
		_, err := tbl.CreateIndex(ctx, gosmo.CreateIndexRequest{Name: "ix", Type: gosmo.IndexTypeNonClustered,
			KeyColumns: []gosmo.IndexColumnDef{{Name: "a"}}})
		return err
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := notes.text(); got != warning {
		t.Errorf("noted %q, want %q", got, warning)
	}
}

// The first warnings are noted, then once that there were more; chatter counts
// as none.
func TestWarningNotes(t *testing.T) {
	var got []string
	h := warningNotes(func(s string) { got = append(got, s) })
	for _, m := range []gosmo.ServerMessage{
		{Number: 15477, Message: "Caution"}, {Number: 1945, Message: "a"}, {Number: 15457, Message: "Run RECONFIGURE"},
		{Number: 3750, Message: "b"}, {Number: 1945, Message: "c"}, {Number: 1945, Message: "d"},
	} {
		h(m)
	}
	if want := []string{"a", "b", "There were more warnings."}; !slices.Equal(got, want) {
		t.Errorf("noted %q, want %q", got, want)
	}
}
