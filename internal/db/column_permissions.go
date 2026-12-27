package db

import (
	"fmt"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
)

// ColumnEntriesTaken is which of entries, one principal's column entries on
// one table, view or table-valued function, the statement verb permission ON
// the whole object takes with it. SQL Server records a column entry apart from
// the object's, but a statement on the object clears the same permission's
// column entries too, whoever granted them and without a message (probed on 13
// and 17, 2026-12-26):
//
//   - REVOKE removes them all, DENY as well as GRANT;
//   - DENY removes the GRANTs, which it would not otherwise have overridden;
//   - GRANT removes the DENYs, so the columns become readable;
//   - REVOKE GRANT OPTION FOR takes the grant option and leaves the GRANT.
//
// An entry the statement makes redundant (a column GRANT under a GRANT, a
// column DENY under a DENY) goes as well and is not reported: the principal's
// access is what the statement says. Nor is anything reported when one column
// is held WITH GRANT OPTION and opts has no CASCADE: the server refuses the
// DENY or REVOKE (Msg 4611) and nothing goes. A statement on the schema, the
// database or another permission, CONTROL included, takes none.
func ColumnEntriesTaken(verb gosmo.PermissionVerb, opts gosmo.PermissionOptions, permission string,
	entries []*gosmo.ColumnPermissionEntry) []*gosmo.ColumnPermissionEntry {
	var out []*gosmo.ColumnPermissionEntry
	for _, e := range entries {
		if string(e.Permission) != permission {
			continue
		}
		denied, grantable := e.State == gosmo.PermissionDeny, e.State == gosmo.PermissionGrantWithGrantOption
		var taken bool
		switch {
		case opts.GrantOptionOnly:
			taken = grantable
		case verb == gosmo.VerbGrant:
			taken = denied
		case grantable && !opts.Cascade:
			return nil
		default:
			taken = verb == gosmo.VerbRevoke || !denied
		}
		if taken {
			out = append(out, e)
		}
	}
	return out
}

// CascadeOverColumns is opts with the CASCADE that verb permission ON the whole
// object needs when one of entries, the principal's column entries there, is
// held WITH GRANT OPTION: the server refuses the DENY or REVOKE without it (Msg
// 4611), whatever the object's own entry is.
func CascadeOverColumns(verb gosmo.PermissionVerb, opts gosmo.PermissionOptions, permission string,
	entries []*gosmo.ColumnPermissionEntry) gosmo.PermissionOptions {
	if verb == gosmo.VerbGrant || opts.GrantOptionOnly {
		return opts
	}
	for _, e := range entries {
		if string(e.Permission) == permission && e.State == gosmo.PermissionGrantWithGrantOption {
			opts.Cascade = true
		}
	}
	return opts
}

const withGrantOption = " WITH GRANT OPTION"

// ColumnEntriesText is taken, ColumnEntriesTaken's answer for one statement,
// as a message names it: "DENY SELECT on [Email], [Phone]; GRANT SELECT on
// [Name]". A grant option's loss cascades, and the text says so. A run of more than limit columns ends in a count; 0 names them all.
func ColumnEntriesText(taken []*gosmo.ColumnPermissionEntry, opts gosmo.PermissionOptions, limit int) string {
	var labels []string
	columns := make(map[string][]string)
	for _, e := range taken {
		label := "GRANT " + string(e.Permission)
		switch {
		case opts.GrantOptionOnly:
			label = "the grant option for " + string(e.Permission)
		case e.State == gosmo.PermissionDeny:
			label = "DENY " + string(e.Permission)
		case e.State == gosmo.PermissionGrantWithGrantOption:
			label += withGrantOption
		}
		if columns[label] == nil {
			labels = append(labels, label)
		}
		columns[label] = append(columns[label], gosmo.QuoteName(e.Column))
	}
	return strings.Join(slicex.Map(labels, func(label string) string {
		names, more := columns[label], ""
		if limit > 0 && len(names) > limit {
			names, more = names[:limit], fmt.Sprintf(" and %d more", len(names)-limit)
		}
		cascade := ""
		if opts.GrantOptionOnly || strings.HasSuffix(label, withGrantOption) {
			cascade = " (CASCADE: and from everyone it was granted on to)"
		}
		return label + " on " + strings.Join(names, ", ") + more + cascade
	}), "; ")
}
