//go:build livedb

// Live check of Manage Policy Categories: throwaway categories are added,
// renamed, un-mandated and removed through the page and read back.
//
//	go test -tags livedb ./internal/tui/ -run TestLivePolicyCategories -v \
//	  -livedb 'sqlserver://sa:PASS@host?TrustServerCertificate=true'
//
// The writes run in a transaction that is rolled back.
package tui

import (
	"context"
	"errors"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/propsheet"
)

func TestLivePolicyCategories(t *testing.T) {
	sc, ctx := livePropConn(t)
	pm := sc.Server.Policies()
	rollback := errors.New("rolled back on purpose")
	err := sc.Server.InTransaction(ctx, func(ctx context.Context) error {
		edit := func(change func(f *propsheet.Form)) {
			t.Helper()
			f, apply, err := policyCategoryPropPages(sc)[0].load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if f.Dirty() {
				t.Error("dirty as loaded")
			}
			change(f)
			f.Commit()
			if err := f.Validate(); err != nil {
				t.Fatal(err)
			}
			if err := apply(ctx); err != nil {
				t.Fatal(err)
			}
		}
		edit(func(f *propsheet.Form) {
			for _, name := range []string{"gossms_live_c'at", "gossms_live_cat2"} {
				editText(t, f, "New category name", name)
				clickButton(t, f, "Add")
			}
		})
		if c, err := pm.CategoryByName(ctx, "gossms_live_c'at"); err != nil || !c.MandateDatabaseSubscriptions {
			t.Fatalf("created %+v, %v", c, err)
		}
		edit(func(f *propsheet.Form) {
			selectGridRow(t, plainGrid(t, f), 0, "gossms_live_c'at")
			editText(t, f, "Category name", "gossms_live_renamed")
			editCheck(t, f, "Mandate for every database", false)
			selectGridRow(t, plainGrid(t, f), 0, "gossms_live_cat2")
			clickButton(t, f, "Remove")
		})
		if c, err := pm.CategoryByName(ctx, "gossms_live_renamed"); err != nil || c.MandateDatabaseSubscriptions {
			t.Errorf("edited %+v, %v", c, err)
		}
		for _, gone := range []string{"gossms_live_c'at", "gossms_live_cat2"} {
			if _, err := pm.CategoryByName(ctx, gone); !errors.Is(err, gosmo.ErrNotFound) {
				t.Errorf("%s: %v, want not found", gone, err)
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
