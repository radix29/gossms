package db

import (
	"strings"
	"testing"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
)

// TestColumnEntriesTaken holds the table probed on 13 and 17: the column
// entries one statement on the whole object clears.
func TestColumnEntriesTaken(t *testing.T) {
	entry := func(column string, perm gosmo.ObjectPermission, state gosmo.PermissionState) *gosmo.ColumnPermissionEntry {
		return &gosmo.ColumnPermissionEntry{Column: column, Permission: perm, State: state}
	}
	plain := []*gosmo.ColumnPermissionEntry{
		entry("g", gosmo.PermSelect, gosmo.PermissionGrant),
		entry("d", gosmo.PermSelect, gosmo.PermissionDeny),
		entry("u", gosmo.PermUpdate, gosmo.PermissionDeny),
	}
	withOption := append(plain[:3:3], entry("w", gosmo.PermSelect, gosmo.PermissionGrantWithGrantOption))
	cascade := gosmo.PermissionOptions{Cascade: true}
	for _, tc := range []struct {
		name    string
		verb    gosmo.PermissionVerb
		opts    gosmo.PermissionOptions
		perm    string
		entries []*gosmo.ColumnPermissionEntry
		want    string
	}{
		{"grant", gosmo.VerbGrant, gosmo.PermissionOptions{}, "SELECT", withOption, "d"},
		{"grant with option", gosmo.VerbGrant, gosmo.PermissionOptions{WithGrantOption: true}, "SELECT", withOption, "d"},
		{"deny", gosmo.VerbDeny, gosmo.PermissionOptions{}, "SELECT", plain, "g"},
		{"revoke", gosmo.VerbRevoke, gosmo.PermissionOptions{}, "SELECT", plain, "g d"},
		{"deny refused", gosmo.VerbDeny, gosmo.PermissionOptions{}, "SELECT", withOption, ""},
		{"revoke refused", gosmo.VerbRevoke, gosmo.PermissionOptions{}, "SELECT", withOption, ""},
		{"deny cascade", gosmo.VerbDeny, cascade, "SELECT", withOption, "g w"},
		{"revoke cascade", gosmo.VerbRevoke, cascade, "SELECT", withOption, "g d w"},
		{"grant option only", gosmo.VerbRevoke, gosmo.PermissionOptions{GrantOptionOnly: true}, "SELECT", withOption, "w"},
		{"control", gosmo.VerbRevoke, cascade, "CONTROL", withOption, ""},
	} {
		got := strings.Join(slicex.Map(ColumnEntriesTaken(tc.verb, tc.opts, tc.perm, tc.entries),
			func(e *gosmo.ColumnPermissionEntry) string { return e.Column }), " ")
		if got != tc.want {
			t.Errorf("%s: took %q, want %q", tc.name, got, tc.want)
		}
	}

	taken := []*gosmo.ColumnPermissionEntry{plain[1], entry("e", gosmo.PermSelect, gosmo.PermissionDeny), plain[0]}
	for limit, want := range map[int]string{
		0: "DENY SELECT on [d], [e]; GRANT SELECT on [g]",
		1: "DENY SELECT on [d] and 1 more; GRANT SELECT on [g]",
	} {
		if got := ColumnEntriesText(taken, gosmo.PermissionOptions{}, limit); got != want {
			t.Errorf("limit %d: %q, want %q", limit, got, want)
		}
	}
	if got := ColumnEntriesText(withOption[3:], cascade, 0); got != "GRANT SELECT WITH GRANT OPTION on [w] (CASCADE: and from everyone it was granted on to)" {
		t.Errorf("with grant option: %q", got)
	}
	if got := ColumnEntriesText(withOption[3:], gosmo.PermissionOptions{GrantOptionOnly: true}, 0); got != "the grant option for SELECT on [w] (CASCADE: and from everyone it was granted on to)" {
		t.Errorf("grant option: %q", got)
	}
}
