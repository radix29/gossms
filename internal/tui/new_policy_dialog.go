package tui

import (
	"context"
	"fmt"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/propsheet"
)

// new_policy_dialog.go is the New Policy dialog (Management ▸ Policy Management
// ▸ Policies), built on newObjectDialog over the editor Policy Properties uses
// (policy_editor.go). One write creates the policy with its targets and texts.

// policyPrefetch is what the dialog reads before it opens.
type policyPrefetch struct {
	existingNames *nameSet
	choices       *policyChoices
	categories    []*gosmo.PolicyCategory
}

func fetchPolicyPrefetch(ctx context.Context, sc *db.ServerConn) (*policyPrefetch, error) {
	pm := sc.Server.Policies()
	policies, err := pm.Policies(ctx)
	if err != nil {
		return nil, err
	}
	pf := &policyPrefetch{existingNames: newNameSet(serverCollation(sc))}
	for _, p := range policies {
		pf.existingNames.Add(p.Name)
	}
	if pf.choices, err = fetchPolicyChoices(ctx, sc); err != nil {
		return nil, err
	}
	pf.categories, err = pm.Categories(ctx)
	return pf, err
}

// NewPolicyDialog is the New Policy dialog.
type NewPolicyDialog struct {
	newObjectDialog[policyPrefetch]
	facet string // the facet it was opened from, "" for none
}

// show opens the dialog, facet's conditions listed first.
func (d *NewPolicyDialog) show(sc *db.ServerConn, facet string) {
	d.facet = facet
	d.newObjectDialog.show(sc)
}

// NewNewPolicyDialog creates the dialog and wires its callbacks.
func NewNewPolicyDialog(app *App) *NewPolicyDialog {
	d := &NewPolicyDialog{}
	d.init(app, newObjectConfig[policyPrefetch]{
		title: "New Policy",
		noun:  "Policy",
		pages: []string{"General", "Description"},
		fetch: fetchPolicyPrefetch,
		build: d.buildPages,
		refresh: func(sc *db.ServerConn) {
			d.app.explorer.ReloadFolders(sc, folderOf("", NodePolicies))
			d.app.stalePolicyDetails(sc, nodeData{Type: NodePolicy})
		},
	})
	return d
}

func (d *NewPolicyDialog) buildPages(pf *policyPrefetch) {
	sc := d.sc
	nameField := propsheet.Text("Policy name", "", 40)
	pf.choices.facet = d.facet
	ed := newPolicyEditor(pf.choices, policySettings{}, nil)
	d.forms[0] = propsheet.NewForm(append([]propsheet.Row{
		propsheet.Section("Policy"),
		nameField,
	}, ed.rows()...)...)
	texts := newPolicyTexts(&gosmo.Policy{}, pf.categories)
	d.forms[1] = propsheet.NewForm(texts.rows()...)

	var req gosmo.CreatePolicyRequest
	d.objectName = func() string { return strings.TrimSpace(nameField.Value()) }
	d.preflight = func() error {
		name := d.objectName()
		if name == "" {
			return fmt.Errorf("policy name is required")
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("a policy named %q already exists", name)
		}
		if err := ed.validate(); err != nil {
			return err
		}
		req = ed.request()
		req.Name = name
		req.Category = texts.category.value()
		req.Description = policyDescriptionValue(texts.description)
		req.HelpText, req.HelpLink = texts.helpText.Value(), texts.helpLink.Value()
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		_, err := sc.Server.Policies().CreatePolicy(ctx, req)
		return err
	}
}
