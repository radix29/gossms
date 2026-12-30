package sqltext

import (
	"fmt"
	"regexp"
	"strings"
)

// agentTokenMacro is the one form of $( Agent accepts in a job step: a token
// inside an escape macro, in capitals.
var agentTokenMacro = regexp.MustCompile(`^\$\(ESCAPE_(?:SQUOTE|DQUOTE|RBRACKET|NONE)\(`)

// AgentTokenWarning says why SQL Server Agent will not start a job step with this
// command, or is "": it holds a $( that opens no escape macro. That is any
// PowerShell subexpression, and a bare token such as $(DATE) too. msdb stores the
// step without a word.
//
// Agent looks for tokens before the step's own language sees the text, with one
// scanner for T-SQL, CmdExec and PowerShell steps alike (17.0, 2026-12-30, the
// cases in the test); an SSIS step is refused for a $( too. It skips -- and /* */ comments but not strings or quoted
// names, which only hide a comment's opening; so a PowerShell # comment is no
// shelter, and an apostrophe in one opens a string. It is not Next's lexer: a
// block comment does not nest, and a CR alone does not end a line comment.
func AgentTokenWarning(command string) string {
	closer := byte(0) // of the string or quoted name being read
	for i := 0; i < len(command); i++ {
		rest := command[i:]
		if strings.HasPrefix(rest, "$(") && !agentTokenMacro.MatchString(rest) {
			return fmt.Sprintf("Line %d: Agent takes $( for a job token and won't start the step. Avoid it; write a token as $(ESCAPE_NONE(DATE)).",
				1+strings.Count(command[:i], "\n"))
		}
		if closer != 0 {
			if rest[0] == closer {
				if len(rest) > 1 && rest[1] == closer {
					i++ // doubled: one inside
				} else {
					closer = 0
				}
			}
			continue
		}
		end := ""
		switch {
		case rest[0] == '\'' || rest[0] == '"':
			closer = rest[0]
		case rest[0] == '[':
			closer = ']'
		case strings.HasPrefix(rest, "--"):
			end = "\n"
		case strings.HasPrefix(rest, "/*"):
			end = "*/"
		}
		if end != "" {
			n := strings.Index(rest[2:], end)
			if n < 0 {
				return ""
			}
			i += 2 + n + len(end) - 1
		}
	}
	return ""
}
