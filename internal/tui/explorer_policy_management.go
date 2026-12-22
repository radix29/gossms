package tui

import (
	"context"
	"fmt"
	"slices"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/controls"
)

// explorer_policy_management.go is Management ▸ Policy Management: the node
// itself, whose label says when it is off, its Policies, Conditions and Facets
// folders, and the leaves under them. What SSMS shows, and which login may do
// what, is in docs/policy-management.md. Delete, Rename and Script as come from
// objectOps and scriptables.
//
// Reading needs no right: the views are granted to public. The Facets folder
// reads gosmo's catalogue instead of the server's table, which even a policy
// administrator is refused (Msg 229).

// policyManagementRootLabel is the Policy Management node's base label, before
// policyManagementState's suffix.
const policyManagementRootLabel = "Policy Management"

// policyManagementNode builds Management's Policy Management node, its label
// carrying the state the way the Resource Governor node's does.
func policyManagementNode(l loaderCtx) *explorerNode {
	n := l.node(policyManagementRootLabel, NodePolicyManagement, "", "", "")
	policyManagementState(l.ctx, l.sc).applyTo(n)
	return n
}

// policyNodeState is what the Policy Management node shows: its label.
type policyNodeState struct{ label string }

func (st policyNodeState) applyTo(n *explorerNode) { n.label = st.label }

// policyManagementState is the Policy Management node's label: "(Disabled)"
// while the Enabled setting is off, when no policy is evaluated on change or on
// schedule. A failed read leaves the label bare rather than failing the
// Management folder.
func policyManagementState(ctx context.Context, sc *db.ServerConn) policyNodeState {
	if sc == nil || sc.Server == nil {
		return policyNodeState{policyManagementRootLabel}
	}
	cfg, err := sc.Server.Policies().Configuration(ctx)
	return policyNodeState{disabledLabel(policyManagementRootLabel, err != nil || cfg.Enabled)}
}

// refreshPolicyManagementLabel re-reads the Policy Management node's state in
// place, so its expanded subtree stays open; see refreshStateLabel.
func (a *App) refreshPolicyManagementLabel(sc *db.ServerConn) {
	refreshStateLabel(a, sc, NodePolicyManagement, "refreshing the Policy Management node", policyManagementState)
}

// isPolicyNode reports whether t is a Policy Management node type. Like the
// Agent's, these nodes carry no DBName but their right is an msdb role, so
// this tells primeDatabaseCapabilities to probe msdb.
func isPolicyNode(t NodeType) bool {
	return t >= NodePolicyManagement && t <= NodePolicyFacet
}

func loadPolicyManagementChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return []*explorerNode{
		l.node("Policies", NodePolicies, "", "", ""),
		l.node("Conditions", NodePolicyConditions, "", "", ""),
		l.node("Facets", NodePolicyFacets, "", "", ""),
	}, nil
}

// loadPoliciesChildren lists the System Policies folder and the user policies.
// The folder is always there, as in SSMS: setup installs policies in it.
func loadPoliciesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	policies, err := policiesOf(l, false)
	if err != nil {
		return nil, err
	}
	return withSystemFolder(l, node, "System Policies", NodeSystemPolicies, policies), nil
}

func loadSystemPoliciesChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return policiesOf(l, true)
}

// policiesOf lists the policies SQL Server installed, or the user's. The label
// says when one is disabled, as every policy evaluated on demand is.
func policiesOf(l loaderCtx, system bool) ([]*explorerNode, error) {
	policies, err := l.sc.Server.Policies().Policies(l.ctx)
	if err != nil {
		return nil, err
	}
	var out []*explorerNode
	for _, p := range policies {
		if p.IsSystem != system {
			continue
		}
		n := l.enabledNode(NodePolicy, "", p.Name, p.IsEnabled, p.CreateDate)
		n.data.IsSystem = p.IsSystem
		n.data.PolicyMode = p.EvaluationMode
		out = append(out, n)
	}
	return out, nil
}

// loadPolicyConditionsChildren lists the System Conditions folder and the user
// conditions.
func loadPolicyConditionsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	conditions, err := policyConditionsOf(l, false)
	if err != nil {
		return nil, err
	}
	return withSystemFolder(l, node, "System Conditions", NodeSystemPolicyConditions, conditions), nil
}

func loadSystemPolicyConditionsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	return policyConditionsOf(l, true)
}

// policyConditionsOf lists the conditions SQL Server installed, or the user's.
func policyConditionsOf(l loaderCtx, system bool) ([]*explorerNode, error) {
	conditions, err := l.sc.Server.Policies().Conditions(l.ctx)
	if err != nil {
		return nil, err
	}
	var out []*explorerNode
	for _, c := range conditions {
		if c.IsSystem != system {
			continue
		}
		n := l.node(c.Name, NodePolicyCondition, "", c.Name, "")
		n.data.IsSystem = c.IsSystem
		n.data.CreateDate = c.CreateDate
		out = append(out, n)
	}
	return out, nil
}

// loadPolicyFacetsChildren lists the facets by display name; Name is the
// internal one conditions carry.
func loadPolicyFacetsChildren(l loaderCtx, node *explorerNode) ([]*explorerNode, error) {
	var out []*explorerNode
	for _, f := range listedPolicyFacets() {
		out = append(out, l.node(f.DisplayName, NodePolicyFacet, "", f.Name, ""))
	}
	return out, nil
}

// listedPolicyFacets is the facets SSMS lists. The four the server knows and
// Microsoft's library does not have no properties, so nothing can be tested on
// them.
func listedPolicyFacets() []*gosmo.PolicyFacetInfo {
	return slices.DeleteFunc(gosmo.PolicyFacetCatalog(), func(f *gosmo.PolicyFacetInfo) bool {
		return len(f.Properties) == 0
	})
}

// newPolicyItem is New Policy, on the Policies folder and, as in SSMS, on a user
// policy and on a facet, whose internal name it passes on.
func newPolicyItem(a *App, sc *db.ServerConn, facet string) controls.MenuItem {
	return gate.Item(controls.MenuItem{Label: "New Policy...", Action: func() { a.showNewPolicyDialog(sc, facet) }},
		sc, "", gate.PolicyWriteRights()...)
}

func policiesMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh, newPolicyItem(a, sc, ""))
}

// policyMenuItems is a policy's context menu, looked up through nodeMenus
// (explorer_loaders.go). A system policy offers no Enable or Disable, as in
// SSMS: only SSMS protects one, the server does not. Properties is not gated:
// its pages come up read-only.
func policyMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	show := func() { a.showPolicyPropertiesFor(sc, node.data.Name) }
	if node.data.IsSystem {
		return propertiesOnlyMenu(newQuery, refresh, show)
	}
	label := "Enable"
	if node.data.IsEnabled {
		label = "Disable"
	}
	toggle := gate.Item(controls.MenuItem{Label: label, Action: func() { a.togglePolicy(sc, node) }},
		sc, "", gate.PolicyWriteRights()...)
	// The server refuses to enable a policy evaluated on demand, whoever asks,
	// so this note replaces the permission one.
	if !node.data.IsEnabled && node.data.PolicyMode == gosmo.PolicyOnDemand {
		toggle.Enabled = func() bool { return false }
		toggle.Note = "on demand"
		toggle.NoteWhen = func() bool { return true }
	}
	return []controls.MenuItem{newQuery, {Divider: true}, newPolicyItem(a, sc, ""), {Divider: true}, toggle, {Divider: true}, refresh,
		{Label: "Properties...", Action: show}}
}

// newPolicyConditionItem is New Condition, on the Conditions folder and, as in
// SSMS, on a user condition and on a facet, whose internal name it passes on.
func newPolicyConditionItem(a *App, sc *db.ServerConn, facet string) controls.MenuItem {
	return gate.Item(controls.MenuItem{Label: "New Condition...", Action: func() { a.showNewPolicyConditionDialog(sc, facet) }},
		sc, "", gate.PolicyWriteRights()...)
}

func policyConditionsMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	return folderMenu(newQuery, refresh, newPolicyConditionItem(a, sc, ""))
}

// policyConditionMenuItems is a condition's menu. Properties is not gated: its
// pages come up read-only without the right, and for a system condition.
func policyConditionMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	show := func() { a.showPolicyConditionPropertiesFor(sc, node.data.Name) }
	if node.data.IsSystem {
		return propertiesOnlyMenu(newQuery, refresh, show)
	}
	return toggleMenu(newQuery, refresh, newPolicyConditionItem(a, sc, ""), show)
}

// policyFacetMenuItems is a facet's menu. Properties is not gated: it only
// reads.
func policyFacetMenuItems(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem {
	facet := node.data.Name
	return append(folderMenu(newQuery, refresh, newPolicyItem(a, sc, facet), newPolicyConditionItem(a, sc, facet)),
		controls.MenuItem{Label: "Properties...", Action: func() { a.showPolicyFacetPropertiesFor(sc, facet) }})
}

// togglePolicy enables or disables a policy. Disabling (confirmed) stops its
// evaluation and clears its health state. State is in the label (policiesOf),
// so the parent is refreshed.
func (a *App) togglePolicy(sc *db.ServerConn, node *explorerNode) {
	name := node.data.Name
	a.toggleEnabledState(sc, node, "policy", name,
		"Disable Policy",
		fmt.Sprintf("Disable %s? It stops being evaluated, and its health state is cleared.", name),
		func(ctx context.Context, name string, on bool) error {
			return sc.Server.Policies().PolicyRef(name).SetEnabled(ctx, on)
		})
}
