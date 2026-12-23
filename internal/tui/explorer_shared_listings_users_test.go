package tui

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	dbconn "github.com/radix29/gossms/internal/db"
)

// Users used to be read once by the tree and once by Details, so its tree
// could still say Loading beside a filled Details list.
func TestUsersSharedColdAndCachedListing(t *testing.T) {
	for _, platform := range []string{"native", "13", "azure", "fabric"} {
		for _, first := range []string{"together", "details"} {
			t.Run(fmt.Sprintf("%s/%s", platform, first), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					users := databaseUsersResponse()
					users.rows[2][8] = "reporting_login"
					responses := []fakeResponse{treeFamilyDatabaseRow(), users}
					var sc *dbconn.ServerConn
					var inst *gFake
					switch platform {
					case "13":
						sc, inst = newGConnAtVersion(t, "13.0.6300.2", responses...)
					case "azure":
						sc, inst = newGConnOnAzure(t, 5, responses...)
					default:
						sc, inst = newGConnFabric(t, platform == "fabric", responses...)
					}
					a, folder := sharedTableApp(t, sc, NodeUsers)
					db := a.detailBrowser
					db.ShowNodeDetails(a, folder)
					if first == "details" {
						drainUntil(t, a, db.run.Idle, "Users Details before first expansion")
					}
					a.loadChildren(folder)
					drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "shared Users")
					wantReads := func(when string) {
						t.Helper()
						lists, lookups := len(inst.Reads(usersListRead)), len(inst.Reads("compatibility_level, collation_name"))
						if lists != 1 || lookups != 1 {
							t.Fatalf("%s: user-list/database reads=%d/%d, want 1/1", when, lists, lookups)
						}
					}
					wantReads("first load")

					date := formatSQLDate(principalEpoch)
					if !slices.Equal(db.base.cols, usersFolderColumns) || !slices.EqualFunc(db.base.rows, [][]string{
						{principalUser, "SQL_USER", "INSTANCE", "", "dbo", date, date},
						{"dbo", "SQL_USER", "INSTANCE", "", "dbo", date, date},
						{"reporting", "SQL_USER", "INSTANCE", "reporting_login", "dbo", date, date},
					}, slices.Equal) {
						t.Fatalf("User fields changed: %v %v", db.base.cols, db.base.rows)
					}
					if len(folder.Children) != 3 {
						t.Fatalf("children=%d, want 3", len(folder.Children))
					}
					for i, child := range folder.Children {
						if child.data.Type != NodeUser || child.data.DBName != "appdb" || child.data.conn != sc ||
							child.label != child.data.Name || child.data.IsSystem != (child.data.Name == "dbo") ||
							child.data.key() != db.base.objs[i].key() {
							t.Fatalf("lost typed User identity: %+v", child.data)
						}
					}

					db.ShowNodeDetails(a, nil)
					db.ShowNodeDetails(a, folder)
					a.loadChildren(folder)
					drainUntil(t, a, func() bool { return folder.Loaded && db.run.Idle() }, "cached Users")
					wantReads("cached revisit")
				})
			})
		}
	}
}

func TestUsersSharedFilterAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sc, inst := newGConn(t, treeFamilyDatabaseRow(), databaseUsersResponse())
		a, folder := sharedTableApp(t, sc, NodeUsers)
		folder.data.Filter = nameFilter("reporting")
		folder.Expanded = true
		db := a.detailBrowser
		db.ShowNodeDetails(a, folder)
		a.loadChildren(folder)
		loaded := func() bool { return folder.Loaded && db.run.Idle() }
		check := func(name string) {
			t.Helper()
			if len(folder.Children) != 1 || folder.Children[0].data.Name != name ||
				len(db.base.rows) != 1 || db.base.rows[0][0] != name {
				t.Fatalf("tree=%d Details=%v, want only %s", len(folder.Children), db.base.rows, name)
			}
		}
		drainUntil(t, a, loaded, "filtered Users")
		check("reporting")

		fresh := databaseUsersResponse()
		fresh.rows[2][0] = "reporting2"
		inst.Rescript([]fakeResponse{treeFamilyDatabaseRow(), fresh})
		a.explorer.Reload(folder)
		drainUntil(t, a, loaded, "refreshed Users")
		check("reporting2")
		if got := len(inst.Reads(usersListRead)); got != 2 {
			t.Fatalf("user-list reads=%d, want one per load and one per Refresh", got)
		}
	})
}
