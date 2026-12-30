package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/dialogs"
)

// ssis_job_step.go is the command of an Agent job step that runs a package of
// the catalog: dtexec's arguments, as SSMS writes them. The step dialog makes one
// from a package picked here (chooseSSISPackage).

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
	// The step dialog only warns of it, in a command someone typed; one made here
	// would never have run.
	if sqltext.AgentTokenWarning(command) != "" {
		return "", fmt.Errorf("a value or a name has a $(, which Agent takes for a job token, and it won't start the step. Set the value on the project instead")
	}
	return command, nil
}

// SSISPackagesDialog lists the catalog's packages for a job step to run one.
type SSISPackagesDialog struct {
	*dialogs.ListDialog
	packages []nodeData
	pick     func(nodeData)
}

// NewSSISPackagesDialog creates the dialog.
func NewSSISPackagesDialog(*App) *SSISPackagesDialog {
	d := &SSISPackagesDialog{}
	d.ListDialog = dialogs.NewListDialog(dialogs.ListDialogSpec{
		Title: "Choose Package", W: 100, H: 24,
		Buttons: []string{"Next...", "Cancel"},
		Empty:   "(no packages)",
		Count:   func() int { return len(d.packages) },
		Item: func(i int) string {
			n := d.packages[i]
			return n.SSISFolder + `\` + n.SSISProject + `\` + n.Name
		},
		OnButton: func(_, sel int) bool {
			if sel < 0 {
				return false
			}
			d.Hide() // before the next dialog opens
			d.pick(d.packages[sel])
			return true
		},
	})
	return d
}

// chooseSSISPackage asks for a package of sc's catalog, then for how to run it
// (Execute Package's options), and hands use the job step command for that.
// refuse takes why there is nothing to choose from.
func (a *App) chooseSSISPackage(sc *db.ServerConn, refuse, use func(string)) {
	if !a.requireConn(sc) {
		return
	}
	var packages []nodeData
	a.runWithProgress(progressJob{title: "Choose Package", message: "Reading the catalog's packages...", what: "listing catalog packages", sc: sc, timeout: childFetchTimeout},
		func(ctx context.Context, _ progressReport) error {
			is := sc.Server.IntegrationServices()
			access, err := is.Access(ctx)
			switch {
			case err != nil:
				return err
			case !access.Exists:
				return errors.New("this server has no SSISDB catalog. For a package in a file, type dtexec's arguments as the command")
			case !access.Online:
				return errors.New("SSISDB is not online")
			case !access.Accessible:
				return errors.New("this login has no user in SSISDB")
			}
			ks, err := is.Packages(ctx)
			packages = slicex.Map(ks, func(k *gosmo.SSISPackage) nodeData {
				return nodeData{Type: NodeSSISPackage, Name: k.Name, SSISProject: k.Project().Name, SSISFolder: k.Project().Folder().Name}
			})
			return err
		},
		func(err error, cancelled bool) {
			switch {
			case cancelled:
			case err != nil:
				refuse(fmt.Sprintf("No package to choose: %v", withPermissionAdvice(err)))
			default:
				d := a.ssisPackagesDialog()
				d.packages = packages
				d.pick = func(n nodeData) { a.showSSISStepDialog(sc, n, use) }
				d.Show()
			}
		})
}
