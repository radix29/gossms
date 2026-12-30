package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// new_operator_dialog.go is the New Operator dialog (Object Explorer's SQL
// Server Agent > Operators folder). A single-page entity still built on
// propsheet.PropertySheet (one "General" page) so OK/Cancel/Apply/Script
// Changes behave as in every other dialog.

// noperatorPrefetch holds the one shared prefetch this dialog is built from:
// existing operator names (name-uniqueness preflight) and operator categories
// (Category dropdown).
type noperatorPrefetch struct {
	existingNames *nameSet
	categories    []string
}

func fetchNewOperatorPrefetch(ctx context.Context, sc *db.ServerConn) (*noperatorPrefetch, error) {
	ops, err := sc.Server.Operators(ctx)
	if err != nil {
		return nil, err
	}
	existing := newNameSet(msdbCollation(ctx, sc))
	for _, o := range ops {
		existing.Add(o.Name)
	}
	cats, err := sc.Server.Categories(ctx, gosmo.CategoryClassOperator)
	if err != nil {
		return nil, err
	}
	catNames := slicex.Map(cats, func(c *gosmo.Category) string { return c.Name })
	return &noperatorPrefetch{existingNames: existing, categories: catNames}, nil
}

// NewOperatorDialog is the New Operator creation dialog.
type NewOperatorDialog struct {
	newObjectDialog[noperatorPrefetch]
}

// NewNewOperatorDialog creates the dialog and wires its callbacks.
func NewNewOperatorDialog(app *App) *NewOperatorDialog {
	d := &NewOperatorDialog{}
	d.init(app, newObjectConfig[noperatorPrefetch]{
		title:          "New Operator",
		noun:           "Operator",
		pages:          []string{"General"},
		scriptDatabase: "msdb",
		fetch:          fetchNewOperatorPrefetch,
		build:          d.buildPages,
		refresh:        func(sc *db.ServerConn) { d.app.reloadAgentFolders(sc, folderOf("", NodeAgentOperators)) },
	})
	return d
}

func (d *NewOperatorDialog) buildPages(pf *noperatorPrefetch) {
	sc := d.sc

	nameField := propsheet.Text("Name", "", 30)
	enabledRow := propsheet.Check("Enabled", true)
	emailField := propsheet.Text("E-mail address", "", 40)
	emailField.SetValidate(agentTextValidate("the e-mail address", maxAgentEmailAddress))
	catItems := append([]string{noneItem}, pf.categories...)
	categoryRow := propsheet.Select("Category", catItems, 0)

	d.forms[0] = propsheet.NewForm(
		propsheet.Section("Operator identity"),
		nameField, enabledRow,
		propsheet.Section("Notifications"),
		emailField, categoryRow,
		propsheet.Section("Pager operator"),
		propsheet.Note("<excluded — SQL-only scope>"),
		propsheet.Section("Net send operator"),
		propsheet.Note("<excluded — SQL-only scope>"),
	)
	d.objectName = func() string { return strings.TrimSpace(nameField.Value()) }
	d.preflight = func() error {
		name := d.objectName()
		if err := agentNameValidate("operator")(name); err != nil {
			return err
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("an operator named %q already exists", name)
		}
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		req := gosmo.CreateOperatorRequest{
			Name: d.objectName(), Enabled: enabledRow.Checked(), EmailAddress: emailField.Value(),
		}
		if categoryRow.Selected() != 0 {
			req.Category = categoryRow.Value()
		}
		_, err := sc.Server.CreateOperator(ctx, req)
		return err
	}
}
