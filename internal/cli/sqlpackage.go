package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/radix29/gossms/internal/cli/audit"
	"github.com/radix29/gossms/internal/cli/output"
	"github.com/radix29/gossms/internal/cli/spec"
	"github.com/radix29/gossms/internal/cli/sqlpackage"
	"github.com/radix29/gossms/internal/version"
)

const sqlPackageName = "sqlpackage"

// newSQLPackageCommand is the entry of `gossms sqlpackage` in the tree, for help,
// the guide and the schema. Main hands the command line to runSQLPackage before
// the ordinary parser sees it; Run is reached only when something precedes the
// command's name.
func newSQLPackageCommand() *spec.Command {
	return &spec.Command{
		Path:    []string{sqlPackageName},
		Summary: "Inspect DACPAC and BACPAC packages",
		Description: "Takes the command line of Microsoft's sqlpackage: /Name:value parameters, short names and " +
			"@file included. It reads no option of the other commands, so --output and the rest do not apply; " +
			"/OutputFormat:json gives the JSON envelope. /Action:Inspect checks a package offline (the checksum, every " +
			"row, every part) and shows what is in it; a damaged one is exit 1. " +
			"Run `gossms sqlpackage /?` for the actions and `gossms sqlpackage /Action:Inspect /?` for the parameters of one.",
		Args: []spec.Arg{{Name: "parameter", Help: "A parameter of sqlpackage", Format: "/Name:value", Repeat: true}},
		// Of the actions there are. One that writes sets Invocation.Audit.Class.
		Class:    spec.ClassRead,
		Examples: sqlpackage.Examples,
		Run: func(context.Context, *spec.Invocation) (*output.Result, error) {
			return nil, output.NewError(output.CodeUsageError, "sqlpackage takes no option before its name",
				"Write `gossms sqlpackage` first; its own parameters follow.")
		},
	}
}

func sqlPackageCommand(tree *spec.Tree) *spec.Command { return tree.Lookup([]string{sqlPackageName}) }

// runSQLPackage is run for the words after "sqlpackage". Its answer is not cut to
// --max-rows and its like, which cannot be given here.
func runSQLPackage(ctx context.Context, tree *spec.Tree, argv []string, env Env) int {
	cmd := sqlPackageCommand(tree)
	req, err := sqlpackage.Read(argv, sqlpackage.Env{Stdin: env.Stdin, Getenv: env.Getenv, ReadFile: env.ReadFile})
	setLog(req.Diagnostics(), env)
	o := output.Options{Format: req.Format(), Quiet: req.Quiet(), NullText: output.DefaultNullText, Terminal: env.StdoutIsTerminal}
	for _, name := range req.Secrets {
		hint := ""
		if name == "SourcePassword" || name == "TargetPassword" {
			hint = fmt.Sprintf(" Use /%sEnv: or /%sStdin.", name, name)
		}
		fmt.Fprintf(env.Stderr, "gossms: warning: /%s is a secret written in clear: process lists and shell history show it.%s\n", name, hint)
	}
	switch {
	case err != nil:
		e, ok := errors.AsType[*output.Error](err)
		if !ok {
			e = output.NewError(output.CodeUsageError, err.Error(), "")
		}
		return finish(env, &output.Result{Command: cmd.Name(), Errors: []*output.Error{e}}, o, nil)
	case req.Version, req.Help:
		text := sqlpackage.Help(req.Action)
		if req.Version {
			text = version.Version + "\n"
		}
		if _, err := fmt.Fprint(env.Stdout, text); err != nil {
			fmt.Fprintf(env.Stderr, "gossms: %s: writing output: %v\n", output.CodeGeneralError, err)
			return 1
		}
		return 0
	}
	inv := &spec.Invocation{Command: cmd, Args: req.AuditArgs(), Values: map[string]any{}, Given: map[string]bool{}}
	if env.AuditPath != "" {
		inv.Audit.Check = func() error { return audit.Check(env.AuditPath) }
	}
	return execute(ctx, tree, inv, env, o, req.Diagnostics(), func(ctx context.Context, _ *spec.Invocation) (*output.Result, error) {
		return sqlpackage.Run(ctx, req)
	})
}
