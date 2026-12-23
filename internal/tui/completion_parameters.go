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
// Only a procedure the inventory lists is looked up, so a typo costs no query.
// Its parameters are read on first use and live as long as the catalog they
// belong to: applyCatalog drops them.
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
	inv, proc, pending := p.calledProcedure(call.Name)
	if proc == nil {
		return nil, false, pending
	}
	params := p.ensureProcedureParameters(inv, proc)
	if params.loading {
		return nil, false, true
	}
	pl := strings.ToLower(prefix)
	for _, param := range params.list[min(call.Positional, len(params.list)):] {
		// The server binds an argument's name under the procedure's database
		// collation, though a variable's follows the instance's.
		if slices.ContainsFunc(call.Named, func(name string) bool { return inv.sameName(name, param.Name) }) {
			continue
		}
		ok, partial := nameMatch(param.Name, pl)
		if !ok {
			continue
		}
		item := editor.CompletionItem{
			Text: param.Name, Label: param.Name + " =", Detail: param.TypeString(), Icon: p.columnIcon(), Partial: partial,
		}
		if param.IsOutput {
			item.Detail += " OUTPUT"
		}
		if !call.Assigned {
			item.Text, item.AppendSpace = param.Name+" =", true
		}
		items = append(items, item)
	}
	return items, len(params.list) > 0, false
}

// calledProcedure resolves a call's dotted name to a user procedure and the
// inventory listing it: in the panel's database, or for a three-part name in
// the one it names. A four-part name, a system or temporary procedure and a
// synonym resolve to nothing.
func (p *QueryPanel) calledProcedure(name []string) (inv *completionInventory, proc *gosmo.StoredProcedure, pending bool) {
	if len(name) > 3 {
		return nil, nil, false
	}
	inv = p.app.ensureCompletionInventory(p.conn, p.database)
	if inv.loading {
		return nil, nil, true
	}
	if inv.err != nil || inv.catalog == nil {
		return nil, nil, false
	}
	schema := ""
	if len(name) > 1 {
		schema = name[len(name)-2]
	}
	if len(name) == 3 {
		if inv, pending = p.databaseInventory(inv, name[0]); inv == nil {
			return nil, nil, pending
		}
	}
	for _, s := range inv.qualifierSchemas(schema) {
		for _, proc := range inv.procedures {
			if inv.sameName(proc.Schema, s) && inv.sameName(proc.Name, name[len(name)-1]) {
				return inv, proc, false
			}
		}
	}
	return nil, nil, false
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
