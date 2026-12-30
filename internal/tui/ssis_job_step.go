package tui

import (
	"fmt"
	"strconv"
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/sqltext"
)

// ssis_job_step.go is the command of an Agent job step that runs a package of
// the catalog: dtexec's arguments, as SSMS writes them.

// ssisSubsystem is msdb's name for the step's type.
const ssisSubsystem = "SSIS"

// ssisJobCommand is the command of a step that starts req on server. Agent
// splits it into arguments itself, so each is quoted twice.
func ssisJobCommand(server string, n nodeData, req gosmo.SSISExecuteRequest) (string, error) {
	quoted := func(what, s string) (string, error) {
		// There is no spelling of these that reaches dtexec whole: a quote ends the
		// argument, and so does the one a final backslash escapes.
		if strings.ContainsAny(s, "\"\r\n") || strings.HasSuffix(s, `\`) {
			return "", fmt.Errorf("%s cannot go in a job step's command: it has a quotation mark, a line break or a final backslash. Set it on the project instead", what)
		}
		return `"\"` + s + `\""`, nil
	}
	path, err := quoted("the package's path", `\`+gosmo.SSISCatalogName+`\`+n.SSISFolder+`\`+n.SSISProject+`\`+req.Package)
	if err != nil {
		return "", err
	}
	srv, err := quoted("the server's name", server)
	if err != nil {
		return "", err
	}
	parts := []string{"/ISSERVER " + path, "/SERVER " + srv}
	if req.Use32Bit {
		parts = append(parts, "/X86")
	}
	if req.ReferenceID != 0 {
		parts = append(parts, "/ENVREFERENCE "+strconv.FormatInt(req.ReferenceID, 10))
	}
	option := func(name, value string) { parts = append(parts, `/Par "\"$ServerOption::`+name+`\"";`+value) }
	for _, p := range req.Parameters {
		if p.Sensitive {
			return "", fmt.Errorf("%s is sensitive, and a job step's command is stored in the clear. Set it on the project, or bind it to an environment variable", p.Name)
		}
		name := p.Name
		if p.Project {
			name = "$Project::" + name
		}
		text := p.Value
		if b, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(text))); p.DataType == "Boolean" && err == nil {
			text = "False" // dtexec reads no other spelling, 1 and 0 included
			if b {
				text = "True"
			}
		}
		value, err := quoted(p.Name, text)
		if err != nil {
			return "", err
		}
		if p.DataType != "String" {
			name += "(" + p.DataType + ")"
		}
		if name, err = quoted("the parameter's name", name); err != nil {
			return "", err
		}
		parts = append(parts, "/Par "+name+";"+value)
	}
	if req.LoggingLevel != nil {
		option("LOGGING_LEVEL(Int16)", strconv.Itoa(int(*req.LoggingLevel)))
	}
	if req.DumpOnError {
		option("DUMP_ON_ERROR(Boolean)", "True")
	}
	// The step waits for the package and fails with it.
	option("SYNCHRONIZED(Boolean)", "True")
	command := strings.Join(append(parts, "/CALLERINFO SQLAGENT /REPORTING E"), " ")
	// The step dialog warns of it on other types, but opens this one read-only.
	if sqltext.AgentTokenWarning(command) != "" {
		return "", fmt.Errorf("a value or a name has a $(, which Agent takes for a job token, and it won't start the step. Set the value on the project instead")
	}
	return command, nil
}
