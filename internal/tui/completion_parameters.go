package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// ---------------------------------------------------------------------------
// Procedure parameters: "EXEC dbo.Proc @cust| " offers "@customer = "
//
// A shipped sys procedure's come from systemParameters, or the catalog for one
// it does not list. A user procedure is looked up only when the inventory
// lists it, so a typo costs no query; its parameters are read on first use and
// live as long as the catalog they belong to: applyCatalog drops them.
// ---------------------------------------------------------------------------

// procedureParametersTimeout bounds one procedure's read: a popup is waiting.
const procedureParametersTimeout = 10 * time.Second

// procedureParameters is one procedure's cached parameters. A failed read
// leaves list empty until the next catalog; the status line says why.
type procedureParameters struct {
	loading bool
	list    []*gosmo.Parameter
	load    latest
}

// dropParameters forgets every procedure's parameters and stops their loads.
func (inv *completionInventory) dropParameters() {
	for _, c := range inv.parameters {
		c.load.Abandon()
	}
	inv.parameters = nil
}

// withCallParameters puts the called procedure's parameters ahead of vars, the
// variables offered for the @name at pos, when an argument starts there. After
// a named argument only another name is valid, so vars go; an unresolved
// procedure leaves them, being all there is to offer.
func (p *QueryPanel) withCallParameters(pos *completionPosition, vars []editor.CompletionItem) []editor.CompletionItem {
	call, ok := p.completionBatch.ProcedureCall(pos.req.Lines, pos.buf, pos.req.Row, pos.at, pos.upTo)
	if !ok {
		return vars
	}
	items, resolved, pending := p.parameterItems(call, pos.prefix)
	if pending {
		items = []editor.CompletionItem{loadingCompletionItem}
	}
	if resolved && call.NamedOnly {
		return items
	}
	return append(items, vars...)
}

// callParameterCandidates answers where a procedure call's argument starts with
// nothing typed yet. It passes on when there is no parameter left to name: a
// new statement may start here too.
func (p *QueryPanel) callParameterCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if pos.state != sqlparse.LexNormal || pos.prefix != "" || pos.hasQualifier || len(pos.chain) > 0 || pos.memberAccess {
		return nil, false
	}
	call, ok := p.completionBatch.ProcedureCall(pos.req.Lines, pos.buf, pos.req.Row, pos.at, pos.upTo)
	if !ok {
		return nil, false
	}
	items, _, pending := p.parameterItems(call, "")
	if pending {
		return []editor.CompletionItem{loadingCompletionItem}, true
	}
	return items, len(items) > 0
}

// parameterItems lists, in declaration order, the parameters call can still
// name. resolved reports that the procedure's parameters are known, pending
// that they, or an inventory on the way to them, are still loading.
func (p *QueryPanel) parameterItems(call sqlparse.ProcedureCall, prefix string) (items []editor.CompletionItem, resolved, pending bool) {
	params, positional, sameName, pending := p.calledParameters(call.Name)
	rest := params[min(call.Positional, len(params)):]
	if positional {
		// EXEC sp_executesql @params = N'', @stmt = N'SELECT 1' binds N'' to
		// @stmt: an extended procedure takes names as labels only.
		rest = params[min(call.Before, len(params)):]
		rest = rest[:min(1, len(rest))]
	}
	pl := strings.ToLower(prefix)
	for _, param := range rest {
		name, typ, _ := strings.Cut(param, " ")
		if !positional && slices.ContainsFunc(call.Named, func(n string) bool { return sameName(n, name) }) {
			continue
		}
		ok, partial := nameMatch(name, pl)
		if !ok {
			continue
		}
		item := editor.CompletionItem{Text: name, Label: name + " =", Detail: typ, Icon: p.columnIcon(), Partial: partial}
		if !call.Assigned {
			item.Text, item.AppendSpace = name+" =", true
		}
		items = append(items, item)
	}
	return items, len(params) > 0, pending
}

// calledParameters resolves a call's dotted name, as the server does, to the
// procedure's parameters as "@name type": an unqualified name is a shipped
// sys procedure first (a user procedure named sp_help never runs
// unqualified), then the default schema's and dbo's user procedure, in the
// panel's database or the one a three-part name names; dbo.sp_help still
// reaches sys.sp_help when dbo has none, though dbo.xp_msver is Msg 2812.
// positional reports a procedure that binds arguments by position, and
// sameName how its database compares their names. A four-part name, a
// temporary procedure and a synonym resolve to nothing.
func (p *QueryPanel) calledParameters(name []string) (params []string, positional bool, sameName func(a, b string) bool, pending bool) {
	sameName = strings.EqualFold
	if len(name) > 3 {
		return nil, false, sameName, false
	}
	proc, schema := name[len(name)-1], ""
	if len(name) > 1 {
		schema = name[len(name)-2]
	}
	sys, groups := schema == "" || strings.EqualFold(schema, "sys"), systemProcedureGroups(p.conn)
	if sys {
		if params, positional, ok := systemParameters(groups, proc); ok {
			return params, positional, sameName, false
		}
	}
	inv := p.app.ensureCompletionInventory(p.conn, p.database, p.openedAt)
	if inv.loading {
		return nil, false, sameName, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, false, sameName, false
	}
	if len(name) == 3 {
		if inv, pending = p.databaseInventory(inv, name[0]); inv == nil {
			return nil, false, sameName, pending
		}
	}
	if sp := inv.systemProcedure(proc); sys && (sp != nil || schema != "") {
		return p.catalogSystemParameters(inv, sp)
	}
	for _, s := range inv.qualifierSchemas(schema) {
		for _, sp := range inv.procedures {
			if inv.sameName(sp.Schema, s) && inv.sameName(sp.Name, proc) {
				c := p.ensureProcedureParameters(inv, sp)
				return parameterSignatures(c.list), false, inv.sameName, c.loading
			}
		}
	}
	if inv.sameName(schema, "dbo") && len(proc) > 3 && strings.EqualFold(proc[:3], "sp_") {
		if params, positional, ok := systemParameters(groups, proc); ok {
			return params, positional, sameName, false
		}
		return p.catalogSystemParameters(inv, inv.systemProcedure(proc))
	}
	return nil, false, sameName, false
}

// systemProcedure is the inventory's sys procedure called name, or nil.
func (inv *completionInventory) systemProcedure(name string) *gosmo.StoredProcedure {
	for _, sp := range inv.systemProcedures {
		if strings.EqualFold(sp.Name, name) {
			return sp
		}
	}
	return nil
}

// catalogSystemParameters is calledParameters for a sys procedure
// systemParameters does not list (sys.sp_addlogin): read from the catalog
// and cached like a user procedure's. An extended one lists none.
func (p *QueryPanel) catalogSystemParameters(inv *completionInventory, sp *gosmo.StoredProcedure) ([]string, bool, func(a, b string) bool, bool) {
	if sp == nil {
		return nil, false, strings.EqualFold, false
	}
	c := p.ensureProcedureParameters(inv, sp)
	return parameterSignatures(c.list), false, strings.EqualFold, c.loading
}

// parameterSignatures renders a user procedure's parameters as "@name type".
func parameterSignatures(list []*gosmo.Parameter) []string {
	out := make([]string, len(list))
	for i, param := range list {
		out[i] = param.Name + " " + param.TypeString()
		if param.IsOutput {
			out[i] += " OUTPUT"
		}
	}
	return out
}

// ensureProcedureParameters returns proc's cached parameters, starting their
// load on first use.
func (p *QueryPanel) ensureProcedureParameters(inv *completionInventory, proc *gosmo.StoredProcedure) *procedureParameters {
	key := qualifiedKey(proc.Schema, proc.Name)
	if c, ok := inv.parameters[key]; ok {
		return c
	}
	c := &procedureParameters{loading: true}
	if inv.parameters == nil {
		inv.parameters = make(map[string]*procedureParameters)
	}
	inv.parameters[key] = c
	a, srv, database := p.app, p.conn.Server, inv.database
	startCompletionLoad(a, p.conn, completionLoad[[]*gosmo.Parameter]{
		what: "loading a procedure's autocomplete parameters", timeout: procedureParametersTimeout, load: &c.load,
		owned: func() bool { return inv.parameters[key] == c },
		evict: func() { delete(inv.parameters, key) },
		fetch: func(ctx context.Context) ([]*gosmo.Parameter, error) {
			return srv.DatabaseRef(database).Parameters(ctx, proc.Schema, proc.Name)
		},
		apply: func(list []*gosmo.Parameter, err error) {
			c.loading = false
			if err != nil {
				a.setStatus(fmt.Sprintf("Autocomplete parameters unavailable for %s.%s: %v (Ctrl+R in a query editor retries)", proc.Schema, proc.Name, err))
				return
			}
			c.list = list
		},
	})
	return c
}
