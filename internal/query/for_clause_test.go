package query

import "testing"

// A top-level FOR JSON / FOR XML result's chunk rows are one value; the same
// rows under any other name are not.
func TestForClauseValueJoinsChunks(t *testing.T) {
	for _, c := range []struct {
		column    string
		ok, isXML bool
	}{
		{"JSON_F52E2B61-18A1-11d1-B105-00805F49916B", true, false},
		{"xml_f52e2b61-18a1-11d1-b105-00805f49916b", true, true},
		{"doc", false, false},
	} {
		rs := ResultSet{Columns: []string{c.column}, Rows: [][]string{{`[{"a":`}, {`1}]`}}}
		if got, isXML, ok := ForClauseValue(rs); ok != c.ok || isXML != c.isXML || ok && got != `[{"a":1}]` {
			t.Errorf("%s: %q, %v, %v", c.column, got, isXML, ok)
		}
	}
}
