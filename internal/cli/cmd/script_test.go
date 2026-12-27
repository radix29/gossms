package cmd

import (
	"fmt"
	"strings"
	"testing"

	mssql "github.com/microsoft/go-mssqldb"
	"github.com/radix29/gossms/internal/cli/output"
)

// TestScriptErrorHintNamesTheOperation: a refused read is of the object's own
// definition for script object/db, but of one of many catalog reads for script
// db --objects, so that hint must not appear there.
func TestScriptErrorHintNamesTheOperation(t *testing.T) {
	denied := fmt.Errorf("gosmo: read: %w", mssql.Error{Number: 229, Class: 14,
		Message: "The SELECT permission was denied on the object 'sql_modules'"})

	e := scriptError(denied, "[app]", false)
	if e.Code != output.CodePermissionDenied || !strings.Contains(e.Hint, "Scripting [app] reads its definition") {
		t.Errorf("single script: %s, hint %q", e.Code, e.Hint)
	}
	e = scriptError(denied, "[app]", true)
	if e.Code != output.CodePermissionDenied || strings.Contains(e.Hint, "its definition") ||
		!strings.Contains(e.Hint, "the message names the object") {
		t.Errorf("objects script: %s, hint %q", e.Code, e.Hint)
	}
}
