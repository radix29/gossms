package tui

import (
	"context"
	"strconv"
	"strings"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

// detail_browser_policy_management.go is the Details pane for Management ▸
// Policy Management: the Policies and Conditions folders with their System
// folders, the Facets folder, and one facet with what depends on it. The
// grids show more than SSMS's (docs/policy-management.md § Object Explorer).

// policyDefaultCategory is SSMS's name for the category of a policy that has
// none: it has no row on the server.
const policyDefaultCategory = "<Default>"

// policiesFolderDetail lists the user policies below the System Policies
// folder, or that folder's own.
func policiesFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	policies, err := sc.Server.Policies().Policies(ctx)
	if err != nil {
		return nil, nil, err
	}
	data := func(p *gosmo.Policy) nodeData {
		return nodeData{Type: NodePolicy, Name: p.Name, IsSystem: p.IsSystem, IsEnabled: p.IsEnabled,
			CreateDate: p.CreateDate, PolicyMode: p.EvaluationMode}
	}
	cols := []string{"Name", "State", "Evaluation mode", "Category", "Check condition", "Facet", "Created"}
	system := node.data.Type == NodeSystemPolicies
	var rows [][]string
	if !system {
		rows = systemFolderRow(len(cols), "System Policies", NodeSystemPolicies, objs)
	}
	for _, p := range filterObjects(node.data.Filter, policies, data) {
		if p.IsSystem != system {
			continue
		}
		category := p.Category
		if category == "" {
			category = policyDefaultCategory
		}
		rows = append(rows, []string{p.Name, enabledText(p.IsEnabled), p.EvaluationMode.String(), category,
			p.ConditionName, policyFacetName(p.Facet), formatSQLDate(p.CreateDate)})
		*objs = append(*objs, data(p))
	}
	return cols, rows, nil
}

// policyConditionsFolderDetail lists the user conditions below the System
// Conditions folder, or that folder's own.
func policyConditionsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	conditions, err := sc.Server.Policies().Conditions(ctx)
	if err != nil {
		return nil, nil, err
	}
	data := func(c *gosmo.PolicyCondition) nodeData {
		return nodeData{Type: NodePolicyCondition, Name: c.Name, IsSystem: c.IsSystem, CreateDate: c.CreateDate}
	}
	cols := []string{"Name", "Facet", "Expression", "Created"}
	system := node.data.Type == NodeSystemPolicyConditions
	var rows [][]string
	if !system {
		rows = systemFolderRow(len(cols), "System Conditions", NodeSystemPolicyConditions, objs)
	}
	for _, c := range filterObjects(node.data.Filter, conditions, data) {
		if c.IsSystem != system {
			continue
		}
		rows = append(rows, []string{c.Name, policyFacetName(c.Facet), policyConditionText(c), formatSQLDate(c.CreateDate)})
		*objs = append(*objs, data(c))
	}
	return cols, rows, nil
}

// systemFolderRow is the System folder's row at the head of a listing width
// columns wide, its object appended to objs.
func systemFolderRow(width int, label string, t NodeType, objs *[]nodeData) [][]string {
	row := make([]string, width)
	row[0] = label
	*objs = append(*objs, nodeData{Type: t})
	return [][]string{row}
}

// policyFacetsFolderDetail lists the facets the tree does, from the same
// catalogue. On demand has no column: every facet supports it.
func policyFacetsFolderDetail(_ context.Context, _ *dbconn.ServerConn, _ *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	var rows [][]string
	for _, f := range listedPolicyFacets() {
		rows = append(rows, []string{f.DisplayName,
			yesNo(f.Supports(gosmo.PolicyOnSchedule)),
			yesNo(f.Supports(gosmo.PolicyOnChangeLogOnly)),
			yesNo(f.Supports(gosmo.PolicyOnChangePrevent)),
			strconv.Itoa(len(f.Properties)), policyFacetTargetsText(f)})
		*objs = append(*objs, nodeData{Type: NodePolicyFacet, Name: f.Name})
	}
	return []string{"Name", "On schedule", "On change: log", "On change: prevent", "Properties", "Applies to"}, rows, nil
}

// policyFacetDetail is one facet's description, then a row for each condition
// on it and each policy whose check condition is one of those. The dependents
// are not row objects: Delete belongs to the folders that list them.
func policyFacetDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	name := node.data.Name
	pm := sc.Server.Policies()
	conditions, err := pm.Conditions(ctx)
	if err != nil {
		return nil, nil, err
	}
	policies, err := pm.Policies(ctx)
	if err != nil {
		return nil, nil, err
	}
	pairs := []string{"Name", policyFacetName(name), "Internal name", name}
	if f, ok := gosmo.PolicyFacetInfoByName(name); ok {
		modes := []string{gosmo.PolicyOnDemand.String()}
		for _, m := range []gosmo.PolicyEvaluationMode{gosmo.PolicyOnSchedule, gosmo.PolicyOnChangeLogOnly, gosmo.PolicyOnChangePrevent} {
			if f.Supports(m) {
				modes = append(modes, m.String())
			}
		}
		pairs = append(pairs,
			"Description", flattenLogText(f.Description),
			"Evaluation modes", strings.Join(modes, ", "),
			"Applies to", policyFacetTargetsText(f),
			"Server restriction", yesNo(f.CanRestrictServer),
			"Properties", strconv.Itoa(len(f.Properties)))
	}
	dependents := len(pairs)
	for _, c := range conditions {
		if c.Facet == name {
			pairs = append(pairs, policyDependentCondition, c.Name)
		}
	}
	if len(pairs) == dependents {
		pairs = append(pairs, policyDependentCondition, "None")
	}
	dependents = len(pairs)
	for _, p := range policies {
		if p.Facet == name {
			pairs = append(pairs, policyDependentPolicy, disabledLabel(p.Name, p.IsEnabled))
		}
	}
	if len(pairs) == dependents {
		pairs = append(pairs, policyDependentPolicy, "None")
	}
	return propertyRows(pairs...)
}

const (
	policyDependentCondition = "Dependent condition"
	policyDependentPolicy    = "Dependent policy"
)

// policyFacetName is a facet's display name, or the internal one for a facet a
// newer server has and the catalogue does not.
func policyFacetName(name string) string {
	if f, ok := gosmo.PolicyFacetInfoByName(name); ok {
		return f.DisplayName
	}
	return name
}

// policyFacetTargetsText names the kinds of object a facet applies to.
func policyFacetTargetsText(f *gosmo.PolicyFacetInfo) string {
	objects := make([]string, 0, len(f.Targets))
	for _, t := range f.Targets {
		objects = append(objects, t.Object)
	}
	return strings.Join(objects, ", ")
}

// policyConditionText is a condition's expression on one line, for reading.
// One that does not parse shows as stored.
func policyConditionText(c *gosmo.PolicyCondition) string {
	e, err := c.ParseExpression()
	if err != nil {
		return flattenLogText(c.Expression)
	}
	return flattenLogText(e.Text())
}

// stalePolicyDetails drops the cached Details that name source, a policy or
// condition just changed: every facet's dependents and, for a condition, the
// Policies grids' Check condition column. source's own folder is reloaded by
// the write itself. Any other type is a no-op.
func (a *App) stalePolicyDetails(sc *dbconn.ServerConn, source nodeData) {
	if source.Type != NodePolicy && source.Type != NodePolicyCondition {
		return
	}
	a.detailBrowser.InvalidateWhere(a, func(n *explorerNode) bool {
		if resolveConn(n) != sc {
			return false
		}
		switch n.data.Type {
		case NodePolicyFacet:
			return true
		case NodePolicies, NodeSystemPolicies:
			return source.Type == NodePolicyCondition
		}
		return false
	})
}
