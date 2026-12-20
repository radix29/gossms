package tui

import (
	"context"
	"fmt"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/loop"
)

// PropertyRow re-exports the tuikit dialogs.PropertyRow type so application
// code can refer to tui.PropertyRow without importing tuikit directly.
type PropertyRow = dialogs.PropertyRow

// PropertySection re-exports dialogs.PropertySection — a group-heading row
// for a PropertyRow list.
func PropertySection(caption string) PropertyRow { return dialogs.PropertySection(caption) }

// PropertiesDialog wraps tuikit/dialogs.PropertiesDialog, the flat single-page
// key/value viewer used for the About box and Object Dependencies. Multi-page,
// editable dialogs use PropDialog (prop_dialog.go / propsheet.PropertySheet); a
// page list and OK/Cancel/Apply are unnecessary weight for these two read-only
// lists.
type PropertiesDialog struct {
	*dialogs.PropertiesDialog

	// run guards against a slow, superseded fetch (ShowDependencies) overwriting the
	// dialog with results for an object no longer shown, and cancels its reads when
	// superseded.
	run latest
}

// NewPropertiesDialog creates a generic properties dialog.
func NewPropertiesDialog(app *App) *PropertiesDialog {
	d := &PropertiesDialog{PropertiesDialog: dialogs.NewPropertiesDialog()}
	// A Dependencies fetch still out when the dialog closes has nowhere to land: stop
	// its queries now rather than at childFetchTimeout.
	d.OnClose = d.run.Abandon
	return d
}

// ShowGenericProperties shows arbitrary key-value pairs (e.g. About box).
// Supersedes the run in flight like ShowDependencies on every new show: this
// dialog is a single shared instance reused for both features, so a Dependencies
// fetch still in flight when it is repurposed here (Escape out of Object
// Dependencies, then Help > About before the fetch lands) must not land later and
// overwrite these rows with stale dependency data.
func (d *PropertiesDialog) ShowGenericProperties(title string, rows []PropertyRow) {
	d.run.Abandon()
	d.ShowProperties(title, rows)
}

// ShowGenericPropertiesSized is ShowGenericProperties at an explicit dialog
// size, for content the default 60x24 can't hold (the About box).
func (d *PropertiesDialog) ShowGenericPropertiesSized(title string, rows []PropertyRow, w, h int) {
	d.run.Abandon()
	d.ShowPropertiesSized(title, rows, w, h)
}

// ShowDependencies loads and displays what schema.name depends on and what
// depends on it: SSMS's Object Dependencies dialog. Both lists are network round
// trips, so the load is asynchronous and guarded by d.run: this dialog is a
// single shared instance, and a result landing after it has been closed or
// repurposed must not overwrite what it shows now. Its reads stop as soon as it
// is superseded.
func (d *PropertiesDialog) ShowDependencies(app *App, sc *db.ServerConn, dbName, schema, name string) {
	if !app.isConnected(sc) {
		d.run.Abandon()
		d.ShowProperties("Object Dependencies", []PropertyRow{
			{Key: "Status", Value: "Not connected"},
		})
		return
	}
	title := fmt.Sprintf("Dependencies: %s.%s", schema, name)

	d.ShowProperties(title, []PropertyRow{{Key: "Status", Value: "Loading..."}})
	loop.RunLatest(app.runner(), &d.run, sc.Server.Context(), "loading dependencies", loop.LatestRunOptions{
		Timeout: childFetchTimeout,
		Accept:  d.Visible,
		Repair: func() {
			d.ShowProperties(title, []PropertyRow{
				{Key: "Error", Value: "Loading stopped unexpectedly — see the log for details."},
			})
		},
	}, func(ctx context.Context) ([]PropertyRow, error) {
		return fetchDependencyRows(ctx, sc, dbName, schema, name)
	}, func(rows []PropertyRow, err error) {
		if err != nil {
			d.ShowProperties(title, []PropertyRow{{Key: "Error", Value: err.Error()}})
			return
		}
		d.ShowPropertiesFitted(title, rows)
	})
}

// fetchDependencyRows runs the gosmo dependency queries for the Dependencies
// dialog. Called from a background goroutine (ShowDependencies); must not touch
// UI state. ctx bounds the whole call (the caller's childFetchTimeout) so a hung
// server leaves the goroutine and its connection to time out.
func fetchDependencyRows(ctx context.Context, sc *db.ServerConn, dbName, schema, name string) ([]PropertyRow, error) {
	dbObj, err := sc.Server.DatabaseByName(ctx, dbName)
	if err != nil {
		return nil, err
	}
	deps, err := dbObj.Dependencies(ctx, schema, name)
	if err != nil {
		return nil, err
	}
	dependents, err := dbObj.Dependents(ctx, schema, name)
	if err != nil {
		return nil, err
	}

	empty := "(none)"
	if len(deps) == 0 || len(dependents) == 0 {
		visible, err := dbObj.HasPermission(ctx, "VIEW DEFINITION")
		if err != nil {
			return nil, err
		}
		if !visible {
			empty = "N/A (database VIEW DEFINITION required)"
		}
	}
	var rows []PropertyRow
	if len(deps) == 0 {
		rows = append(rows, PropertyRow{Key: "Depends On", Value: empty})
	}
	for _, dep := range deps {
		rows = append(rows, PropertyRow{Key: "Depends On", Value: dependencyLabel(dep)})
	}
	if len(dependents) == 0 {
		rows = append(rows, PropertyRow{Key: "Used By", Value: empty})
	}
	for _, dep := range dependents {
		rows = append(rows, PropertyRow{Key: "Used By", Value: dependencyLabel(dep)})
	}
	return rows, nil
}

// dependencyLabel is one Dependencies row's value. A caller-dependent edge says
// so: it was matched by name (an unqualified EXEC, resolved the way the module's
// owner would), so a caller with another default schema may reach a different
// object, or none.
func dependencyLabel(dep *gosmo.Dependency) string {
	if dep.IsCallerDependent {
		return fmt.Sprintf("%s.%s (%s, caller-dependent)", dep.Schema, dep.Name, dep.TypeDesc)
	}
	return fmt.Sprintf("%s.%s (%s)", dep.Schema, dep.Name, dep.TypeDesc)
}
