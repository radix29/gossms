package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/tui/gate"
	"github.com/radix29/tuikit/propsheet"
)

// policy_category_props.go is Manage Policy Categories (Management ▸ Policy
// Management): the categories in a grid, the selected one's settings below it,
// and Add/Remove. A policy's own category is picked on its Description page.

// policyCategoryEdit is one category's row: what the server has, what the page
// says now, and what holds the category in place.
type policyCategoryEdit struct {
	origName, name       string
	origMandate, mandate bool
	policies             int
	subscriptions        int
	// system: a policy SQL Server installed is in it.
	system bool
	propsheet.PendingState
}

func (e *policyCategoryEdit) changed() bool {
	return e.name != e.origName || e.mandate != e.origMandate
}

// removeRefusal is why the server would refuse to delete e (Msg 34012), "" when
// it would not.
func (e *policyCategoryEdit) removeRefusal() string {
	switch {
	case e.system:
		return e.origName + " holds a policy SQL Server installed, so it cannot be removed."
	case e.policies > 0:
		return fmt.Sprintf("%s is in use (policies: %d). Move them to another category first.", e.origName, e.policies)
	case e.subscriptions > 0:
		return fmt.Sprintf("%s is in use (database subscriptions: %d). Delete those first.", e.origName, e.subscriptions)
	}
	return ""
}

func policyCategoryPropPages(sc *db.ServerConn) []propPage {
	return []propPage{withRequires(pagePolicyCategories(sc), "", gate.PolicyWriteRights()...)}
}

// fetchPolicyCategoryEdits reads the categories with what uses each.
func fetchPolicyCategoryEdits(ctx context.Context, sc *db.ServerConn) ([]*policyCategoryEdit, error) {
	pm := sc.Server.Policies()
	categories, err := pm.Categories(ctx)
	if err != nil {
		return nil, err
	}
	policies, err := pm.Policies(ctx)
	if err != nil {
		return nil, err
	}
	subscriptions, err := pm.CategorySubscriptions(ctx)
	if err != nil {
		return nil, err
	}
	edits := make([]*policyCategoryEdit, len(categories))
	byID := make(map[int]*policyCategoryEdit, len(categories))
	for i, c := range categories {
		edits[i] = &policyCategoryEdit{origName: c.Name, name: c.Name,
			origMandate: c.MandateDatabaseSubscriptions, mandate: c.MandateDatabaseSubscriptions}
		byID[c.ID] = edits[i]
	}
	for _, p := range policies {
		if e := byID[p.CategoryID]; e != nil {
			e.policies++
			e.system = e.system || p.IsSystem
		}
	}
	for _, s := range subscriptions {
		if e := byID[s.CategoryID]; e != nil {
			e.subscriptions++
		}
	}
	return edits, nil
}

func pagePolicyCategories(sc *db.ServerConn) propPage {
	return propPage{
		title: "Categories",
		load: func(ctx context.Context) (*propsheet.Form, propApply, error) {
			loaded, err := fetchPolicyCategoryEdits(ctx, sc)
			if err != nil {
				return nil, nil, err
			}
			collation := msdbCollation(ctx, sc)
			edits := newPendingEdits(collation, loaded,
				func(e *policyCategoryEdit) string { return e.name }, (*policyCategoryEdit).changed,
				func(e *policyCategoryEdit) { e.name, e.mandate = e.origName, e.origMandate })

			nameRow := propsheet.Text("Category name", "", 50)
			mandateRow := propsheet.Check("Mandate for every database", false)

			list := propsheet.NewListEditor(propsheet.ListEditorSpec[*policyCategoryEdit]{
				Noun:       "category",
				NameLabel:  "New category name",
				NameWidth:  50,
				Headers:    []string{"Name", "Mandated", "Policies", "Subscriptions"},
				GridHeight: 12,
				Items:      edits.Visible,
				Cells: func(e *policyCategoryEdit) []string {
					return []string{mailEditName(e.origName, e.name, e.IsNew), yesNo(e.mandate),
						strconv.Itoa(e.policies), strconv.Itoa(e.subscriptions)}
				},
				Show: func(e *policyCategoryEdit) {
					mandateRow.SetReadOnly(e == nil)
					nameRow.SetReadOnly(e == nil || e.system)
					if e == nil {
						e = &policyCategoryEdit{}
					}
					nameRow.SetValue(e.name)
					mandateRow.SetChecked(e.mandate)
				},
				Commit: func(e *policyCategoryEdit) {
					// Trimmed only when edited: a stored name may have the spaces.
					if v := nameRow.Value(); v != e.name {
						e.name = strings.TrimSpace(v)
					}
					e.mandate = mandateRow.Checked()
				},
				Add: func(name string) (string, bool) {
					name = strings.TrimSpace(name)
					if name == "" {
						return "Type a name for the new category first.", false
					}
					if edits.Listed(name) {
						return "A category named " + name + " is already listed.", false
					}
					// Mandated, as SSMS's new row is.
					edits.Add(&policyCategoryEdit{name: name, mandate: true})
					return "", true
				},
				Remove: func(e *policyCategoryEdit) (string, bool) {
					if why := e.removeRefusal(); why != "" {
						return why, false
					}
					edits.Remove(e)
					if e.IsNew {
						return "", true
					}
					return e.origName + " is deleted on Apply.", true
				},
				Dirty: edits.Dirty,
				Validate: func() error {
					if err := pendingRefusal(collation, edits, "category", func(e *policyCategoryEdit) string { return e.origName }); err != nil {
						return err
					}
					for _, e := range edits.Visible() {
						// The procedures' sysname parameter cuts a longer one without a word.
						if n := len(utf16.Encode([]rune(e.name))); n > 128 {
							return fmt.Errorf("a category name is %d characters long; the server keeps 128", n)
						}
					}
					return nil
				},
				Revert: edits.Revert,
			})
			onDetailEdit([]propsheet.Row{nameRow, mandateRow}, func() {
				previewEdit(list.Current(), list.Commit, list.Redraw)
			})

			rows := []propsheet.Row{
				propsheet.Section("Policy categories"),
				list.GridRow(),
				propsheet.Section("Selected category"),
				nameRow,
				mandateRow,
				propsheet.Note("Mandated, its policies apply to every database. Otherwise they apply only to the databases that subscribe to it."),
			}
			rows = append(rows, list.AddRemoveRows()...)
			rows = append(rows, propsheet.Note("A policy with no category is in "+policyDefaultCategory+", which applies to every database and is not listed. "+
				"A category that holds a policy SQL Server installed keeps its name."))
			return list.NewForm(rows...), policyCategoriesApply(sc, edits), nil
		},
	}
}

// policyCategoriesApply writes the page as one transaction. The order of the
// rows does not matter: pendingRefusal rules out a name one row frees for
// another.
func policyCategoriesApply(sc *db.ServerConn, edits *propsheet.PendingEdits[*policyCategoryEdit]) propApply {
	return func(ctx context.Context) error {
		if !edits.Dirty() {
			return nil
		}
		return sc.Server.InTransaction(ctx, func(ctx context.Context) error {
			pm := sc.Server.Policies()
			for _, e := range edits.All() {
				var err error
				switch c := pm.CategoryRef(e.origName); {
				case e.IsNew:
					_, err = pm.CreateCategory(ctx, gosmo.CreatePolicyCategoryRequest{Name: e.name, MandateDatabaseSubscriptions: e.mandate})
				case e.Removing:
					err = c.Drop(ctx)
				default:
					// The rename last: under Script Changes c keeps its old name.
					if e.mandate != e.origMandate {
						err = c.SetMandateDatabaseSubscriptions(ctx, e.mandate)
					}
					if err == nil && e.name != e.origName {
						err = c.Rename(ctx, e.name)
					}
				}
				if err != nil {
					return err
				}
			}
			return nil
		})
	}
}
