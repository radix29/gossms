package tui

import (
	"context"
	"testing"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// An Apply that changes a grant, an owner or a role membership changes what the
// menus may offer, so the cached answers are asked again. They survived until a
// Refresh of the server or the database, so a table's menu kept the rights its
// Properties had just taken away.
func TestAnApplyThatChangesRightsRereadsThem(t *testing.T) {
	grant := func(sc *db.ServerConn, dbName string) propApply {
		return func(ctx context.Context) error {
			return sc.Server.DatabaseRef(dbName).ApplyPermission(ctx, gosmo.VerbGrant,
				gosmo.Securable{Class: gosmo.SecurableDatabase}, gosmo.DatabasePermission("ALTER"), "bob", gosmo.PermissionOptions{})
		}
	}
	for _, tc := range []struct {
		name  string
		apply func(sc *db.ServerConn) propApply
		// asked and server report whether appdb's rights and the server's are
		// read again.
		asked, server bool
	}{
		{"grant", func(sc *db.ServerConn) propApply { return grant(sc, "appdb") }, true, false},
		{"grant in another database", func(sc *db.ServerConn) propApply { return grant(sc, "other") }, false, false},
		{"role owner", func(sc *db.ServerConn) propApply {
			return func(ctx context.Context) error {
				return sc.Server.DatabaseRef("appdb").RoleRef("r").SetOwner(ctx, "bob")
			}
		}, true, false},
		{"role member", func(sc *db.ServerConn) propApply {
			return func(ctx context.Context) error {
				return sc.Server.DatabaseRef("appdb").RoleRef("r").AddMember(ctx, "bob")
			}
		}, true, false},
		{"grant, then a failure", func(sc *db.ServerConn) propApply {
			return func(ctx context.Context) error {
				if err := grant(sc, "appdb")(ctx); err != nil {
					return err
				}
				return errRefused
			}
		}, true, false},
		{"database owner", func(sc *db.ServerConn) propApply {
			return func(ctx context.Context) error { return sc.Server.DatabaseRef("appdb").SetOwner(ctx, "bob") }
		}, true, true},
		{"server grant", func(sc *db.ServerConn) propApply {
			return func(ctx context.Context) error {
				return sc.Server.ApplyPermission(ctx, gosmo.VerbGrant, gosmo.Securable{Class: gosmo.SecurableServer},
					gosmo.ServerPermission("ALTER ANY LOGIN"), "bob", gosmo.PermissionOptions{})
			}
		}, true, true},
		{"no right changed", func(sc *db.ServerConn) propApply { return dropLogins(sc, "a") }, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp()
			sc, inst, root := capsConn(t, a, nil, []string{"ALTER ANY LOGIN"}, nil, []string{"ALTER"})
			node := &explorerNode{label: "appdb", data: nodeData{Type: NodeDatabase, conn: sc, DBName: "appdb"}}
			a.explorer.SetChildren(root, []*explorerNode{node})
			root.Expanded = true
			a.explorer.rebuild()
			a.explorer.view.SelectID(node.ID())
			if a.explorer.Selected() != node {
				t.Fatal("setup: the database is not selected")
			}
			if sc.DatabaseCapabilities(context.Background(), "appdb").Has("ALTER") {
				t.Fatal("setup: ALTER held before the Apply")
			}
			d := newSheetDialog(t, []propPage{{title: "General"}}, map[int]propApply{0: tc.apply(sc)}, nil)
			d.app, d.ctx, d.sc = a, context.Background(), sc

			rescript(inst, capabilityResponses(true, []string{"ALTER ANY LOGIN"}, nil, []string{"ALTER"}, nil))
			runAndWait(t, d, func() { d.runApply(false) })

			if tc.asked {
				drainUntil(t, a, func() bool { return sc.CachedDatabaseCapabilities("appdb").Has("ALTER") },
					"the selected database's rights to be read again")
			} else if sc.CachedDatabaseCapabilities("appdb").Has("ALTER") || !sc.HasDatabaseCapabilities("appdb") {
				t.Error("the database's answer was dropped by an Apply that did not touch its rights")
			}
			if tc.server {
				drainUntil(t, a, func() bool { return sc.Capabilities().Has("ALTER ANY LOGIN") },
					"the server's rights to be read again")
			} else if sc.Capabilities().Has("ALTER ANY LOGIN") {
				t.Error("the server's rights were read again without a server-scoped change")
			}
		})
	}
}

// Script Changes runs nothing, so nothing is forgotten.
func TestScriptChangesKeepsTheCachedRights(t *testing.T) {
	ctx, _ := gosmo.WithScript(context.Background())
	w := &rightsWritten{}
	sc, _ := newGConn(t)
	if err := sc.Server.DatabaseRef("appdb").RoleRef("r").AddMember(gosmo.WithStatementObserver(ctx, w.observe), "bob"); err != nil {
		t.Fatal(err)
	}
	if w.server || len(w.databases) != 0 {
		t.Errorf("a scripted run recorded %+v", w.databases)
	}
}
