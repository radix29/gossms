package sqltext

import (
	"fmt"
	"strings"
	"testing"
)

// Each case is a step Agent 17.0 ran (line 0) or refused to start, naming that
// line.
func TestAgentTokenWarning(t *testing.T) {
	for _, tc := range []struct {
		command string
		line    int
	}{
		{"", 0},
		// PowerShell.
		{"@(1)", 0}, {`"$ (1+1)"`, 0}, {`"$(ESCAPE_NONE(DATE))"`, 0}, {`"$(ESCAPE_SQUOTE(JOBNAME))"`, 0},
		{`"$(1+1)"`, 1}, {"'$(1+1)'", 1}, {"# $(1+1)\n1", 1}, {"\"`$(1+1)\"", 1}, {`"$(DATE)"`, 1}, {`"$( DATE )"`, 1},
		{`"$(escape_none(DATE))"`, 1}, {`"$("`, 1}, {"<# $(1) #>", 1}, {"# -- $(1)", 0},
		{"# it's\n# -- $(1)", 2}, {"# \"a\n# -- $(1)\n#\"", 2}, {"# '$(ESCAPE_NONE(DATE))' -- $(1)", 0},
		// T-SQL.
		{"SELECT '$(1+1)'", 1}, {"SELECT '$(DATE)'", 1}, {"PRINT '$(ESCAPE_NONE(DATE))'", 0},
		{"SELECT 1 -- $(1+1)", 0}, {"SELECT 1 /* $(1+1) */", 0}, {"SELECT '-- $(1+1)'", 1}, {"SELECT 1 AS [--$(1)]", 1},
		{`SELECT 1 AS "--$(1)"`, 1}, {"SELECT 1 /* -- */, '$(1)'", 1}, {"SELECT 1 --x\nSELECT '$(1)'", 2},
		{"SELECT 1 -- a\r\nSELECT '$(1)'", 2}, {"SELECT 1 --x\rSELECT '$(1)'", 0}, {"SELECT 1 /* a\n-- $(1)\n*/", 0},
		{"SELECT 1 /* /* */ $(1) */", 1}, {"SELECT 1 /*/ $(1) */", 0}, {"SELECT 'it''s -- $(1)'", 1},
		{"SELECT 1 -- it's\nSELECT 1 --$(1)", 0}, {"SELECT 1 /* it's */ --$(1)", 0}, {"SELECT 1 AS [it's] --$(1)", 0},
		{"SELECT 1 AS [a]]--$(1)]", 1}, {"SELECT ']' --$(1)", 0}, {"SELECT '\n-- $(1)'", 2},
		// CmdExec.
		{"cmd /c echo $(1+1)", 1}, {"cmd /c rem $(1+1)", 1}, {"cmd /c echo $(ESCAPE_NONE(DATE))", 0},
		{"cmd /c echo -- $(1+1)", 0}, {"cmd /c echo a--$(1)", 0}, {"cmd /c echo - - $(1)", 1}, {"cmd /c echo /* $(1)", 0},
		{"cmd /c echo it's -- $(1)", 1}, {`cmd /c echo "it's" -- $(1)`, 0}, {`cmd /c echo 'a"' -- $(1)`, 0},
		{"cmd /c echo [a -- $(1)", 1}, {"cmd /c echo ] -- $(1)", 0}, {"cmd /c echo ' /* $(1) */", 1},
	} {
		got := AgentTokenWarning(tc.command)
		if (got != "") != (tc.line > 0) || tc.line > 0 && !strings.HasPrefix(got, fmt.Sprintf("Line %d:", tc.line)) {
			t.Errorf("%q: %q, want line %d", tc.command, got, tc.line)
		}
	}
}
