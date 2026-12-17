package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/tuikit/core"
)

func TestFolderDetailsNativeTabsHostSharedBrowser(t *testing.T) {
	for _, typ := range []NodeType{NodeTable, NodeSchema} {
		t.Run(nodeDisplayType(nodeData{Type: typ}), func(t *testing.T) {
			responses := tablePaneResponses()
			if typ == NodeSchema {
				responses = schemaDetailResponses()
			}
			sc, _ := newGConn(t, responses...)
			a := newTestApp()
			a.connections = append(a.connections, sc)
			browser := a.newDetailBrowser()
			defer browser.Close()
			browser.SetBounds(3, 2, 100, 35)
			browser.SetActive(true)
			node := tablePaneNode(nodeData{conn: sc})
			if typ == NodeSchema {
				node = &explorerNode{label: "sales", data: nodeData{
					Type: NodeSchema, DBName: "appdb", Schema: "sales", Name: "sales", conn: sc,
				}}
			}
			browser.ShowNodeDetails(a, node)
			drainUntil(t, a, func() bool {
				return browser.objectPane != nil && browser.run.Idle() && browser.objectPane.child.run.Idle()
			}, "populated folder Details")
			p := browser.objectPane
			if p.tabs == nil {
				t.Fatal("folder Details still uses the side selector instead of native tabs")
			}
			if r := browser.grid.Bounds(); r.W != 0 || r.H != 0 || browser.grid.Focused() {
				t.Fatalf("retired selector is still visible or focused: %+v", r)
			}
			if p.propsRect != p.split.FirstRect() || p.propsRect.W != browser.bodyRect().W {
				t.Fatalf("Properties does not span the upper region: %+v", p.propsRect)
			}
			if p.tabs.ActiveContent() != p.child || p.child.Bounds() != p.tabs.Rects().Content {
				t.Fatal("native tabs do not place the actual persistent browser")
			}
			if len(p.child.base.rows) == 0 || p.focusGroup.Selected() != objectSummary {
				t.Fatal("fixture did not populate both regions with initial summary focus")
			}
			screen := core.NewBuffer(110, 40)
			browser.Draw(screen)
			r := p.tabs.Rects().Tabs
			if !strings.Contains(screen.Row(r.Y), p.tabs.Labels[0]) {
				t.Fatal("native strip was not drawn below Properties")
			}
			want := browser.rowObjs[1].key()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			drainUntil(t, a, func() bool { return p.child.run.Idle() }, "second folder tab")
			if p.tabs.ActiveIndex() != 1 || p.child.currentNode.data.key() != want || p.focusGroup.Selected() != objectSummary {
				t.Fatal("paging did not bind the typed folder while preserving summary focus")
			}
			child, folder := p.child, p.child.currentNode
			browser.Draw(screen)
			line := screen.Row(r.Y)
			pos := strings.Index(line, p.tabs.Labels[1])
			if pos < 0 {
				t.Fatal("active native tab is not visible")
			}
			x := core.DisplayWidth(line[:pos])
			browser.HandleMouse(tcell.NewEventMouse(x, r.Y, tcell.Button1, 0))
			browser.HandleMouse(tcell.NewEventMouse(-1, -1, tcell.ButtonNone, 0))
			if p.focusGroup.Selected() != objectChild || !child.active || p.summary.Focused() || p.tabs.ActiveIndex() != 1 {
				t.Fatal("active strip click did not focus the hosted browser exclusively")
			}
			rows, objs := slices.Clone(browser.base.rows), slices.Clone(browser.rowObjs)
			rows[0], rows[1] = rows[1], rows[0]
			objs[0], objs[1] = objs[1], objs[0]
			browser.showRows(browser.base.cols, rows, objs)
			if p.tabs.ActiveIndex() != 0 || p.child != child || child.currentNode != folder ||
				child.currentNode.data.key() != want || !child.active {
				t.Fatal("folder refresh lost typed selection, persistent child or focus")
			}
			browser.SetBounds(3, 2, 8, 6)
			browser.SetBounds(3, 2, 100, 35)
			if p.tabs.ActiveIndex() != 0 || p.child != child || child.currentNode != folder ||
				p.propsRect.W != browser.bodyRect().W || p.child.Bounds() != p.tabs.Rects().Content {
				t.Fatal("tiny resize changed folder identity or shared composition")
			}
			cols, rows, objs := browser.base.cols, browser.base.rows, browser.rowObjs
			browser.resetForNewNode()
			browser.HandleKey(tcell.NewEventKey(tcell.KeyPgDn, "", tcell.ModCtrl))
			if p.tabs.ActiveIndex() != 1 || child.currentNode != folder {
				t.Fatal("paging an uninstalled refresh target started a speculative load")
			}
			browser.showRows(cols, rows, objs)
			drainUntil(t, a, child.run.Idle, "accepted refresh selection")
			if p.tabs.ActiveIndex() != 1 || child.currentNode.data.key() != objs[1].key() {
				t.Fatal("accepted refresh reset the native selection made while loading")
			}
		})
	}
}
