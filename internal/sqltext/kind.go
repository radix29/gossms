package sqltext

import (
	"strings"

	"github.com/radix29/gokit/export"
)

// ExportKind is the export.Kind of a column of SQL Server type t ("int",
// "decimal(18,2)"): how JSON writes its cells, and whether CSV/TSV formula
// neutralization leaves them alone. decimal, numeric, money and smallmoney
// are KindDecimal — numbers, but JSON strings, since most JSON parsers would
// read them as a float and lose digits. "json" is SQL Server's json type, and
// the type the command line gives a column of JSON documents (an event's
// fields). Any other type is KindString.
func ExportKind(t string) export.Kind {
	base, _, _ := strings.Cut(strings.ToLower(t), "(")
	switch base {
	case "int", "bigint", "smallint", "tinyint", "real", "float":
		return export.KindNumber
	case "decimal", "numeric", "money", "smallmoney":
		return export.KindDecimal
	case "bit":
		return export.KindBool
	case "json":
		return export.KindJSON
	}
	return export.KindString
}

// ExportKinds is ExportKind over a set's declared column types (nil for nil).
func ExportKinds(types []string) []export.Kind {
	if types == nil {
		return nil
	}
	kinds := make([]export.Kind, len(types))
	for i, t := range types {
		kinds[i] = ExportKind(t)
	}
	return kinds
}
