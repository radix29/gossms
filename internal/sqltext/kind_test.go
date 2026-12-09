package sqltext

import (
	"testing"

	"github.com/radix29/gokit/export"
)

// The mapping that replaced gossms's export.KindOf and isNumericType: the
// exact numbers stay JSON strings yet are exempt from formula neutralization.
func TestExportKind(t *testing.T) {
	for typ, want := range map[string]export.Kind{
		"int": export.KindNumber, "BIGINT": export.KindNumber, "smallint": export.KindNumber,
		"tinyint": export.KindNumber, "real": export.KindNumber, "float": export.KindNumber,
		"decimal(18,2)": export.KindDecimal, "numeric": export.KindDecimal,
		"money": export.KindDecimal, "smallmoney": export.KindDecimal,
		"bit": export.KindBool, "json": export.KindJSON,
		"nvarchar(max)": export.KindString, "datetime2(7)": export.KindString, "": export.KindString,
	} {
		if got := ExportKind(typ); got != want {
			t.Errorf("ExportKind(%q) = %v, want %v", typ, got, want)
		}
	}
	if ExportKinds(nil) != nil {
		t.Error("ExportKinds(nil) is not nil")
	}
	if got := ExportKinds([]string{"int", "varchar(5)"}); len(got) != 2 || !got[0].Numeric() || got[1].Numeric() {
		t.Errorf("ExportKinds = %v", got)
	}
}
