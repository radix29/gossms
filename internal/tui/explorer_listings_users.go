package tui

import (
	"context"
	"slices"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
)

var usersFolderColumns = []string{"Name", "Type", "Authentication", "Login", "Default Schema", "Created", "Modified"}

// userListingRecord is one user with its finished Details cells; the SDK User
// itself does not escape into the shared record.
type userListingRecord struct {
	listingChild
	cells []string
}

// userListing is one Database.Users read that the Users folder's tree children
// and its Details list both project.
type userListing struct {
	users []userListingRecord
}

func readUserListing(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (listingRecords, error) {
	return folderUsers(ctx, sc, data)
}

func folderUsers(ctx context.Context, sc *dbconn.ServerConn, data nodeData) (*userListing, error) {
	d, err := sc.Server.DatabaseByName(ctx, data.DBName)
	if err != nil {
		return nil, err
	}
	users, err := d.Users(ctx)
	if err != nil {
		return nil, err
	}
	users = filterObjects(data.Filter, users, func(u *gosmo.User) nodeData {
		return nodeData{Name: u.Name}
	})
	result := &userListing{users: make([]userListingRecord, 0, len(users))}
	for _, u := range users {
		result.users = append(result.users, userListingRecord{
			listingChild: listingChild{label: u.Name, data: nodeData{
				Type: NodeUser, DBName: data.DBName, Name: u.Name, IsSystem: isSystemUser(u.Name), conn: sc,
			}},
			cells: []string{
				u.Name, string(u.UserType), u.AuthType, u.LoginName, u.DefaultSchema,
				formatSQLDate(u.CreateDate), formatSQLDate(u.ModifyDate),
			},
		})
	}
	return result, nil
}

func (r *userListing) children() []*explorerNode {
	children := make([]*explorerNode, 0, len(r.users))
	for _, user := range r.users {
		children = append(children, &explorerNode{label: user.label, data: user.data})
	}
	return children
}

// folderDetails implements listingFolderDetails. Users have no schema, so the
// folder is never grouped. The cells are cloned: records are shared, and a
// Details list owns its rows.
func (r *userListing) folderDetails(nodeData, string, bool) ([]string, [][]string, []nodeData) {
	rows := make([][]string, 0, len(r.users))
	objects := make([]nodeData, 0, len(r.users))
	for _, user := range r.users {
		rows = append(rows, slices.Clone(user.cells))
		objects = append(objects, user.data)
	}
	return usersFolderColumns, rows, objects
}
