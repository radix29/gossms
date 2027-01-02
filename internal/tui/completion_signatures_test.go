package tui

import (
	"strings"
	"testing"
)

func TestBuiltinSignaturesAreBuiltins(t *testing.T) {
	for name, sig := range builtinSignatures {
		if _, ok := completionBuiltins[name]; !ok {
			t.Errorf("%s has a signature but no builtinDefinitions row", name)
		}
		if sig.insert != "" && strings.Count(sig.insert, "|") != 1 {
			t.Errorf("%s: insert %q wants one | caret", name, sig.insert)
		}
	}
}

func TestBuiltinArgKindsAreBuiltins(t *testing.T) {
	for name := range builtinArgKinds {
		if _, ok := completionBuiltins[name]; !ok && name != "TOP" {
			t.Errorf("%s has argument kinds but no builtinDefinitions row", name)
		}
	}
}

func TestBuiltinHover(t *testing.T) {
	got := builtinHover("iif")
	for _, want := range []string{"IIF(condition, true_value, false_value)\n", "\n• condition: ", "\n• false_value: "} {
		if !strings.Contains(got, want) {
			t.Errorf("hover %q lacks %q", got, want)
		}
	}
	if !strings.Contains(builtinHover("TRIM"), "SQL Server 2022+") || builtinHover("Customers") != "" {
		t.Error("TRIM's hint lacks its version note, or a non-builtin has one")
	}
}
