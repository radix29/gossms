package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

func TestExplorerEmojiIconPresentation(t *testing.T) {
	a := newTestApp()
	for _, style := range config.AllIconStyles() {
		a.cfg.IconStyle = style
		for typ := range nodeKinds {
			for _, enabled := range []bool{false, true} {
				for _, expanded := range []bool{false, true} {
					n := &explorerNode{label: "node", Expanded: expanded,
						data: nodeData{Type: NodeType(typ), IsEnabled: enabled}}
					row := a.explorer.row(n, 0)
					want := ""
					if style == config.IconStyleEmoji && row.Icon != 0 &&
						core.RuneWidth(row.Icon) == 1 && !strings.ContainsRune("▤ƒ🖧•", row.Icon) {
						want = string(row.Icon) + "\uFE0F"
					}
					if row.IconText != want {
						t.Errorf("%s, style %v, enabled %v, expanded %v: icon text %q, want %q",
							nodeKinds[typ].name, style, enabled, expanded, row.IconText, want)
					}
					if want != "" && core.DisplayWidth(row.IconText) != 2 {
						t.Errorf("%s: emoji icon does not occupy two columns", nodeKinds[typ].name)
					}
				}
			}
		}
	}
}

func TestDatabaseIconsDistinguishFabricWarehouse(t *testing.T) {
	sqlServer, _ := newGConn(t)
	azure, _ := newGConnOnAzure(t, int(gosmo.EngineAzureSQLDatabase))
	managedInstance, _ := newGConnOnAzure(t, int(gosmo.EngineAzureManagedInst))
	fabricSQL, _ := newGConnOnAzure(t, int(gosmo.EngineFabricSQLDatabase))
	for _, tt := range []struct {
		name string
		conn *db.ServerConn
		want rune
	}{
		{"unknown", nil, '⛁'},
		{"unconnected", &db.ServerConn{}, '⛁'},
		{"SQL Server", sqlServer, '⛁'},
		{"Azure SQL", azure, '⛁'},
		{"Managed Instance", managedInstance, '⛁'},
		{"Fabric SQL database", fabricSQL, '⛁'},
		{"Fabric Warehouse", fabricConn(t), '⌂'},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := newTestApp()
			for _, style := range config.AllIconStyles() {
				a.cfg.IconStyle = style
				for _, offline := range []bool{false, true} {
					n := &explorerNode{data: nodeData{Type: NodeDatabase, conn: tt.conn, IsOffline: offline}}
					want := tt.want
					if style == config.IconStyleEmoji {
						want = '🛢'
						if tt.name == "Fabric Warehouse" {
							want = '🏦'
						}
					} else if style == config.IconStyleNone {
						want = 0
					}
					row := a.explorer.row(n, 1)
					if row.Icon != want || row.Dim != offline {
						t.Errorf("style %v, offline %v: icon %q, dim %v; want %q, %v",
							style, offline, row.Icon, row.Dim, want, offline)
					}
				}
			}
		})
	}
	if got := nodeIcon(nodeData{Type: NodeAvailabilityDatabase}, config.IconStyleSymbols, false); got != '⛁' {
		t.Errorf("availability database icon = %q, want ⛁", got)
	}
}

func TestFabricMasterKeepsOrdinaryDatabaseIcon(t *testing.T) {
	for _, name := range []string{"master", "MASTER"} {
		qp := newTestQueryPanelWithInventory(t, name, testCustomersOrders())
		qp.conn.Server = fabricConn(t).Server
		for _, style := range config.AllIconStyles() {
			qp.app.cfg.IconStyle = style
			want := '⛁'
			if style == config.IconStyleEmoji {
				want = '🛢'
			} else if style == config.IconStyleNone {
				want = 0
			}
			node := &explorerNode{data: nodeData{Type: NodeDatabase, DBName: name, conn: qp.conn}}
			if got := qp.app.explorer.row(node, 1).Icon; got != want {
				t.Errorf("%s, style %v: Explorer icon = %q, want %q", name, style, got, want)
			}
			items := qp.databaseItems(strings.ToLower(name))
			if len(items) != 1 || items[0].Icon != want {
				t.Errorf("%s, style %v: completions = %v, want one with icon %q", name, style, items, want)
			}
		}
	}
}

func TestDatabaseCompletionIconsDistinguishFabricWarehouse(t *testing.T) {
	for _, fabric := range []bool{false, true} {
		qp := newTestQueryPanelWithInventory(t, "testdb", testCustomersOrders())
		qp.app.cfg.IconStyle = config.IconStyleSymbols
		want := '⛁'
		if fabric {
			qp.conn.Server = fabricConn(t).Server
			want = '⌂'
		}
		items := qp.databaseItems("test")
		if len(items) != 1 || items[0].Icon != want {
			t.Errorf("Fabric %v: database completions %v, want one with icon %q", fabric, items, want)
		}
		linked := qp.linkedDatabaseItems(&linkedServer{name: "remote", databases: map[string]string{"linkeddb": "linkeddb"}}, "")
		if len(linked) != 1 || linked[0].Icon != '⛁' {
			t.Errorf("Fabric %v: linked database completions %v, want the ordinary database icon", fabric, linked)
		}
	}
}

func TestFunctionIconsDistinguishFunctionTypes(t *testing.T) {
	for _, style := range []config.IconStyle{config.IconStyleSymbols, config.IconStylePortable, config.IconStyleEmoji, config.IconStyleNone} {
		for _, kind := range []gosmo.FunctionType{
			"", gosmo.FunctionTypeScalar, gosmo.FunctionTypeCLRScalar,
			gosmo.FunctionTypeInlineTable, gosmo.FunctionTypeTable, gosmo.FunctionTypeCLRTable,
			gosmo.FunctionTypeExternal,
		} {
			want := 'ƒ'
			if style == config.IconStyleNone {
				want = 0
			} else if style == config.IconStyleEmoji && kind == gosmo.FunctionTypeExternal {
				want = '🐍'
			} else if style != config.IconStyleEmoji {
				switch kind {
				case gosmo.FunctionTypeExternal:
					want = 'λ'
				case gosmo.FunctionTypeInlineTable, gosmo.FunctionTypeTable, gosmo.FunctionTypeCLRTable:
					want = 'F'
				}
			}
			if got := nodeIcon(nodeData{Type: NodeFunction, FuncType: kind}, style, false); got != want {
				t.Errorf("function %s, style %v: got %q, want %q", kind, style, got, want)
			}
		}
	}
}

// TestAgentJobsIconIsNotFolder checks NodeAgentJobs ("SQL Server
// Agent") gets its own distinct glyph rather than the generic folder icon
// every other container node type falls back to.
func TestAgentJobsIconIsNotFolder(t *testing.T) {
	for _, style := range []config.IconStyle{config.IconStyleEmoji, config.IconStyleSymbols, config.IconStylePortable} {
		d := nodeData{Type: NodeAgentJobs}
		want := '◷'
		if style == config.IconStyleEmoji {
			want = '⏱'
		}
		for _, expanded := range []bool{false, true} {
			if got := nodeIcon(d, style, expanded); got != want {
				t.Errorf("nodeIcon(NodeAgentJobs, %v, %v) = %q, want %q", style, expanded, got, want)
			}
		}
	}
	if got := nodeIcon(nodeData{Type: NodeAgentJobs}, config.IconStyleNone, false); got != 0 {
		t.Errorf("nodeIcon(NodeAgentJobs, IconStyleNone, false) = %q, want 0 (no icon)", got)
	}
}

func TestExplorerSymbolRowsPreserveStyleOverrides(t *testing.T) {
	a := newTestApp()
	for _, tt := range []struct {
		data   nodeData
		symbol rune
		emoji  rune
	}{
		{nodeData{Type: NodeStoredProcedure}, '≣', '⚙'},
		{nodeData{Type: NodeTrigger}, '↯', '⚡'},
		{nodeData{Type: NodeDatabaseTrigger}, '↯', '⚡'},
		{nodeData{Type: NodeServerTrigger}, '↯', '⚡'},
		{nodeData{Type: NodeDatabaseMail}, '✉', '📮'},
		{nodeData{Type: NodeExternalFileFormat}, '▧', '📃'},
		{nodeData{Type: NodeForeignKey}, '⊶', '🔗'},
		{nodeData{Type: NodeDatabaseSnapshot}, '⧉', '📸'},
		{nodeData{Type: NodeColumn}, '◆', '🏷'},
		{nodeData{Type: NodeViewColumn}, '◆', '🏷'},
		{nodeData{Type: NodeColumn, IsPrimaryKey: true}, '⚿', '🗝'},
		{nodeData{Type: NodeIndex}, '⋔', '📇'},
		{nodeData{Type: NodeAgentOperator}, '☏', '📞'},
		{nodeData{Type: NodeServer}, '▤', '🖥'},
		{nodeData{Type: NodeDatabase}, '⛁', '🛢'},
		{nodeData{Type: NodeBrokerQueue}, '⊐', '📥'},
		{nodeData{Type: NodeResourceGovernor}, '⚖', '🚦'},
	} {
		t.Run(nodeTypeName(tt.data.Type), func(t *testing.T) {
			for _, style := range config.AllIconStyles() {
				a.cfg.IconStyle = style
				want := tt.symbol
				switch style {
				case config.IconStyleNone:
					want = 0
				case config.IconStyleEmoji:
					want = tt.emoji
				case config.IconStylePortable:
					if (tt.data.Type == NodeColumn && !tt.data.IsPrimaryKey) || tt.data.Type == NodeViewColumn {
						want = '•'
					}
				}
				row := a.explorer.row(&explorerNode{label: "object", data: tt.data}, 1)
				if row.Icon != want {
					t.Errorf("style %v: row icon %q, want %q", style, row.Icon, want)
				}
				if style == config.IconStyleSymbols || style == config.IconStylePortable {
					if row.IconText != "" || core.RuneWidth(row.Icon) != 1 {
						t.Errorf("style %v: non-text or non-single-column icon: %q, %q",
							style, row.Icon, row.IconText)
					}
				}
			}
		})
	}
}

// TestGroupedFolderTypes pins the families Group by Schema regroups: the
// schema-scoped folders whose listings carry a schema, with System Data Types
// and the other families left flat. Every NodeType is checked, so a type added
// to the set by accident fails here too.
func TestGroupedFolderTypes(t *testing.T) {
	want := map[NodeType]bool{
		NodeTables:                true,
		NodeSystemTables:          true,
		NodeFileTables:            true,
		NodeExternalTables:        true,
		NodeGraphTables:           true,
		NodeViews:                 true,
		NodeSystemViews:           true,
		NodeSynonyms:              true,
		NodeStoredProcedures:      true,
		NodeSystemProcedures:      true,
		NodeFunctions:             true,
		NodeSystemFunctions:       true,
		NodeExternalFunctions:     true,
		NodeSequences:             true,
		NodeUserDefinedDataTypes:  true,
		NodeUserDefinedTableTypes: true,
		NodeUserDefinedTypes:      true,
		NodeXMLSchemaCollections:  true,
	}
	for nt := range nodeTypeCount {
		if got := groupedFolderTypes[nt]; got != want[nt] {
			t.Errorf("groupedFolderTypes[%s] = %v, want %v", nodeTypeName(nt), got, want[nt])
		}
		if groupedFolderTypes[nt] && !isContainerNode(nt) {
			t.Errorf("%s is grouped but is not a folder", nodeTypeName(nt))
		}
	}
}

// TestSchemaGroupNode checks a NodeSchemaGroup is a folder drawn with the
// schema glyph, open or closed, and offers New Query and Refresh only.
func TestSchemaGroupNode(t *testing.T) {
	if !isContainerNode(NodeSchemaGroup) {
		t.Error("NodeSchemaGroup is not a folder")
	}
	if _, ok := childLoaders[NodeSchemaGroup]; ok {
		t.Error("NodeSchemaGroup has a childLoaders entry; its children come from regrouping")
	}
	for _, style := range []config.IconStyle{config.IconStyleEmoji, config.IconStyleSymbols, config.IconStylePortable} {
		want := objectIcon(NodeSchema, style)
		for _, expanded := range []bool{false, true} {
			if got := nodeIcon(nodeData{Type: NodeSchemaGroup}, style, expanded); got != want {
				t.Errorf("nodeIcon(NodeSchemaGroup, %v, %v) = %q, want the schema glyph %q", style, expanded, got, want)
			}
		}
	}

	sc, _ := newGConn(t)
	a := newTestApp()
	folder := &explorerNode{label: "Tables", data: nodeData{Type: NodeTables, conn: sc, DBName: "db1"}}
	group := &explorerNode{label: "dbo", explorerItem: explorerItem{Parent: folder, Loaded: true}, data: nodeData{
		Type: NodeSchemaGroup, DBName: "db1", Schema: "dbo", GroupOf: NodeTables,
	}}
	folder.Children = []*explorerNode{group}
	folder.Loaded = true
	var labels []string
	var refresh func()
	for _, it := range a.nodeMenuItems(group) {
		if !it.Divider {
			labels = append(labels, it.Label)
		}
		if it.Label == refreshMenuLabel {
			refresh = it.Action
		}
	}
	if want := []string{"New Query", refreshMenuLabel}; !slices.Equal(labels, want) {
		t.Fatalf("NodeSchemaGroup menu = %v, want %v", labels, want)
	}
	// Refresh reloads the folder: the group has no loader, so reloading the
	// group itself would leave it empty.
	refresh()
	if folder.Loaded || !group.Retired() {
		t.Errorf("Refresh on a schema group: folder Loaded = %v, group retired = %v; want the folder reloaded",
			folder.Loaded, group.Retired())
	}
}
