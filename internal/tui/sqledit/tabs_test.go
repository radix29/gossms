package sqledit

import (
	"testing"

	"github.com/radix29/tuikit/controls/editor"
)

// Tabs in T-SQL's literals and quoted identifiers survive the editor; tabs laid
// out around them, and in comments, become spaces.
func TestConfiguredEditorKeepsDataTabs(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"code", "SELECT\t1;", "SELECT  1;"},
		{"literal", "\tSELECT\t'a\tb'\t;", "  SELECT  'a\tb'  ;"},
		{"doubled quote", "SELECT 'it''s\ta'\t+ N'\t'", "SELECT 'it''s\ta'  + N'\t'"},
		{"literal over lines", "SELECT '<r>\n\t<a/>\n</r>\t'\n\t, 1", "SELECT '<r>\n\t<a/>\n</r>\t'\n  , 1"},
		{"quoted identifiers", "SELECT [a\tb],\t\"c\td\"", "SELECT [a\tb],  \"c\td\""},
		{"comments", "--\tdon't\n\t/* it's\n\t*/\t1", "--  don't\n  /* it's\n  */  1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded := editor.NewEditor(nil)
			loaded.SetIndentWidth(2)
			Configure(loaded)
			loaded.SetText(tc.in)
			if got := loaded.Text(); got != tc.want {
				t.Errorf("SetText: Text() = %q, want %q", got, tc.want)
			}
			pasted := editor.NewEditor(nil)
			pasted.SetIndentWidth(2)
			Configure(pasted)
			pasted.Paste(tc.in)
			if got := pasted.Text(); got != tc.want {
				t.Errorf("Paste: Text() = %q, want %q", got, tc.want)
			}
		})
	}
}
