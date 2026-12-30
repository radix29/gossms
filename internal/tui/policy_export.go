package tui

import (
	"context"
	"fmt"

	"github.com/radix29/gokit/fileutil"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

// policy_export.go is a policy's Export Policy: the XML file SSMS writes, with
// the policy's conditions, targets and Agent schedule. import_policy_dialog.go
// reads one.

// exportPolicyItem is Export Policy, on user and system policies as in SSMS.
// Not gated: it only reads. A policy on a schedule the login cannot see fails
// with that.
func exportPolicyItem(a *App, sc *db.ServerConn, policy string) controls.MenuItem {
	return controls.MenuItem{Label: "Export Policy...", Action: func() { a.exportPolicy(sc, policy) }}
}

// exportPolicy reads the policy first and only then asks for a file, as
// scriptDestinations does, so a failure has not prompted for one.
func (a *App) exportPolicy(sc *db.ServerConn, name string) {
	if !a.requireConn(sc) {
		return
	}
	a.setStatus("Reading policy " + name + "...")
	a.safegoRepair("exporting a policy", func() { a.setStatus("") }, func() {
		ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
		defer cancel()
		data, err := policyFileOf(ctx, sc, name)
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Export failed: %v", withPermissionAdvice(err)))
				return
			}
			a.setStatus("")
			a.chooseSaveFile("Export Policy", core.SafeFileName(name)+".xml", func(path string) { a.writeExport(fmt.Sprintf("Policy %q", name), path, data) }, nil)
		})
	})
}

func policyFileOf(ctx context.Context, sc *db.ServerConn, name string) ([]byte, error) {
	f, err := sc.Server.Policies().ExportPolicy(ctx, name)
	if err != nil {
		return nil, err
	}
	return gosmo.FormatPolicyFile(f)
}

// writeExport writes data to a file on this machine, what naming it in the
// status, off the UI goroutine: the path may be a slow share.
func (a *App) writeExport(what, path string, data []byte) {
	a.setStatus("Exporting to " + path + "...")
	a.safegoRepair("writing an exported file", func() { a.setStatus("") }, func() {
		err := fileutil.WriteAtomic(path, data, 0o644)
		a.postAndWake(func() {
			if err != nil {
				a.setStatus(fmt.Sprintf("Export failed: %v", err))
				return
			}
			a.setStatus(what + " exported to " + path)
		})
	})
}
