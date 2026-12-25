package tui

import (
	"strings"
	"sync"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// rightsWritten records where an Apply changed a grant, an owner or a role
// membership: the answers the menus and page banners are gated on, which
// ServerConn caches. Filled from the apply goroutine by gosmo's statement
// observer, read once the run is over.
type rightsWritten struct {
	mu        sync.Mutex
	databases map[string]struct{}
	// server is a server-scoped change, which can alter the answer in every
	// database (a server role, a database's owner).
	server bool
}

func (r *rightsWritten) observe(e gosmo.ScriptEntry) {
	if !changesRights(e.SQL) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e.Database == "" {
		r.server = true
		return
	}
	if r.databases == nil {
		r.databases = map[string]struct{}{}
	}
	r.databases[e.Database] = struct{}{}
}

// changesRights reports whether sql, a statement as gosmo writes it, changes a
// grant, an owner or a role's members. A quoted name holding the words reads as
// one: it costs a probe.
func changesRights(sql string) bool {
	// Server.ApplyPermission's prefix.
	sql = strings.TrimPrefix(sql, "USE master; ")
	for _, verb := range []string{"GRANT ", "DENY ", "REVOKE ", "ALTER AUTHORIZATION "} {
		if strings.HasPrefix(sql, verb) {
			return true
		}
	}
	return (strings.HasPrefix(sql, "ALTER ROLE ") || strings.HasPrefix(sql, "ALTER SERVER ROLE ")) &&
		(strings.Contains(sql, " ADD MEMBER ") || strings.Contains(sql, " DROP MEMBER "))
}

// adoptRights drops the cached answers w made stale and asks again for the
// selected node's, whose menu is the next one likely to open. UI goroutine only.
func (a *App) adoptRights(sc *db.ServerConn, w *rightsWritten) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.server:
		a.rereadRights(sc)
	case len(w.databases) > 0:
		for name := range w.databases {
			sc.ForgetDatabaseCapabilities(name)
		}
		a.primeSelected()
	}
}

// rereadRights forgets everything known about what sc's login may do and asks
// again: the server's rights and the selected node's database now, any other
// database when it is next selected.
func (a *App) rereadRights(sc *db.ServerConn) {
	if sc == nil {
		return
	}
	sc.ClearCapabilityCache()
	a.primeSelected()
	if sc.Server != nil {
		a.safego("re-reading server capabilities", func() { sc.ProbeCapabilities(sc.Server.Context()) })
	}
}

// primeSelected is primeDatabaseCapabilities for the selected node, if any.
func (a *App) primeSelected() {
	if a.explorer == nil {
		return
	}
	if sel := a.explorer.Selected(); sel != nil {
		a.primeDatabaseCapabilities(sel)
	}
}
