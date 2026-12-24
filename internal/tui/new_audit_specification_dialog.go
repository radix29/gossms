package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/tuikit/propsheet"
)

// new_audit_specification_dialog.go is the New Server Audit Specification
// dialog (Object Explorer's Security > Server Audit Specifications folder),
// built on newObjectDialog.
//
// The specification is created disabled, matching New Audit and SSMS: Enable
// turns it on, and one enabled at creation records before the user has seen it
// in the tree.

// nauditSpecPrefetch holds what the dialog needs before it opens: existing
// specification names for the uniqueness preflight, the audits to bind to, and
// the action-group pick list, read from the server so it stays right across
// versions.
type nauditSpecPrefetch struct {
	existingNames *nameSet
	auditNames    []string // the audits no server specification holds yet
	audits        int      // every audit on the server, held or not
	actionGroups  []string
}

func fetchNewAuditSpecPrefetch(ctx context.Context, sc *db.ServerConn) (*nauditSpecPrefetch, error) {
	specs, err := sc.Server.ServerAuditSpecifications(ctx)
	if err != nil {
		return nil, err
	}
	audits, err := sc.Server.ServerAudits(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := sc.Server.AuditActionGroups(ctx)
	if err != nil {
		return nil, err
	}
	existing := newNameSet(serverCollation(sc))
	held := make([]string, len(specs))
	for i, s := range specs {
		existing.Add(s.Name)
		held[i] = s.AuditName
	}
	names := slicex.Map(audits, func(a *gosmo.ServerAudit) string { return a.Name })
	return &nauditSpecPrefetch{
		existingNames: existing, auditNames: freeAuditNames(serverCollation(sc), names, held),
		audits: len(audits), actionGroups: groups,
	}, nil
}

// NewAuditSpecificationDialog is the New Server Audit Specification dialog.
type NewAuditSpecificationDialog struct {
	newObjectDialog[nauditSpecPrefetch]
}

// NewNewAuditSpecificationDialog creates the dialog and wires its callbacks.
func NewNewAuditSpecificationDialog(app *App) *NewAuditSpecificationDialog {
	d := &NewAuditSpecificationDialog{}
	d.init(app, newObjectConfig[nauditSpecPrefetch]{
		title: "New Server Audit Specification",
		noun:  "Server Audit Specification",
		pages: []string{"General"},
		fetch: fetchNewAuditSpecPrefetch,
		build: d.buildPages,
		refresh: func(sc *db.ServerConn) {
			d.app.explorer.ReloadFolders(sc, folderOf("", NodeServerAuditSpecifications))
		},
	})
	return d
}

func (d *NewAuditSpecificationDialog) buildPages(pf *nauditSpecPrefetch) {
	sc := d.sc

	nameField := propsheet.Text("Name", "", 40)

	rows := []propsheet.Row{
		propsheet.Section("Specification"),
		nameField,
	}

	// A server with no audit cannot carry a specification (FOR SERVER AUDIT is
	// required) and one whose every audit already has one cannot carry another
	// (freeAuditNames). Say so rather than show an empty dropdown and an error on
	// OK.
	var auditField *propsheet.SelectRow
	switch {
	case len(pf.auditNames) > 0:
		auditField = propsheet.Select("Audit", pf.auditNames, 0)
		rows = append(rows, auditField)
	case pf.audits == 0:
		rows = append(rows, propsheet.Note(
			"This server has no audit yet. Create one under Security > Audits first — a specification must name the audit it writes to."))
	default:
		rows = append(rows, propsheet.Note(
			"Every audit on this server already has a server audit specification, and an audit takes only one. Create another audit under Security > Audits, or add the groups to the existing specification."))
	}

	groups := slices.Clone(pf.actionGroups)
	grid := auditGroupGrid(groups, nil, 14)

	rows = append(rows,
		propsheet.Section("Audit action groups"),
		grid,
		propsheet.Note("Space toggles the selected group. The specification is created disabled — use Enable on the new node to start recording."),
	)

	d.forms[0] = propsheet.NewForm(rows...)
	d.objectName = func() string { return strings.TrimSpace(nameField.Value()) }
	d.preflight = func() error {
		name := d.objectName()
		if name == "" {
			return fmt.Errorf("specification name is required")
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("a server audit specification named %q already exists", name)
		}
		if auditField == nil {
			return fmt.Errorf("this server has no audit free to bind the specification to")
		}
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		chosen := tickedAuditGroups(grid, groups)
		_, err := sc.Server.CreateServerAuditSpecification(ctx, gosmo.CreateServerAuditSpecificationRequest{
			Name:         d.objectName(),
			AuditName:    auditField.Value(),
			ActionGroups: chosen,
		})
		return err
	}
}
