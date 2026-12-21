package tui

import (
	"context"
	"errors"
	"slices"

	dbconn "github.com/radix29/gossms/internal/db"
)

// Only verified providers opt in. Every other childLoader uses the same
// gateway's original fetchChildren route.
type listingProvider func(context.Context, *dbconn.ServerConn, nodeData) (listingRecords, error)

// listingTreeDecorator is a listing whose tree children carry decoration the
// Details projection never shows; the tree adds it after the shared read.
type listingTreeDecorator interface {
	decorateChildren(ctx context.Context, children []*explorerNode)
}

type listingRecords interface {
	children() []*explorerNode
}

var listingLegacyChildren = (*App).fetchChildren

type listingScope struct {
	conn   *dbconn.ServerConn
	query  nodeData
	filter []filterCriterion
}

func captureListingScope(sc *dbconn.ServerConn, data nodeData) listingScope {
	scope := listingScope{conn: sc, query: data}
	scope.query.conn = sc
	if data.Filter.active() {
		scope.filter = slices.Clone(data.Filter.criteria)
		scope.query.Filter = &nodeFilter{criteria: slices.Clone(scope.filter)}
	} else {
		scope.query.Filter = nil
	}
	return scope
}

func (s listingScope) equal(other listingScope) bool {
	return s.conn == other.conn && s.query.key() == other.query.key() &&
		s.query.OnView == other.query.OnView &&
		slices.EqualFunc(s.filter, other.filter, func(a, b filterCriterion) bool {
			return a.prop.id == b.prop.id && a.op == b.op && a.value == b.value
		})
}

// Source identity, leases and registries are UI-owned. The sole worker writes
// outcome, then closes done, including when a provider panics.
type listingSource struct {
	scope   listingScope
	owner   *explorerNode
	retired bool
}

type listingRaw struct {
	source  *listingSource
	records listingRecords
}

type listingOutcome struct {
	raw *listingRaw
	err error
}

type listingJob struct {
	source  *listingSource
	ctx     context.Context
	cancel  context.CancelFunc
	done    chan struct{}
	outcome listingOutcome
	leases  map[*listingLease]struct{}
}

type listingLease struct {
	app    *App
	owner  *explorerNode
	source *listingSource
	job    *listingJob
	raw    *listingRaw
	ctx    context.Context
	cancel context.CancelFunc
}

type listingTree struct {
	node         *explorerNode
	snap         *explorerNode
	ctx          context.Context
	seq          int
	lease        *listingLease
	stop         func() bool
	keepChildren bool
}

type listingRefetch struct {
	browser *DetailBrowser
	node    *explorerNode
}

type explorerListings struct {
	jobs       map[*listingJob]struct{}
	trees      map[*explorerNode]*listingTree
	batchDepth int
	reloads    []*explorerNode
	refetches  []listingRefetch
	closed     bool
}

func listingNodeLive(n *explorerNode) bool {
	for ; n != nil; n = n.Parent {
		if n.Retired() {
			return false
		}
	}
	return true
}

func (a *App) listingSourceLive(s *listingSource) bool {
	return s != nil && !a.listings.closed && !a.wake.Closed() && !s.retired &&
		listingNodeLive(s.owner) && a.isConnected(s.scope.conn)
}

func (a *App) listingLeaseLive(l *listingLease) bool {
	return l != nil && l.ctx.Err() == nil && listingNodeLive(l.owner) && a.listingSourceLive(l.source)
}

func (db *DetailBrowser) findListing(a *App, scope listingScope) *listingRaw {
	if db == nil {
		return nil
	}
	valid := func(raw *listingRaw) bool {
		return raw != nil && a.listingSourceLive(raw.source) && raw.source.scope.equal(scope)
	}
	if l := db.listing; a.listingLeaseLive(l) && valid(l.raw) {
		return l.raw
	}
	for _, cache := range []map[*explorerNode]*detailResult{db.cache, db.childCache} {
		for node, result := range cache {
			if listingNodeLive(node) && valid(result.raw) {
				return result.raw
			}
		}
	}
	if db.objectPane != nil {
		return db.objectPane.child.findListing(a, scope)
	}
	return nil
}

func (a *App) acquireListing(owner, canonical *explorerNode, sc *dbconn.ServerConn, data nodeData, provider listingProvider) *listingLease {
	scope := captureListingScope(sc, data)
	l := &listingLease{app: a, owner: owner}
	l.ctx, l.cancel = context.WithCancel(sc.Server.Context())
	if raw := a.detailBrowser.findListing(a, scope); raw != nil {
		l.source, l.raw = raw.source, raw
		return l
	}
	for job := range a.listings.jobs {
		if a.listingSourceLive(job.source) && job.source.scope.equal(scope) {
			// A committed success survives its worker's cleanup cancel. A
			// genuinely expired/draining producer is never joinable.
			select {
			case <-job.done:
				if job.outcome.raw == nil {
					continue
				}
			default:
				if job.ctx.Err() != nil {
					continue
				}
			}
			l.source, l.job = job.source, job
			job.leases[l] = struct{}{}
			return l
		}
	}
	source := &listingSource{scope: scope, owner: canonical}
	ctx, cancel := context.WithTimeout(sc.Server.Context(), childFetchTimeout)
	job := &listingJob{
		source: source, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		leases: make(map[*listingLease]struct{}),
	}
	l.source, l.job = source, job
	job.leases[l] = struct{}{}
	if a.listings.jobs == nil {
		a.listings.jobs = make(map[*listingJob]struct{})
	}
	a.listings.jobs[job] = struct{}{}
	a.safego("loading shared Object Explorer listing", func() {
		defer func() {
			p := recover()
			if p != nil {
				job.outcome = listingOutcome{err: errChildFetchPanicked}
			}
			close(job.done)
			cancel()
			a.postAndWake(func() {
				delete(a.listings.jobs, job)
				if !a.listingSourceLive(source) {
					return
				}
				for lease := range job.leases {
					if a.listingLeaseLive(lease) {
						lease.raw = job.outcome.raw
					}
				}
			})
			if p != nil {
				panic(p) // the existing Runner reports the stack
			}
		}()
		records, err := provider(ctx, sc, scope.query)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		job.outcome.err = err
		if err == nil && records != nil {
			job.outcome.raw = &listingRaw{source: source, records: records}
		}
	})
	return l
}

func releaseListing(l *listingLease) {
	if l == nil {
		return
	}
	l.cancel()
	if job := l.job; job != nil {
		delete(job.leases, l)
		if len(job.leases) == 0 {
			job.cancel()
			delete(l.app.listings.jobs, job)
		}
	}
}

func (l *listingLease) ready() (listingOutcome, bool) {
	if l.job == nil && l.raw != nil {
		return listingOutcome{raw: l.raw}, true
	}
	if l.job != nil {
		select {
		case <-l.job.done:
			return l.job.outcome, true
		default:
		}
	}
	return listingOutcome{}, false
}

// Called only by workers. It never waits for a canceled SDK to drain.
func (l *listingLease) wait(ctx context.Context) listingOutcome {
	if out, ok := l.ready(); ok {
		return out
	}
	select {
	case <-l.job.done:
	case <-l.job.ctx.Done():
	case <-l.ctx.Done():
		return listingOutcome{err: l.ctx.Err()}
	case <-ctx.Done():
		return listingOutcome{err: ctx.Err()}
	}
	if out, ok := l.ready(); ok {
		return out
	}
	return listingOutcome{err: l.job.ctx.Err()}
}

func (a *App) acceptListing(l *listingLease, raw *listingRaw) bool {
	if !a.listingLeaseLive(l) || raw == nil || raw.source != l.source {
		return false
	}
	l.raw = raw
	return true
}

// One gateway for all real childLoaders, preserving the caller's single
// BeginTimeout/Done boundary even for a cached materialization or fallback.
func (a *App) loadListingChildren(node, snap *explorerNode, ctx context.Context, seq int, keepChildren bool) {
	old := a.listings.trees[node]
	attempt := &listingTree{node: node, snap: snap, ctx: ctx, seq: seq, keepChildren: keepChildren}
	if provider := listingProviderFor(snap.data.Type); provider != nil && a.isConnected(snap.data.conn) {
		attempt.lease = a.acquireListing(node, node, snap.data.conn, snap.data, provider)
	}
	if a.listings.trees == nil {
		a.listings.trees = make(map[*explorerNode]*listingTree)
	}
	a.listings.trees[node] = attempt
	attempt.stop = context.AfterFunc(ctx, func() {
		a.postAndWake(func() { a.finishListingTree(attempt, nil) })
	})
	// Acquire before detaching the previous token (collapse/re-expand).
	if old != nil {
		old.stop()
		releaseListing(old.lease)
	}
	if attempt.lease == nil {
		a.runListingTree(attempt, nil)
		return
	}
	a.safego("waiting for Object Explorer listing", func() {
		out := attempt.lease.wait(ctx)
		a.postAndWake(func() {
			if !a.listingTreeLive(attempt) {
				a.finishListingTree(attempt, nil)
				return
			}
			if ctx.Err() == nil {
				// Explicit committed outcome wins cleanup cancel, independent
				// of which channel the worker's select observed.
				if ready, ok := attempt.lease.ready(); ok {
					out = ready
				}
			}
			if a.acceptListing(attempt.lease, out.raw) {
				a.runListingTree(attempt, out.raw)
			} else {
				a.runListingTree(attempt, nil)
			}
		})
	})
}

func (a *App) listingTreeCurrent(t *listingTree) bool {
	return a.listings.trees[t.node] == t && !a.listings.closed && !a.wake.Closed() &&
		t.node.load.Current(t.seq) && listingNodeLive(t.node)
}

func (a *App) listingTreeLive(t *listingTree) bool {
	return a.listingTreeCurrent(t) && a.isConnected(t.snap.data.conn) &&
		(t.lease == nil || a.listingLeaseLive(t.lease))
}

func (a *App) runListingTree(t *listingTree, raw *listingRaw) {
	if !a.listingTreeLive(t) || t.ctx.Err() != nil {
		a.finishListingTree(t, nil)
		return
	}
	a.safegoRepair("loading Object Explorer children", func() {
		a.finishListingTree(t, []*explorerNode{errExplorerNode(errChildFetchPanicked)})
	}, func() {
		var children []*explorerNode
		if t.ctx.Err() == nil {
			if raw == nil {
				children = listingLegacyChildren(a, t.ctx, t.snap)
			} else {
				children = raw.records.children()
				if d, ok := raw.records.(listingTreeDecorator); ok {
					d.decorateChildren(t.ctx, children)
				}
				a.restoreFilters(t.snap.data.conn, children)
				children = filterChildren(t.snap.data.Filter, children)
			}
		}
		a.postAndWake(func() { a.finishListingTree(t, children) })
	})
}

func (a *App) finishListingTree(t *listingTree, children []*explorerNode) {
	current, live := a.listingTreeCurrent(t), a.listingTreeLive(t)
	if a.listings.trees[t.node] == t {
		delete(a.listings.trees, t.node)
	}
	releaseListing(t.lease)
	t.stop()
	if !current {
		return
	}
	// A closed peer can leave its tree visible: finish its token, not its data.
	// Done cancels the context itself: evaluate expiry before calling it.
	if !a.isConnected(t.snap.data.conn) {
		children = []*explorerNode{errExplorerNode(errNotConnected)}
	} else if !live {
		return
	} else if err := t.ctx.Err(); err != nil {
		children = []*explorerNode{errExplorerNode(err)}
	}
	if !t.node.load.Done(t.seq) {
		return
	}
	// A successful access probe must not retire already-expanded static folders.
	if !t.keepChildren || len(children) == 1 && children[0].data.Type == NodeError {
		a.explorer.SetChildren(t.node, children)
	}
	if t.node.data.Type == NodeServer {
		a.refreshAgentRootLabel(t.node)
	}
}

// Predicates always see actual owners, never fabricated snapshots. Retiring a
// source invalidates every shared projection, including its old captured filter.
func (a *App) retireListings(match func(*explorerNode) bool) {
	a.retireListingsFor(match, nil)
}

func (a *App) retireListingsFor(match func(*explorerNode) bool, conn *dbconn.ServerConn) {
	affected := func(source *listingSource, owner *explorerNode) bool {
		if conn != nil {
			return source.scope.conn == conn
		}
		return match(owner) || match(source.owner)
	}
	retire := func(s *listingSource) {
		if s != nil {
			s.retired = true
		}
	}
	var visit func(*DetailBrowser)
	visit = func(db *DetailBrowser) {
		if db == nil {
			return
		}
		if l := db.listing; l != nil && affected(l.source, l.owner) {
			retire(l.source)
		}
		for _, cache := range []map[*explorerNode]*detailResult{db.cache, db.childCache} {
			for owner, r := range cache {
				if r.raw != nil && affected(r.raw.source, owner) {
					retire(r.raw.source)
				}
			}
		}
		if db.objectPane != nil {
			visit(db.objectPane.child)
		}
	}
	visit(a.detailBrowser)
	for job := range a.listings.jobs {
		hit := affected(job.source, job.source.owner)
		for lease := range job.leases {
			hit = hit || affected(job.source, lease.owner)
		}
		if hit || job.source.retired {
			retire(job.source)
			job.cancel()
			for lease := range job.leases {
				releaseListing(lease)
			}
			delete(a.listings.jobs, job)
		}
	}
	for node, attempt := range a.listings.trees {
		hit := (attempt.lease != nil || a.listings.closed) && match(node)
		if conn != nil {
			hit = attempt.snap.data.conn == conn
		}
		if hit || attempt.lease != nil && attempt.lease.source.retired {
			if attempt.lease != nil {
				retire(attempt.lease.source)
			}
			if !a.listings.closed && !a.wake.Closed() && node.Expanded && listingNodeLive(node) &&
				!slices.Contains(a.listings.reloads, node) {
				a.listings.reloads = append(a.listings.reloads, node)
			}
			node.load.Abandon()
			attempt.stop()
			releaseListing(attempt.lease)
			delete(a.listings.trees, node)
		}
	}
	// A pointer predicate may match a canonical owner rather than its current
	// embedded/group consumer. Retire shared sources first, then stop/refetch
	// every current projection of those sources.
	var releaseBrowser func(*DetailBrowser)
	releaseBrowser = func(db *DetailBrowser) {
		if db == nil {
			return
		}
		currentRetired := false
		if l := db.listing; l != nil && l.source.retired {
			releaseListing(l)
			db.listing = nil
			currentRetired = true
		}
		if r := db.cache[db.currentNode]; r != nil && r.raw != nil && r.raw.source.retired {
			currentRetired = true
		}
		if currentRetired {
			db.run.supersede()
			if conn == nil && !a.listings.closed && !a.wake.Closed() && db.currentNode != nil {
				db.refetchInvalidated(a, db.currentNode)
			}
		}
		if db.objectPane != nil {
			releaseBrowser(db.objectPane.child)
		}
	}
	releaseBrowser(a.detailBrowser)
}

func (a *App) forgetListingOwner(node *explorerNode) {
	for owner, t := range a.listings.trees {
		if owner == node || t.lease != nil && t.lease.source.owner == node {
			t.stop()
			owner.load.Abandon()
			releaseListing(t.lease)
			delete(a.listings.trees, owner)
		}
	}
	for job := range a.listings.jobs {
		if job.source.owner == node {
			job.cancel()
			for lease := range job.leases {
				releaseListing(lease)
			}
			delete(a.listings.jobs, job)
		}
	}
}

func (db *DetailBrowser) transferGroupListings(a *App) {
	if db == nil {
		return
	}
	if l := db.listing; a.listingLeaseLive(l) && l.owner.data.Type == NodeSchemaGroup && l.owner.Parent != nil {
		l.owner = l.owner.Parent
	}
	if node := db.currentNode; node != nil && node.data.Type == NodeSchemaGroup &&
		listingProviderFor(node.data.GroupOf) != nil && node.Parent != nil {
		db.currentNode = node.Parent
	}
	for node, r := range db.cache {
		if node.data.Type == NodeSchemaGroup && node.Parent != nil && r.raw != nil && a.listingSourceLive(r.raw.source) {
			if existing := db.cache[node.Parent]; existing == nil || existing.raw == nil ||
				!a.listingSourceLive(existing.raw.source) {
				db.cache[node.Parent] = &detailResult{raw: r.raw, rawOnly: true}
			}
		}
	}
	if db.objectPane != nil {
		db.objectPane.child.transferGroupListings(a)
	}
}

func (a *App) closeListings(sc *dbconn.ServerConn) {
	if sc == nil {
		a.listings.closed = true
	}
	a.retireListingsFor(func(n *explorerNode) bool { return sc == nil || resolveConn(n) == sc }, sc)
	a.listings.reloads = slices.DeleteFunc(a.listings.reloads, func(n *explorerNode) bool {
		return sc == nil || resolveConn(n) == sc
	})
	a.listings.refetches = slices.DeleteFunc(a.listings.refetches, func(r listingRefetch) bool {
		return sc == nil || resolveConn(r.node) == sc
	})
}

func (a *App) flushListingInvalidations() {
	if a.listings.batchDepth != 0 {
		return
	}
	reloads, refetches := a.listings.reloads, a.listings.refetches
	a.listings.reloads, a.listings.refetches = nil, nil
	if a.listings.closed || a.wake.Closed() {
		return
	}
	for _, node := range reloads {
		if listingNodeLive(node) {
			a.explorer.reloadTree(node)
		}
	}
	// Existing owner-before-child ordering also holds across nested batches.
	for _, embedded := range []bool{false, true} {
		for _, r := range refetches {
			if r.browser.embedded == embedded && !r.browser.closed &&
				r.browser.currentNode == r.node && listingNodeLive(r.node) {
				r.browser.ShowNodeDetails(a, r.node)
			}
		}
	}
}

var errListingUnavailable = errors.New("shared listing unavailable")
