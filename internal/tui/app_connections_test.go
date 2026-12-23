package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/dialogs"
	"github.com/radix29/tuikit/layout"
)

func TestQueryDialPanicRepairsOnlyCurrentAttempt(t *testing.T) {
	for _, outcome := range []string{"current", "superseded", "closed"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := newTestApp()
				qp := NewQueryPanel(a, "Script")
				a.panels.AddPanel(qp)
				defer qp.Close()
				qp.database, qp.profile = "previous-db", "previous-profile"
				previous := &db.ServerConn{Opts: config.Connection{Server: "previous-server"}}
				qp.conn = previous
				doneCalls, connectedCalls := 0, 0
				var attemptCtx context.Context
				a.dialQueryPanelUsing(t.Context(), qp,
					config.Connection{Server: "panicking-dial", Database: "attempt-db"}, "", nil,
					func(err error) bool {
						doneCalls++
						if err == nil {
							t.Error("panic completed without an error")
						}
						return true
					}, func() { connectedCalls++ },
					func(ctx context.Context, _ config.Connection, _ db.Role) (*db.ServerConn, error) {
						attemptCtx = ctx
						panic("query-dial-panic")
					})
				synctest.Wait()
				var newerCtx context.Context
				var newerSeq int
				switch outcome {
				case "superseded":
					newerCtx, newerSeq = qp.connectRun.Begin(t.Context())
					qp.connectingTo, qp.connectingDB = "newer-dial", "newer-db"
				case "closed":
					qp.Close()
				}
				a.drainPending()
				if !strings.Contains(a.statusText, "query-dial-panic") {
					t.Fatal("panic was not reported globally")
				}
				if connectedCalls != 0 || qp.conn != previous || qp.session != nil ||
					qp.database != "previous-db" || qp.profile != "previous-profile" {
					t.Fatal("panic changed the previous connection identity or attached resources")
				}
				if outcome == "superseded" {
					if doneCalls != 0 || newerCtx.Err() != nil ||
						qp.connectingTo != "newer-dial" || qp.connectingDB != "newer-db" {
						t.Fatal("obsolete panic repaired the newer attempt")
					}
					if !qp.connectRun.Done(newerSeq) {
						t.Fatal("obsolete panic consumed the newer token")
					}
					return
				}
				wantDone := 0
				if outcome == "current" {
					wantDone = 1
				}
				if doneCalls != wantDone || attemptCtx.Err() == nil ||
					qp.connectingTo != "" || qp.connectingDB != "" {
					t.Fatalf("panic left its connection attempt latched: done=%d, ctx=%v, target=%q, db=%q",
						doneCalls, attemptCtx.Err(), qp.connectingTo, qp.connectingDB)
				}
				if outcome == "current" {
					retried := false
					a.dialQueryPanelUsing(t.Context(), qp, config.Connection{Server: "retry"}, "", nil,
						func(err error) bool {
							retried = err != nil
							return true
						}, nil,
						func(context.Context, config.Connection, db.Role) (*db.ServerConn, error) {
							return nil, errors.New("retry failed normally")
						})
					synctest.Wait()
					a.drainPending()
					if !retried || qp.connectingTo != "" {
						t.Fatal("next connection attempt did not complete normally")
					}
					if !previous.IsOpen() || qp.conn != previous || qp.database != "previous-db" {
						t.Fatal("failed retry discarded the previous connection")
					}
				}
			})
		})
	}
}

func TestReviewClosedQueryDropsPendingConnectDelivery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Script")
		a.panels.AddPanel(qp)
		a.dialQueryPanel(context.Background(), qp, config.Connection{
			Server: "invalid-auth.no-network", AuthMethod: -1,
		}, "", nil, nil, nil)
		synctest.Wait()
		qp.Close()
		a.setStatus("Script closed")
		a.drainPending()
		if a.statusText != "Script closed" || qp.connectingTo != "" {
			t.Fatal("closed Script target accepted its pending connection completion")
		}
	})
}

func TestReviewSuccessfulQueryDialClosesObsoleteResources(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "closed"}[closed], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				state := fakeResponse{match: "@@TRANCOUNT", cols: 3,
					rows: [][]driver.Value{{int64(61), "master", int64(0)}}}
				sc, inst := newGConn(t, state)
				defer sc.Close()
				pool := sc.Server.DB()
				a := newTestApp()
				qp := NewQueryPanel(a, "Script")
				a.panels.AddPanel(qp)
				defer func() {
					qp.Close()
					a.drainPending()
					synctest.Wait()
				}()
				doneCalls, connectedCalls := 0, 0
				opts := config.Connection{Server: "scripted-query"}
				a.dialQueryPanelUsing(t.Context(), qp, opts, "", nil, func(err error) bool {
					doneCalls++
					if err != nil {
						t.Errorf("successful dial delivered an error: %v", err)
					}
					return true
				}, func() { connectedCalls++ },
					func(ctx context.Context, got config.Connection, role db.Role) (*db.ServerConn, error) {
						if got.Server != opts.Server || role != db.RoleQuery || ctx.Err() != nil {
							t.Error("query dial lost its options, role or live context")
						}
						return sc, nil
					})
				synctest.Wait()
				if len(inst.Reads("@@TRANCOUNT")) != 1 || pool.Stats().InUse != 1 {
					t.Fatalf("dial did not successfully open and lease a query session: pool=%+v, queries=%v",
						pool.Stats(), inst.Queries())
				}
				inst.Rescript([]fakeResponse{state, {match: ""}})
				if closed {
					qp.Close()
					a.setStatus("Script closed")
				}
				a.drainPending()
				synctest.Wait()
				a.drainPending()
				if closed {
					if sc.IsOpen() || pool.Stats().OpenConnections != 0 || pool.Stats().InUse != 0 {
						t.Fatalf("obsolete delivery leaked its connection or session: open=%v, pool=%+v",
							sc.IsOpen(), pool.Stats())
					}
					if qp.conn != nil || qp.session != nil || doneCalls != 0 || connectedCalls != 0 ||
						a.statusText != "Script closed" {
						t.Fatal("obsolete success attached resources or ran a completion callback")
					}
				} else if qp.conn != sc || qp.session == nil || qp.session.Lost() ||
					qp.session.SPID() != 61 || qp.database != "master" || !sc.IsOpen() ||
					doneCalls != 1 || connectedCalls != 1 || pool.Stats().InUse != 1 {
					t.Fatal("current success did not retain its live session and connection")
				}
			})
		})
	}
}

func TestReviewClosedEntraQueryRejectsPhaseStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := newTestApp()
		qp := NewQueryPanel(a, "Script")
		index := a.panels.AddPanel(qp)
		d := a.connectDialog()
		opts := config.Connection{
			Server: "invalid-auth.no-network", AuthMethod: config.AuthEntraDeviceCode,
			ExtraProperties: "missing-equals",
		}
		d.PreFill(&opts)
		d.ShowForQueryPanel(qp, nil)
		d.ButtonGroup().RunFocused()
		d.HandleKey(tcell.NewEventKey(tcell.KeyEscape, "", 0))
		a.requestClosePanel(index)
		if d.Visible() || a.panelHosted(qp) {
			t.Fatal("Connect cancellation or Query close did not finish")
		}
		a.setStatus("Script closed")
		synctest.Wait()
		a.drainPending()
		if a.statusText != "Script closed" {
			t.Fatalf("abandoned sign-in replaced current status: %s", a.statusText)
		}
	})
}

func TestReviewSignInPhaseRequiresLiveContext(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "canceled"}[canceled], func(t *testing.T) {
			a := newTestApp()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			err := a.signInPhase(ctx, config.Connection{
				Server: "invalid-auth.no-network", AuthMethod: config.AuthEntraDeviceCode,
				ExtraProperties: "missing-equals",
			}, func(string) { calls++ })
			if err == nil {
				t.Fatal("malformed options did not terminate sign-in locally")
			}
			if canceled {
				cancel()
			}
			a.setStatus("Current work")
			a.drainPending()
			if canceled {
				if calls != 0 || a.statusText != "Current work" {
					t.Fatal("canceled phase still updated global status or its callback")
				}
			} else if calls != 1 || !strings.HasPrefix(a.statusText, "Signing in to Microsoft Entra") {
				t.Fatal("live phase notification was lost")
			}
		})
	}
}

// newTestApp builds an App for connection lifecycle tests, with no screen or
// event loop.
func newTestApp() *App {
	a := &App{cfg: &config.Config{}}
	a.wireTasks()
	a.explorer = NewObjectExplorer(a)
	a.panels = layout.NewPanelManager()
	a.panels.SetFramed(true)
	installDialog(a, dialogs.NewConfirmDialog())
	installDialog(a, dialogs.NewTypedConfirmDialog())
	// handleKey and handleMouse query it, as App.buildUI guarantees it exists.
	installDialog(a, newAppKeyDiagDialog(a))
	installDialog(a, dialogs.NewPromptDialog())
	// Every confirmed write uses it (runWithProgress).
	installDialog(a, dialogs.NewProgressDialog())
	// As App.buildUI does; a nil one crashes instead of failing the assertion.
	a.contextMenu = new(controls.ContextMenu{})
	// An Execute with no connection opens it (QueryPanel.runRefused).
	installDialog(a, NewConnectDialog(a))
	// The Connect dialog's Profile... button opens it.
	installDialog(a, NewProfileDialog())
	return a
}

// addTestConn registers a fake connection (nil gosmo.Server; Close is nil-safe)
// as connectServer does: append + AddRoot.
func addTestConn(a *App, server string) *db.ServerConn {
	return addTestConnOf(a, &db.ServerConn{Opts: config.Connection{Server: server}})
}

// addTestFabricConn is addTestConn for a Fabric Warehouse (fabricConn).
func addTestFabricConn(t *testing.T, a *App, server string) *db.ServerConn {
	t.Helper()
	sc := fabricConn(t)
	sc.Opts = config.Connection{Server: server}
	return addTestConnOf(a, sc)
}

func addTestConnOf(a *App, sc *db.ServerConn) *db.ServerConn {
	server := sc.Opts.Server
	a.connections = append(a.connections, sc)
	a.explorer.AddRoot(server, sc)
	return sc
}

// AddRoot must select the new node: Object Explorer Details is driven by
// TreeView's OnSelect (see onNodeSelected).
func TestAddRootSelectsNewNode(t *testing.T) {
	a := newTestApp()
	sc1 := addTestConn(a, "server-one")
	if got := a.explorer.Selected(); got == nil || got.data.conn != sc1 {
		t.Fatalf("Selected() after first AddRoot = %+v, want the new root (sc1)", got)
	}

	sc2 := addTestConn(a, "server-two")
	if got := a.explorer.Selected(); got == nil || got.data.conn != sc2 {
		t.Fatalf("Selected() after second AddRoot = %+v, want the newest root (sc2), not the first", got)
	}
}

func TestExplorerRootShowsSavedProfile(t *testing.T) {
	saved := config.Connection{Server: "long-server.example.com", Database: "app", User: "sa"}
	for _, tc := range []struct {
		name    string
		opts    config.Connection
		profile bool
	}{
		{"matching connection", saved, true},
		{"different server", config.Connection{Server: "other", Database: "app", User: "sa"}, false},
		{"different database", config.Connection{Server: saved.Server, Database: "other", User: "sa"}, false},
		{"different login", config.Connection{Server: saved.Server, Database: "app", User: "other"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			a.cfg.AddOrUpdate(saved)
			if err := a.cfg.SetProfile(saved.GeneratedName(), "finance-prod", config.AllowRead); err != nil {
				t.Fatal(err)
			}
			sc := &db.ServerConn{Opts: tc.opts}
			fullLabel := sc.Label()
			root := a.explorer.AddRoot(fullLabel, sc)
			want := fullLabel
			if tc.profile {
				want = "finance-prod (" + fullLabel + ")"
			}
			if got := a.explorer.view.SelectedNode().Label; got != want {
				t.Errorf("tree root label = %q, want %q", got, want)
			}
			if root.label != fullLabel || FormatNodePath(root) != fullLabel {
				t.Errorf("underlying label or status changed: %q, %q", root.label, FormatNodePath(root))
			}
			if !tc.profile {
				return
			}
			details := NewDetailBrowser("Details")
			details.cache[root] = &detailResult{cols: []string{"Property", "Value"}}
			details.ShowNodeDetails(a, root)
			wantTitle := "finance-prod"
			if got := details.title; got != wantTitle {
				t.Errorf("Details title = %q, want the profile name %q", got, wantTitle)
			}
			details.Retitle(a, root)
			if got := details.title; got != wantTitle {
				t.Errorf("retitled Details = %q, want the profile name %q", got, wantTitle)
			}
			// A query window opened on another database of the profiled server
			// still names the profile: its connection's own options carry that
			// database, which matches no saved entry.
			qp := NewQueryPanel(a, "q")
			qp.profile = a.queryPanelProfile(qp, sc)
			panelConn := &db.ServerConn{Opts: sc.CloneOpts()}
			panelConn.Opts.Database = "otherdb"
			qp.conn, qp.database = panelConn, "otherdb"
			qp.updateConnectionHeader()
			if got := qp.connectionHeader.Left; !strings.HasPrefix(got, "finance-prod | sa | otherdb") {
				t.Errorf("query connection header = %q, want it to lead with the profile name", got)
			}
			if got := a.queryPanelProfile(qp, panelConn); got != "finance-prod" {
				t.Errorf("Reconnect's profile = %q, want the panel's kept", got)
			}
			if got := a.queryPanelProfile(NewQueryPanel(a, "q2"), panelConn); got != "" {
				t.Errorf("another panel's connection profile = %q, want none", got)
			}
			child := &explorerNode{label: "Databases", explorerItem: explorerItem{Parent: root}}
			if got := FormatNodePath(child); got != fullLabel+" > Databases" {
				t.Errorf("child status = %q, want full connection breadcrumb", got)
			}
			if got := a.nodePath(child); got != "finance-prod > Databases" {
				t.Errorf("status-bar breadcrumb = %q, want it to lead with the profile name", got)
			}
			if sc.Opts != tc.opts {
				t.Error("displaying a profile changed the active connection options")
			}
			profile, err := a.cfg.ProfileByName("finance-prod")
			if err != nil || profile.MaxAllow != config.AllowRead {
				t.Errorf("displaying a profile changed its saved ceiling: %v, %v", profile.MaxAllow, err)
			}
		})
	}
}

func TestExplorerRootWithoutProfileKeepsOriginalLabel(t *testing.T) {
	for _, tc := range []struct {
		name  string
		conn  *db.ServerConn
		saved bool
	}{
		{name: "unsaved connection", conn: &db.ServerConn{Opts: config.Connection{Server: "srv", User: "sa"}}},
		{name: "saved connection without profile", conn: &db.ServerConn{Opts: config.Connection{Server: "srv", User: "sa"}}, saved: true},
		{name: "no connection"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			if tc.saved {
				a.cfg.AddOrUpdate(tc.conn.Opts)
			}
			root := a.explorer.AddRoot("original root label", tc.conn)
			if root.label != "original root label" || FormatNodePath(root) != "original root label" {
				t.Errorf("an unprofiled root changed: label %q, status %q", root.label, FormatNodePath(root))
			}
			if got := a.explorer.view.SelectedNode().Label; got != "original root label" {
				t.Errorf("unprofiled tree label = %q, want original root label", got)
			}
		})
	}
}

// Panels hold a pointer, not an index, so disconnecting one connection can't
// rebind another's panels.
func TestDisconnectKeepsOtherPanelsBound(t *testing.T) {
	a := newTestApp()
	sc1 := addTestConn(a, "server-one")
	sc2 := addTestConn(a, "server-two")

	qp1 := NewQueryPanel(a, "Query 1")
	qp1.conn = sc1
	qp2 := NewQueryPanel(a, "Query 2")
	qp2.conn = sc2
	a.panels.AddPanel(qp1)
	a.panels.AddPanel(qp2)

	a.disconnect(sc1)

	if len(a.connections) != 1 || a.connections[0] != sc2 {
		t.Fatalf("connections after disconnect = %v, want [sc2]", a.connections)
	}
	if got := len(a.explorer.tree.Roots()); got != 1 {
		t.Fatalf("explorer roots after disconnect = %d, want 1", got)
	}
	if a.explorer.tree.Roots()[0].data.conn != sc2 {
		t.Errorf("remaining root bound to %+v, want sc2", a.explorer.tree.Roots()[0].data.conn)
	}
	if !a.isConnected(qp2.conn) {
		t.Errorf("panel bound to sc2 reports disconnected")
	}
	if qp2.conn != sc2 {
		t.Errorf("panel conn = %+v, want sc2", qp2.conn)
	}
	if a.isConnected(qp1.conn) {
		t.Errorf("panel bound to closed sc1 still reports connected")
	}
}

// AddRoot selects the new root, so after sc1 then sc2, disconnectActive acts on
// sc2.
func TestDisconnectActiveUsesSelectedRoot(t *testing.T) {
	a := newTestApp()
	sc1 := addTestConn(a, "server-one")
	sc2 := addTestConn(a, "server-two")

	a.disconnectActive()

	if len(a.connections) != 1 || a.connections[0] != sc1 {
		t.Fatalf("connections after disconnectActive = %v, want [sc1]", a.connections)
	}
	if a.isConnected(sc2) {
		t.Errorf("sc2 still reported connected after disconnectActive")
	}
}

// resolveConn walks up to the nearest ancestor with a connection (error
// placeholders carry none).
func TestResolveConn(t *testing.T) {
	a := newTestApp()
	sc := addTestConn(a, "server-one")
	root := a.explorer.tree.Roots()[0]

	child := &explorerNode{label: "Databases", data: nodeData{Type: NodeDatabases}, explorerItem: explorerItem{Parent: root}}
	if got := resolveConn(child); got != sc {
		t.Errorf("resolveConn(child without conn) = %+v, want sc", got)
	}
	if got := resolveConn(root); got != sc {
		t.Errorf("resolveConn(root) = %+v, want sc", got)
	}
	if got := resolveConn(nil); got != nil {
		t.Errorf("resolveConn(nil) = %+v, want nil", got)
	}
	if a.isConnected(nil) {
		t.Errorf("isConnected(nil) = true, want false")
	}
}

// A pre-2016 SP1 instance gets the warning and a supported or Azure one does
// not: without it, the first folder that names a newer column fails with
// "Invalid column name", which reads as a goSSMS bug.
func TestWarnIfUnsupported(t *testing.T) {
	for _, c := range []struct {
		info *gosmo.ServerInfo
		want bool
	}{
		{&gosmo.ServerInfo{ProductVersion: "12.0.6024.0", VersionMajor: 12, VersionBuild: 6024}, true},
		{&gosmo.ServerInfo{ProductVersion: "13.0.1601.5", VersionMajor: 13, VersionBuild: 1601}, true},
		{&gosmo.ServerInfo{ProductVersion: "13.0.6300.2", VersionMajor: 13, VersionBuild: 6300}, false},
		{&gosmo.ServerInfo{ProductVersion: "12.0.2000.8", VersionMajor: 12, EngineEdition: gosmo.EngineAzureManagedInst}, false},
	} {
		a := newTestApp()
		installDialog(a, dialogs.NewAlertDialog())
		a.warnIfUnsupported(c.info)
		if got := a.alertDialog().Visible(); got != c.want {
			t.Errorf("%s: warned = %v, want %v", c.info.ProductVersion, got, c.want)
		}
		if c.want && !strings.Contains(a.alertDialog().Message(), c.info.ProductVersion) {
			t.Errorf("%s: warning %q does not name the version", c.info.ProductVersion, a.alertDialog().Message())
		}
	}
}
