package tui

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/propsheet"
)

// The read-only Publication and Subscription Properties, and the Details
// views beside them. Statement text is gosmo's; these pin which object the
// pages show and that the detail rows follow the selection.

const (
	replArticlesRead      = "FROM   dbo.sysarticles AS a"
	replSubscriptionsRead = "FROM   dbo.syssubscriptions AS s"
	replLocalSubsRead     = "FROM   dbo.MSreplication_subscriptions AS s"
)

// replPublicationResponses is SalesDB publishing pubA with two articles — the
// second filtered, with schema options — and two subscriptions.
func replPublicationResponses() []fakeResponse {
	return slices.Concat(
		[]fakeResponse{dbByNameResp("SalesDB", 5)},
		replTransactionalPub("SalesDB", "pubA"),
		[]fakeResponse{
			{match: replArticlesRead, db: "SalesDB", cols: 13, rows: [][]driver.Value{
				{"Customer", int64(1), false, "dbo", "Customer", "dbo", "Customer", "", int64(0), "", int64(1), int64(0x01), ""},
				{"OrderLine", int64(1), false, "sales", "OrderLine", "dbo", "OrderLine_r", "Region = N'EU'", int64(9), "dbo.FLTR_gen", int64(3), int64(0x01 | 0x10), "lines"},
			}},
			{match: replSubscriptionsRead, db: "SalesDB", cols: 5, rows: [][]driver.Value{
				{"SUB1", "sub_a", int64(0), int64(2), int64(1)},
				{"SUB2", "sub_b", int64(1), int64(1), int64(2)},
			}},
		},
	)
}

func TestPublicationArticlesDetailFollowsTheSelection(t *testing.T) {
	sc, inst := newGConn(t, replPublicationResponses()...)
	pages := publicationPropPages(sc, "SalesDB", "pubA")
	form, _ := loadPageG(t, pages[1], inst)

	var grids []*controls.DataGrid
	for _, r := range form.Rows() {
		if gr, ok := r.(*propsheet.GridRow); ok {
			grids = append(grids, gr.Grid)
		}
	}
	if len(grids) != 2 {
		t.Fatalf("want the articles grid and the schema-options grid, got %d grids", len(grids))
	}
	arts, opts := grids[0], grids[1]
	if got := staticValue(t, form, "Row filter"); got != "(none)" {
		t.Errorf("first article's filter = %q, want (none)", got)
	}

	// Move to OrderLine by key, as a user would, so OnSelectRow runs.
	gridKey(t, arts, tcell.KeyDown)
	if arts.Row(arts.SelectedRow())[0] != "OrderLine" {
		t.Fatalf("selected %v, want OrderLine", arts.Row(arts.SelectedRow()))
	}
	if got := staticValue(t, form, "Row filter"); got != "Region = N'EU'" {
		t.Errorf("Row filter = %q, want OrderLine's", got)
	}
	if got := staticValue(t, form, "Description"); got != "lines" {
		t.Errorf("Description = %q, want OrderLine's", got)
	}
	if got := staticValue(t, form, "Existing destination object"); got != "truncate" {
		t.Errorf("pre-creation = %q, want truncate", got)
	}
	want := gosmo.SchemaOption(0x11).Options()
	var got []string
	for i := 0; opts.Row(i) != nil; i++ {
		got = append(got, opts.Row(i)[0])
	}
	if !slices.Equal(got, want) {
		t.Errorf("schema options = %v, want %v", got, want)
	}
	if arts.Row(1)[2] != "sales.OrderLine" || arts.Row(1)[3] != "dbo.OrderLine_r" {
		t.Errorf("OrderLine row = %v, want source sales.OrderLine and destination dbo.OrderLine_r", arts.Row(1))
	}
}

func TestPublicationFilterRowsListsOnlyFilteredArticles(t *testing.T) {
	sc, inst := newGConn(t, replPublicationResponses()...)
	form, _ := loadPageG(t, publicationPropPages(sc, "SalesDB", "pubA")[2], inst)
	g := plainGrid(t, form)
	if g.Row(0) == nil || g.Row(0)[0] != "OrderLine" || g.Row(1) != nil {
		t.Errorf("filter grid = %v, %v; want OrderLine alone", g.Row(0), g.Row(1))
	}
}

// replFilterResponses is SalesDB's merge publication pubM: Parent with its own
// filter, Child joined to it, Note tied to it by a logical record alone.
func replFilterResponses() []fakeResponse {
	article := func(name, filter string) []driver.Value {
		return []driver.Value{name, int64(10), false, "dbo", name, "dbo", name, filter, int64(0), "", int64(1), int64(1), ""}
	}
	return []fakeResponse{
		dbByNameResp("SalesDB", 5),
		{match: replTablesRead, db: "SalesDB", cols: 2, rows: [][]driver.Value{{false, true}}},
		{match: "FROM   dbo.sysmergepublications", db: "SalesDB", cols: 22, rows: [][]driver.Value{{
			"id", "pubM", "", int64(1), int64(14), int64(0), int64(0), true, true, false, false, int64(1),
			true, "", false, "", "", int64(100), int64(0), int64(0), false, int64(14)}}},
		{match: "FROM   dbo.sysmergesubsetfilters AS f", db: "SalesDB", cols: 6, rows: [][]driver.Value{
			{"Child", "f1", "Parent", "Parent.Id = Child.ParentId", int64(1), int64(1)},
			{"Note", "f2", "Parent", "Parent.Id = Note.ParentId", int64(1), int64(2)},
		}},
		{match: "FROM   dbo.sysmergearticles AS a", db: "SalesDB", cols: 13, rows: [][]driver.Value{
			article("Child", ""), article("Note", ""), article("Parent", "Region = 1"),
		}},
	}
}

func TestPublicationJoinFiltersAreShown(t *testing.T) {
	sc, inst := newGConn(t, replFilterResponses()...)
	pages := publicationPropPages(sc, "SalesDB", "pubM")

	g := plainGrid(t, first(loadPageG(t, pages[2], inst)))
	want := [][]string{
		{"Child", "dbo.Child", "Parent", "Parent.Id = Child.ParentId"},
		{"Parent", "dbo.Parent", "", "Region = 1"},
	}
	for i, w := range want {
		if !slices.Equal(g.Row(i), w) {
			t.Errorf("filter row %d = %v, want %v", i, g.Row(i), w)
		}
	}
	if g.Row(2) != nil {
		t.Errorf("a logical record alone is listed as a filter: %v", g.Row(2))
	}

	form := first(loadPageG(t, pages[1], inst))
	if row, join := staticValue(t, form, "Row filter"), staticValue(t, form, "Join filters"); row != "(none)" ||
		join != "join to Parent: Parent.Id = Child.ParentId" {
		t.Errorf("Child: row filter %q, join filters %q", row, join)
	}
	gridKey(t, firstGrid(t, form), tcell.KeyDown)
	if join := staticValue(t, form, "Join filters"); join != "join to Parent: Parent.Id = Note.ParentId (logical record only)" {
		t.Errorf("Note: join filters %q", join)
	}
}

func first[A, B any](a A, _ B) A { return a }

func TestArticleRowFilter(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    gosmo.Article
		want string
	}{
		{"none", gosmo.Article{Type: "logbased"}, ""},
		{"generated procedure", gosmo.Article{Type: "logbased", Filter: "a = 1", FilterObjectID: 5, FilterProcedure: "dbo.gen"}, "a = 1"},
		{"manual", gosmo.Article{Type: "logbased manualfilter", FilterObjectID: 5, FilterProcedure: "dbo.p"}, "procedure dbo.p"},
		{"manual, not visible", gosmo.Article{Type: "logbased manualfilter", FilterObjectID: 5}, "procedure (no permission to see it)"},
		{"manual with a clause", gosmo.Article{Type: "logbased manualboth", Filter: "a = 1", FilterObjectID: 5, FilterProcedure: "dbo.p"}, "a = 1; procedure dbo.p"},
	} {
		if got := articleRowFilter(&tc.a); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPublicationSubscriptionsPage(t *testing.T) {
	sc, inst := newGConn(t, replPublicationResponses()...)
	form, _ := loadPageG(t, publicationPropPages(sc, "SalesDB", "pubA")[5], inst)
	g := plainGrid(t, form)
	r := g.Row(gridRowIndex(t, g, 0, "SUB2"))
	if r[1] != "sub_b" || r[2] != "Pull" || r[3] != "subscribed" || r[4] != "none" {
		t.Errorf("SUB2 row = %v, want sub_b Pull subscribed none", r)
	}
}

func TestPublicationGeneralAndSubscriptionOptions(t *testing.T) {
	sc, inst := newGConn(t, replPublicationResponses()...)
	pages := publicationPropPages(sc, "SalesDB", "pubA")
	form, _ := loadPageG(t, pages[0], inst)
	if got := staticValue(t, form, "Database"); got != "SalesDB" {
		t.Errorf("Database = %q", got)
	}
	if got := staticValue(t, form, "Type"); got != "Transactional" {
		t.Errorf("Type = %q", got)
	}
	if got := staticValue(t, form, "Subscriptions expire"); !strings.Contains(got, "336 hours") {
		t.Errorf("retention = %q, want 336 hours", got)
	}
	opts, _ := loadPageG(t, pages[4], inst)
	if got := staticValue(t, opts, "Allow push subscriptions"); got != "True" {
		t.Errorf("Allow push = %q", got)
	}
	if got := staticValue(t, opts, "Allow anonymous subscriptions"); got != "False" {
		t.Errorf("Allow anonymous = %q", got)
	}
}

// replLocalSubsResponses is SubDB holding two subscriptions to publications
// named pubA, from two publishers.
func replLocalSubsResponses() []fakeResponse {
	when := time.Date(2026, 10, 7, 9, 30, 0, 0, time.UTC)
	return []fakeResponse{
		dbByNameResp("SubDB", 9),
		{match: replTablesRead, db: "SubDB", cols: 4, rows: [][]driver.Value{{true, true, false, false}}},
		{match: replLocalSubsRead, db: "SubDB", cols: 11, rows: [][]driver.Value{
			{"PUB1", "SalesDB", "pubA", int64(1), "", nil, "job1", true, int64(0), int64(0), "DIST1"},
			{"PUB2", "SalesDB", "pubA", int64(1), "second", when, "job2", false, int64(2), int64(1), "DIST2"},
		}},
	}
}

// TestSubscriptionPropertiesShowTheNamedSubscription acts on the second of two
// same-named subscriptions, in a case the server did not store: a finder
// ignoring the publisher, or comparing it exactly, shows the wrong one or
// none.
func TestSubscriptionPropertiesShowTheNamedSubscription(t *testing.T) {
	sc, inst := newGConn(t, replLocalSubsResponses()...)
	pages := localSubscriptionPropPages(sc, "SubDB", "pub2", "salesdb", "pubA")
	gen, _ := loadPageG(t, pages[0], inst)
	if got := staticValue(t, gen, "Description"); got != "second" {
		t.Errorf("Description = %q, want PUB2's subscription", got)
	}
	if got := staticValue(t, gen, "Publication type"); got != "Snapshot" {
		t.Errorf("Publication type = %q", got)
	}
	agent, _ := loadPageG(t, pages[1], inst)
	if got := staticValue(t, agent, "Agent job"); got != "job2" {
		t.Errorf("Agent job = %q", got)
	}
	if got := staticValue(t, agent, "Agent runs at"); !strings.HasPrefix(got, "Subscriber") {
		t.Errorf("Agent runs at = %q, want the subscriber for a pull subscription", got)
	}
	sync, _ := loadPageG(t, pages[2], inst)
	if got := staticValue(t, sync, "Last synchronized"); got != "2026-10-07 09:30:00" {
		t.Errorf("Last synchronized = %q", got)
	}
	if got := staticValue(t, sync, "Update mode"); got != "Queued updating" {
		t.Errorf("Update mode = %q", got)
	}

	if _, err := findLocalSubscription(context.Background(), sc, "SubDB", "PUB3", "SalesDB", "pubA"); err == nil {
		t.Error("a publisher SubDB does not subscribe to was found")
	}
}

func TestPublicationDetailListsArticlesThenSubscriptions(t *testing.T) {
	sc, _ := newGConn(t, replPublicationResponses()...)
	node := &explorerNode{data: nodeData{Type: NodePublication, DBName: "SalesDB", Name: "pubA"}}
	_, rows, err := fetchNodeDetails(context.Background(), sc, node, new([]nodeData))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range rows {
		kinds = append(kinds, r[0]+":"+r[1])
	}
	want := []string{"Article:Customer", "Article:OrderLine", "Subscription:SUB1.sub_a", "Subscription:SUB2.sub_b"}
	if !slices.Equal(kinds, want) {
		t.Errorf("rows = %v, want %v", kinds, want)
	}
}

func TestLocalSubscriptionDetailShowsTheNamedSubscription(t *testing.T) {
	sc, _ := newGConn(t, replLocalSubsResponses()...)
	node := &explorerNode{data: nodeData{Type: NodeLocalSubscription, DBName: "SubDB", Name: "pubA",
		ReplPublisher: "PUB2", ReplPublisherDB: "SalesDB"}}
	_, rows, err := fetchNodeDetails(context.Background(), sc, node, new([]nodeData))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r[0] == "Agent job" && r[1] != "job2" {
			t.Errorf("Agent job = %q, want PUB2's", r[1])
		}
	}
}

// TestSharedAgentSubscriptionIsNamedAndFound: a push subscription through a
// shared Distribution Agent has an empty publication name at the subscriber. Every
// view says what that means, and the node still finds it by the empty name.
func TestSharedAgentSubscriptionIsNamedAndFound(t *testing.T) {
	const want = "(all publications using the shared agent)"
	row := []driver.Value{"PUB1", "SalesDB", "", int64(0), "shared", nil, "job1", false, int64(0), nil, nil}
	resp := []fakeResponse{
		dbByNameResp("SubDB", 9),
		{match: replTablesRead, db: "SubDB", cols: 4, rows: [][]driver.Value{{true, true, false, false}}},
		// Before replLocalSubsRead, whose text the batch contains too.
		{match: "AS tran_subscription", cols: 12, rows: [][]driver.Value{append([]driver.Value{"SubDB"}, row...)}},
		{match: replLocalSubsRead, db: "SubDB", cols: 11, rows: [][]driver.Value{row}},
		{match: "dbo.sysmergesubscriptions', N'U') IS NOT NULL)", cols: 11, rows: replPublishedDB("SubDB").rows},
	}
	sc, inst := newGConn(t, resp...)

	labels, nodes := loadLabels(t, sc, loadLocalSubscriptionsChildren)
	if !slices.Equal(labels, []string{"[SubDB] - [PUB1].[SalesDB]: " + want}) {
		t.Fatalf("tree labels = %q", labels)
	}
	node := nodes[0]
	if node.data.Name != "" {
		t.Errorf("node name = %q, want the stored empty name: it is the lookup key", node.data.Name)
	}

	_, rows, err := localSubscriptionsDetail(context.Background(), sc)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0][3] != want {
		t.Errorf("Local Subscriptions rows = %q", rows)
	}
	_, rows, err = fetchNodeDetails(context.Background(), sc, node, new([]nodeData))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows, func(r []string) bool { return r[0] == "Publication" && r[1] == want }) {
		t.Errorf("Details rows = %q", rows)
	}

	d := node.data
	form, _ := loadPageG(t, localSubscriptionPropPages(sc, d.DBName, d.ReplPublisher, d.ReplPublisherDB, d.Name)[0], inst)
	if got := staticValue(t, form, "Publication"); got != want {
		t.Errorf("Properties: Publication = %q", got)
	}
	if got := staticValue(t, form, "Description"); got != "shared" {
		t.Errorf("Properties: Description = %q, want the shared subscription's", got)
	}
}

// TestLocalPublicationsDetailExplainsAnEmptyList mirrors the tree: nothing
// published and no distributor says "not configured"; an unreadable published
// database gets its own row.
func TestLocalPublicationsDetailExplainsAnEmptyList(t *testing.T) {
	for _, tc := range []struct {
		name      string
		responses []fakeResponse
		want      string
	}{
		{"not configured", slices.Concat([]fakeResponse{{match: replPublishedDBsRead, cols: 11}}, replInfo(nil)),
			replicationNotConfiguredLabel},
		{"not visible", slices.Concat([]fakeResponse{{match: replPublishedDBsRead, cols: 11}},
			replInfo("SRV", []driver.Value{"Hidden", true, false, false, false})),
			"Hidden:not visible (offline, or no permission)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, _ := newGConn(t, tc.responses...)
			node := &explorerNode{data: nodeData{Type: NodeLocalPublications}}
			_, rows, err := fetchNodeDetails(context.Background(), sc, node, new([]nodeData))
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, r := range rows {
				if r[0] != "" {
					got = append(got, r[0])
				} else {
					got = append(got, r[1]+":"+r[3])
				}
			}
			if !slices.Equal(got, []string{tc.want}) {
				t.Errorf("rows = %v, want [%s]", got, tc.want)
			}
		})
	}
}

// TestSubscriptionMatchPrefersExactThenOneCaseVariant: on a _CS_ server two
// publications differing only in case are two subscriptions, so the exact one
// wins, a case variant is taken only when it is the one such row, and two
// variants are ErrAmbiguous rather than whichever was listed first (C2).
func TestSubscriptionMatchPrefersExactThenOneCaseVariant(t *testing.T) {
	resp := []fakeResponse{
		dbByNameResp("SubDB", 9),
		{match: replTablesRead, db: "SubDB", cols: 4, rows: [][]driver.Value{{true, true, false, false}}},
		{match: replLocalSubsRead, db: "SubDB", cols: 11, rows: [][]driver.Value{
			{"PUB1", "SalesDB", "pubA", int64(1), "lower", nil, "job1", true, int64(0), int64(0), "DIST1"},
			{"PUB1", "SalesDB", "PubA", int64(1), "upper", nil, "job2", true, int64(0), int64(0), "DIST1"},
			{"PUB1", "SalesDB", "pubB", int64(1), "only", nil, "job3", true, int64(0), int64(0), "DIST1"},
		}},
	}
	sc, _ := newGConn(t, resp...)
	ctx := context.Background()
	for _, tc := range []struct{ pub, want string }{
		{"pubA", "lower"}, {"PubA", "upper"}, {"PUBB", "only"},
	} {
		s, err := findLocalSubscription(ctx, sc, "SubDB", "PUB1", "SalesDB", tc.pub)
		if err != nil || s.Description != tc.want {
			t.Errorf("%s: got %+v, %v; want the %q subscription", tc.pub, s, err, tc.want)
		}
	}
	if s, err := findLocalSubscription(ctx, sc, "SubDB", "PUB1", "SalesDB", "PUBA"); !errors.Is(err, gosmo.ErrAmbiguous) {
		t.Errorf("PUBA beside pubA and PubA: got %+v, %v; want ErrAmbiguous", s, err)
	}
}

// TestMergeSubscriptionAgentJob: a merge subscription names its agent job where
// gosmo found one, and otherwise says why it may be missing, never "(none)".
func TestMergeSubscriptionAgentJob(t *testing.T) {
	for _, tc := range []struct {
		name    string
		subType int64
		job     string
		want    string
	}{
		{"pull", 1, "merge-job", "merge-job"},
		{"pull, msdb not readable", 1, "", "(not recorded, or not visible to this login)"},
		{"anonymous, msdb not readable", 2, "", "(not recorded, or not visible to this login)"},
		{"push", 0, "", "(not recorded at the subscriber)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc, inst := newGConn(t,
				dbByNameResp("SubDB", 9),
				fakeResponse{match: replTablesRead, db: "SubDB", cols: 4, rows: [][]driver.Value{{false, true, true, true}}},
				fakeResponse{match: "FROM   dbo.sysmergesubscriptions AS s", db: "SubDB", cols: 11, rows: [][]driver.Value{
					{"PUB1", "SalesDB", "pubM", tc.subType, "", nil, "DIST1", int64(2), int64(0), "", tc.job}}})
			agent, _ := loadPageG(t, localSubscriptionPropPages(sc, "SubDB", "PUB1", "SalesDB", "pubM")[1], inst)
			if got := staticValue(t, agent, "Agent job"); got != tc.want {
				t.Errorf("Properties: Agent job = %q, want %q", got, tc.want)
			}
			node := &explorerNode{data: nodeData{Type: NodeLocalSubscription, DBName: "SubDB", Name: "pubM",
				ReplPublisher: "PUB1", ReplPublisherDB: "SalesDB"}}
			_, rows, err := fetchNodeDetails(context.Background(), sc, node, new([]nodeData))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(rows, func(r []string) bool { return r[0] == "Agent job" && r[1] == tc.want }) {
				t.Errorf("Details: rows = %v, want Agent job %q", rows, tc.want)
			}
		})
	}
}

// TestSubscriptionAgentRunsAt: only a push subscription's agent runs at the
// distributor; an anonymous one is the subscriber's own, like a pull's.
func TestSubscriptionAgentRunsAt(t *testing.T) {
	for _, tc := range []struct {
		subType int64
		want    string
	}{
		{0, "Distributor (push subscription)"},
		{1, "Subscriber (pull subscription)"},
		{2, "Subscriber (anonymous subscription)"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			sc, inst := newGConn(t,
				dbByNameResp("SubDB", 9),
				fakeResponse{match: replTablesRead, db: "SubDB", cols: 4, rows: [][]driver.Value{{true, true, false, false}}},
				fakeResponse{match: replLocalSubsRead, db: "SubDB", cols: 11, rows: [][]driver.Value{
					{"PUB1", "SalesDB", "pubA", tc.subType, "", nil, "job1", true, int64(0), int64(0), "DIST1"}}})
			agent, _ := loadPageG(t, localSubscriptionPropPages(sc, "SubDB", "PUB1", "SalesDB", "pubA")[1], inst)
			if got := staticValue(t, agent, "Agent runs at"); got != tc.want {
				t.Errorf("Agent runs at = %q, want %q", got, tc.want)
			}
		})
	}
}
