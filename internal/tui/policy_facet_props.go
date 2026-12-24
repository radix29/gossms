package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/slicex"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// policy_facet_props.go is Facet Properties (Management ▸ Policy Management ▸
// Facets), read-only: what a condition on the facet can test, from gosmo's
// catalogue, and the policies and conditions that use it, from the server.

func policyFacetPropPages(sc *db.ServerConn, name string) []propPage {
	return []propPage{
		pagePolicyFacetGeneral(name),
		pagePolicyFacetPolicies(sc, name),
		pagePolicyFacetConditions(sc, name),
	}
}

func pagePolicyFacetGeneral(name string) propPage {
	return propPage{
		title: "General",
		load: func(context.Context) (*propsheet.Form, propApply, error) {
			facet, ok := gosmo.PolicyFacetInfoByName(name)
			if !ok {
				return nil, nil, fmt.Errorf("goSSMS does not know the facet %q", name)
			}
			rows := slicex.Map(facet.Properties, func(p gosmo.PolicyFacetProperty) []string {
				return []string{p.Name, policyTypeName(p.Type), flattenLogText(p.Description)}
			})
			grid := controls.NewDataGrid()
			grid.SetData([]string{"Name", "Type", "Description"}, rows)
			grid.SetCellCursor(true)

			display := propsheet.Static("Display name", "")
			about := propsheet.Static("Description", "")
			typ := propsheet.Static("Type", "")
			operators := propsheet.Static("Operators", "")
			values := propsheet.Static("Values", "")
			propsheet.NewStaticBlock(display, about, typ, operators, values).
				BindGrid(grid, func(i int) []string {
					p := facet.Properties[i]
					return []string{p.DisplayName, flattenLogText(p.Description), p.Type.Name,
						strings.Join(p.Type.Operators, ", "), strings.Join(policyValueChoices(p.Type), ", ")}
				})

			return propsheet.NewForm(
				propsheet.Section("Facet"),
				propsheet.Static("Name", facet.DisplayName),
				propsheet.Static("Internal name", facet.Name),
				propsheet.Static("Description", flattenLogText(facet.Description)),
				propsheet.Static("Applies to", policyFacetTargetsText(facet)),
				propsheet.Static("Evaluation modes", policyFacetModesText(facet)),
				propsheet.Static("Server restriction", yesNo(facet.CanRestrictServer)),
				propsheet.Section("Properties"),
				propsheet.NewGridRow(grid, 10),
				propsheet.Section("Selected property"),
				display, about, typ, operators, values,
			), nil, nil
		},
	}
}

func pagePolicyFacetPolicies(sc *db.ServerConn, name string) propPage {
	return propPage{
		title: "Dependent Policies",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			policies, err := sc.Server.Policies().Policies(ctx)
			if err != nil {
				return nil, nil, err
			}
			policies = slices.DeleteFunc(policies, func(p *gosmo.Policy) bool { return p.Facet != name })
			return policyDependentsForm("Policies whose check condition is on this facet",
				"No policy checks a condition on this facet.", policies), nil, nil
		},
	}
}

func pagePolicyFacetConditions(sc *db.ServerConn, name string) propPage {
	return propPage{
		title: "Dependent Conditions",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			conditions, err := sc.Server.Policies().Conditions(ctx)
			if err != nil {
				return nil, nil, err
			}
			var rows [][]string
			for _, c := range conditions {
				if c.Facet == name {
					rows = append(rows, []string{c.Name, policyConditionText(c), yesNo(c.IsSystem), formatSQLDate(c.CreateDate)})
				}
			}
			grid := controls.NewDataGrid()
			grid.SetData([]string{"Name", "Expression", "System", "Created"}, rows)
			grid.SetCellCursor(true)
			f := propsheet.NewForm(propsheet.Section("Conditions on this facet"), propsheet.NewGridRow(grid, 14))
			if len(rows) == 0 {
				f.Add(propsheet.Note("No condition is on this facet."))
			}
			return f, nil, nil
		},
	}
}

// policyFacetModes are the evaluation modes the facet supports, in SSMS's
// order. On demand always is; f may be nil.
func policyFacetModes(f *gosmo.PolicyFacetInfo) []gosmo.PolicyEvaluationMode {
	out := []gosmo.PolicyEvaluationMode{gosmo.PolicyOnDemand}
	for _, m := range []gosmo.PolicyEvaluationMode{gosmo.PolicyOnSchedule, gosmo.PolicyOnChangeLogOnly, gosmo.PolicyOnChangePrevent} {
		if f != nil && f.Supports(m) {
			out = append(out, m)
		}
	}
	return out
}

func policyFacetModesText(f *gosmo.PolicyFacetInfo) string {
	modes := policyFacetModes(f)
	names := slicex.Map(modes, func(m gosmo.PolicyEvaluationMode) string { return m.String() })
	return strings.Join(names, ", ")
}

// policyTypeName is a property type's name without its .NET namespace.
func policyTypeName(t *gosmo.PolicyPropertyType) string {
	return t.Name[strings.LastIndexByte(t.Name, '.')+1:]
}
