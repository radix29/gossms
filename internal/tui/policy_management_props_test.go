package tui

import (
	"database/sql/driver"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
)

func policySettingsRow(job string) fakeResponse {
	return fakeResponse{match: policyConfigRead, cols: 4, rows: [][]driver.Value{{true, int64(30), false, job}}}
}

func TestPolicyManagementProperties(t *testing.T) {
	sc, inst := newGConn(t, policySettingsRow("11111111-1111-1111-1111-111111111111"))
	f, apply := loadPageG(t, policyManagementPropPages(sc)[0], inst)
	if got := applied(t, apply, inst); f.Dirty() || strings.Contains(got, "sp_syspolicy_configure") {
		t.Errorf("unedited: dirty %v, sent %q", f.Dirty(), got)
	}
	editText(t, f, "Keep history for", "7")
	got := applied(t, apply, inst)
	if !strings.Contains(got, "@name = N'HistoryRetentionInDays', @value = 7") ||
		strings.Contains(got, "N'Enabled'") || strings.Contains(got, "N'LogOnSuccess'") {
		t.Errorf("only the retention was edited, sent %q", got)
	}
}

func TestPolicyManagementNodeMenu(t *testing.T) {
	a := newTestApp()
	node := func(sc *db.ServerConn, enabled bool) *explorerNode {
		n := policyLeaf(sc, NodePolicyManagement, "", false)
		n.data.IsEnabled = enabled
		return n
	}
	sc, inst := newGConn(t, policyConfig(false))
	labels := labelsOf(a.contextMenuItemsForNode(node(sc, true)))
	for _, want := range []string{"Disable", "View History", "Refresh", "Properties..."} {
		if !slices.Contains(labels, want) {
			t.Errorf("no %s in %q", want, labels)
		}
	}
	denied := deniedEverythingConn(t)
	if itemEnabled(itemNamed(t, node(denied, true), "Disable")) || !itemEnabled(itemNamed(t, node(denied, true), "View History")) {
		t.Error("a login without rights: Disable must be withheld, View History offered")
	}
	express := newGConnEdition(t, 4, "17.0.1000.1")
	if itemEnabled(itemNamed(t, node(express, false), "Enable")) {
		t.Error("Enable is offered on Express")
	}

	a.togglePolicyManagement(sc, node(sc, true))
	answerConfirm(t, a, false)
	waitAndDrain(t, a)
	if got := strings.Join(inst.Statements(), "\n"); !strings.Contains(got, "@name = N'Enabled', @value = 0") {
		t.Errorf("disabling sent %q", got)
	}
}

func TestPolicyMenusOfferEvaluateAndHistory(t *testing.T) {
	sc, _ := newGConn(t)
	for _, n := range []*explorerNode{policyLeaf(sc, NodePolicies, "", false), policyLeaf(sc, NodePolicy, "p", false), policyLeaf(sc, NodePolicy, "p", true)} {
		for _, label := range []string{"Evaluate", "View History"} {
			if !itemEnabled(itemNamed(t, n, label)) {
				t.Errorf("%s: %s is withheld", nodeTypeName(n.data.Type), label)
			}
		}
	}
}
