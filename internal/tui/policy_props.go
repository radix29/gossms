package tui

import (
	"context"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// policy_props.go is Policy Properties (Management ▸ Policy Management ▸
// Policies). The name is changed by the tree's Rename. A system policy is shown
// read-only: SSMS protects it and the server does not.

func policyPropPages(sc *db.ServerConn, name string) []propPage {
	return []propPage{
		withRequires(pagePolicyGeneral(sc, name), "", gate.PolicyWriteRights()...),
		withRequires(pagePolicyDescription(sc, name), "", gate.PolicyWriteRights()...),
	}
}

const policySystemNote = "Read-only: SQL Server installed this policy."

// policyForm is a writable page's form and apply, both made read-only, under
// note, for an object SQL Server installed.
func policyForm(isSystem bool, note string, f *propsheet.Form, apply propApply) (*propsheet.Form, propApply, error) {
	if !isSystem {
		return f, apply, nil
	}
	f.Prepend(propsheet.Note(note))
	f.SetReadOnly(true)
	return f, nil, nil
}

func pagePolicyGeneral(sc *db.ServerConn, name string) propPage {
	return propPage{
		title: "General",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			pm := sc.Server.Policies()
			p, err := pm.PolicyByName(ctx, name)
			if err != nil {
				return nil, nil, err
			}
			choices, err := fetchPolicyChoices(ctx, sc)
			if err != nil {
				return nil, nil, err
			}
			var targets policyTargets
			if p.ObjectSetName != "" {
				set, err := pm.ObjectSetByName(ctx, p.ObjectSetName)
				if err != nil {
					return nil, nil, err
				}
				facet, _ := gosmo.PolicyFacetInfoByName(set.Facet)
				targets = storedPolicyTargets(facet, set)
			}
			ed := newPolicyEditor(choices, policySettings{condition: p.ConditionName, facet: p.Facet, mode: p.EvaluationMode,
				enabled: p.IsEnabled, schedule: p.ScheduleUID, root: p.RootConditionName}, targets)
			f := propsheet.NewForm(append([]propsheet.Row{
				propsheet.Section("Policy"),
				propsheet.Static("Name", p.Name),
			}, ed.rows()...)...)
			return policyForm(p.IsSystem, policySystemNote, f, func(ctx context.Context) error {
				return pm.PolicyRef(name).Alter(ctx, ed.changes())
			})
		},
	}
}

func pagePolicyDescription(sc *db.ServerConn, name string) propPage {
	return propPage{
		title: "Description",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			pm := sc.Server.Policies()
			p, err := pm.PolicyByName(ctx, name)
			if err != nil {
				return nil, nil, err
			}
			categories, err := pm.Categories(ctx)
			if err != nil {
				return nil, nil, err
			}
			texts := newPolicyTexts(p, categories)
			f := propsheet.NewForm(append(texts.rows(),
				propsheet.Section("History"),
				propsheet.Static("Created by", p.CreatedBy),
				propsheet.Static("Created", formatSQLDate(p.CreateDate)),
				propsheet.Static("Modified by", orDefault(p.ModifiedBy, "(never modified)")),
				propsheet.Static("Modified", formatSQLDate(p.ModifyDate)),
			)...)
			return policyForm(p.IsSystem, policySystemNote, f, func(ctx context.Context) error {
				return pm.PolicyRef(name).Alter(ctx, texts.changes())
			})
		},
	}
}
