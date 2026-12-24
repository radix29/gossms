package tui

import (
	"context"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/propsheet"
)

// policy_condition_props.go is Condition Properties (Management ▸ Policy
// Management ▸ Conditions). The name is changed by the tree's Rename and the
// facet, as in SSMS, not at all. A system condition is shown read-only: SSMS
// protects it and the server does not.

func policyConditionPropPages(sc *db.ServerConn, name string) []propPage {
	find := func(ctx context.Context) (*gosmo.PolicyCondition, error) {
		return sc.Server.Policies().ConditionByName(ctx, name)
	}
	return []propPage{
		withRequires(pagePolicyConditionGeneral(sc, name, find), "", gate.PolicyWriteRights()...),
		withRequires(pagePolicyConditionDescription(sc, name, find), "", gate.PolicyWriteRights()...),
		pagePolicyConditionDependents(find),
	}
}

const policySystemConditionNote = "Read-only: SQL Server installed this condition, and its own policies depend on it."

func pagePolicyConditionGeneral(sc *db.ServerConn, name string, find func(context.Context) (*gosmo.PolicyCondition, error)) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			c, err := find(ctx)
			if err != nil {
				return nil, nil, err
			}
			e, err := c.ParseExpression()
			if err != nil {
				return nil, nil, err
			}
			facet, _ := gosmo.PolicyFacetInfoByName(c.Facet)
			ed := newPolicyConditionEditor(facet, e)
			f := propsheet.NewForm(append([]propsheet.Row{
				propsheet.Section("Condition"),
				propsheet.Static("Name", c.Name),
				propsheet.Static("Facet", policyFacetName(c.Facet)),
				propsheet.Note("A change applies at once to every policy that uses the condition; Dependent Policies lists them."),
			}, ed.rows()...)...)
			return policyForm(c.IsSystem, policySystemConditionNote, f, func(ctx context.Context) error {
				if !ed.gridRow.Dirty() {
					return nil
				}
				e, err := ed.expression()
				if err != nil {
					return err
				}
				return sc.Server.Policies().ConditionRef(name).Alter(ctx, gosmo.PolicyConditionChanges{Expression: e})
			})
		},
	}
}

// policyDescriptionRow is the Description page's text box.
func policyDescriptionRow(text string) *propsheet.EditorRow {
	row := propsheet.NewEditorRow("Description", editor.NewEditor(nil), 8)
	row.SetValue(text) // the row's own, which also makes text its unedited value
	return row
}

// policyDescriptionValue is its text as a write takes it. The editor's line
// ends are LF; SSMS's text box shows a lone LF as nothing, the lines joined.
func policyDescriptionValue(row *propsheet.EditorRow) string {
	return strings.ReplaceAll(row.Value(), "\n", "\r\n")
}

func pagePolicyConditionDescription(sc *db.ServerConn, name string, find func(context.Context) (*gosmo.PolicyCondition, error)) propPage {
	return propPage{
		title: "Description",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			c, err := find(ctx)
			if err != nil {
				return nil, nil, err
			}
			text := policyDescriptionRow(c.Description)
			f := propsheet.NewForm(
				text,
				propsheet.Section("History"),
				propsheet.Static("Created by", c.CreatedBy),
				propsheet.Static("Created", formatSQLDate(c.CreateDate)),
				propsheet.Static("Modified by", orDefault(c.ModifiedBy, "(never modified)")),
				propsheet.Static("Modified", formatSQLDate(c.ModifyDate)),
			)
			return policyForm(c.IsSystem, policySystemConditionNote, f, func(ctx context.Context) error {
				if !text.Dirty() {
					return nil
				}
				return sc.Server.Policies().ConditionRef(name).Alter(ctx, gosmo.PolicyConditionChanges{Description: new(policyDescriptionValue(text))})
			})
		},
	}
}

var policyDependentColumns = []string{"Name", "State", "Evaluation mode", "Created"}

// pagePolicyConditionDependents lists the policies that use the condition, as
// their check condition, their server restriction or on a target.
func pagePolicyConditionDependents(find func(context.Context) (*gosmo.PolicyCondition, error)) propPage {
	return propPage{
		title: "Dependent Policies",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			c, err := find(ctx)
			if err != nil {
				return nil, nil, err
			}
			policies, err := c.DependentPolicies(ctx)
			if err != nil {
				return nil, nil, err
			}
			return policyDependentsForm("Policies using this condition", "No policy uses this condition.", policies), nil, nil
		},
	}
}

// policyDependentsForm lists policies under title, or says none.
func policyDependentsForm(title, none string, policies []*gosmo.Policy) *propsheet.Form {
	rows := slicex.Map(policies, func(p *gosmo.Policy) []string {
		return []string{p.Name, enabledText(p.IsEnabled), p.EvaluationMode.String(), formatSQLDate(p.CreateDate)}
	})
	grid := controls.NewDataGrid()
	grid.SetData(policyDependentColumns, rows)
	f := propsheet.NewForm(propsheet.Section(title), propsheet.NewGridRow(grid, 14))
	if len(rows) == 0 {
		f.Add(propsheet.Note(none))
	}
	return f
}
