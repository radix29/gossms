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

// new_policy_condition_dialog.go is the New Condition dialog (Management ▸
// Policy Management ▸ Conditions), built on newObjectDialog. General names the
// condition, picks its facet and holds the expression editor
// (policy_condition_editor.go); one statement creates it with its description.

// policyConditionPrefetch is what the dialog reads before it opens.
type policyConditionPrefetch struct {
	existingNames *nameSet
}

func fetchPolicyConditionPrefetch(ctx context.Context, sc *db.ServerConn) (*policyConditionPrefetch, error) {
	conditions, err := sc.Server.Policies().Conditions(ctx)
	if err != nil {
		return nil, err
	}
	pf := &policyConditionPrefetch{existingNames: newNameSet(serverCollation(sc))}
	for _, c := range conditions {
		pf.existingNames.Add(c.Name)
	}
	return pf, nil
}

// NewPolicyConditionDialog is the New Condition dialog.
type NewPolicyConditionDialog struct {
	newObjectDialog[policyConditionPrefetch]
	facet string // the facet it was opened from, "" for none
}

// show opens the dialog with facet, an internal name, selected.
func (d *NewPolicyConditionDialog) show(sc *db.ServerConn, facet string) {
	d.facet = facet
	d.newObjectDialog.show(sc)
}

// NewNewPolicyConditionDialog creates the dialog and wires its callbacks.
func NewNewPolicyConditionDialog(app *App) *NewPolicyConditionDialog {
	d := &NewPolicyConditionDialog{}
	d.init(app, newObjectConfig[policyConditionPrefetch]{
		title: "New Condition",
		noun:  "Condition",
		pages: []string{"General", "Description"},
		fetch: fetchPolicyConditionPrefetch,
		build: d.buildPages,
		refresh: func(sc *db.ServerConn) {
			d.app.explorer.ReloadFolders(sc, folderOf("", NodePolicyConditions))
			d.app.stalePolicyDetails(sc, nodeData{Type: NodePolicyCondition})
		},
	})
	return d
}

func (d *NewPolicyConditionDialog) buildPages(pf *policyConditionPrefetch) {
	sc := d.sc
	facets := listedPolicyFacets()
	names := slicex.Map(facets, func(f *gosmo.PolicyFacetInfo) string { return f.DisplayName })

	nameField := propsheet.Text("Condition name", "", 40)
	first := max(0, slices.IndexFunc(facets, func(f *gosmo.PolicyFacetInfo) bool { return f.Name == d.facet }))
	facetField := propsheet.Select("Facet", names, first)
	facetField.SetFitItems(true)
	ed := newPolicyConditionEditor(facets[first], nil)
	facetField.SetOnChange(func(v string) {
		if i := slices.Index(names, v); i >= 0 {
			ed.setFacet(facets[i])
		}
	})
	d.forms[0] = propsheet.NewForm(append([]propsheet.Row{
		propsheet.Section("Condition"),
		nameField,
		facetField,
	}, ed.rows()...)...)

	description := policyDescriptionRow("")
	d.forms[1] = propsheet.NewForm(description)

	var req gosmo.CreatePolicyConditionRequest
	d.objectName = func() string { return strings.TrimSpace(nameField.Value()) }
	d.preflight = func() error {
		name := d.objectName()
		if name == "" {
			return fmt.Errorf("condition name is required")
		}
		if pf.existingNames.Has(name) {
			return fmt.Errorf("a condition named %q already exists", name)
		}
		e, err := ed.expression()
		if err != nil {
			return err
		}
		req = gosmo.CreatePolicyConditionRequest{Name: name, Facet: ed.facet.Name, Expression: e, Description: policyDescriptionValue(description)}
		return nil
	}
	d.applyFns[0] = func(ctx context.Context) error {
		_, err := sc.Server.Policies().CreateCondition(ctx, req)
		return err
	}
}
