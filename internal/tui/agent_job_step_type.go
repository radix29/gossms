package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
)

// agent_job_step_type.go is what a job step's type (msdb's subsystem) decides:
// which types the step dialog edits, what they are called, and the proxies a step
// of each can run as.

const (
	tsqlSubsystem       = "TSQL"
	cmdExecSubsystem    = "CmdExec"
	powerShellSubsystem = "PowerShell"
)

// editableSubsystems are the types the step dialog has the fields for; others
// open read-only (see jobStepEdit.editable).
var editableSubsystems = []string{cmdExecSubsystem, powerShellSubsystem, tsqlSubsystem}

// jobStepSubsystemNames are SSMS's names for the subsystems in its Type list; one
// not listed shows as msdb spells it.
var jobStepSubsystemNames = map[string]string{
	tsqlSubsystem:       "Transact-SQL script (T-SQL)",
	cmdExecSubsystem:    "Operating system (CmdExec)",
	powerShellSubsystem: "PowerShell",
	ssisSubsystem:       "SQL Server Integration Services Package",
}

func jobStepTypeName(subsystem string) string {
	if n, ok := jobStepSubsystemNames[subsystem]; ok {
		return n
	}
	return subsystem
}

// canonicalSubsystem is subsystem as spelled here: msdb takes it in any case and
// stores it as given.
func canonicalSubsystem(subsystem string) string {
	for _, s := range editableSubsystems {
		if strings.EqualFold(s, subsystem) {
			return s
		}
	}
	return subsystem
}

// jobStepProxy is the proxy a step runs as; the zero value is none, the Agent
// service account.
type jobStepProxy struct {
	name string
	// hiddenID is the id of one whose name the login may not see (gosmo
	// JobStep.HasHiddenProxy), 0 for any other.
	hiddenID int
}

func (p jobStepProxy) String() string {
	switch {
	case p.hiddenID != 0:
		return fmt.Sprintf("Proxy %d (not granted to this login)", p.hiddenID)
	case p.name == "":
		return agentServiceAccountItem
	}
	return p.name
}

// jobStepTypes is what the step dialog offers on one server.
type jobStepTypes struct {
	offered []string            // subsystems a step can be given
	proxies map[string][]string // subsystem → names of its proxies
}

// loadJobStepTypes reads the proxies. A login msdb lets see none (outside the
// Agent roles) is offered none, not refused the page.
//
// On Linux only T-SQL is offered: msdb there takes a CmdExec or PowerShell step,
// but Agent has no such subsystem (sp_enum_sqlagent_subsystems, 17.0) to run it.
func loadJobStepTypes(ctx context.Context, sc *db.ServerConn) (jobStepTypes, error) {
	if info := sc.Server.Info(); info != nil && info.Platform == "Linux" {
		return jobStepTypes{offered: []string{tsqlSubsystem}}, nil
	}
	t := jobStepTypes{offered: editableSubsystems, proxies: map[string][]string{}}
	// Not offered as a type, SSIS comes with a step made from a package.
	for _, s := range append(slices.Clone(editableSubsystems), ssisSubsystem) {
		if s == tsqlSubsystem {
			continue // takes no proxy
		}
		proxies, err := sc.Server.AgentProxies(ctx, s)
		if gosmo.IsPermissionDenied(err) {
			return t, nil
		}
		if err != nil {
			return jobStepTypes{}, err
		}
		t.proxies[s] = slicex.Map(proxies, func(p *gosmo.AgentProxy) string { return p.Name })
	}
	return t, nil
}

// choices is the Type list for a step now of the type current.
func (t jobStepTypes) choices(current string) []string {
	if slices.Contains(t.offered, current) {
		return t.offered
	}
	return append(slices.Clone(t.offered), current)
}

// jobStepFlagsFor carries a step's flags over to another type. msdb refuses 4
// outside T-SQL and 64 outside CmdExec. 4 and 32 both put the step's output in
// the job history, 4 being T-SQL's spelling of it.
func jobStepFlagsFor(flags int, from, to string) int {
	const (
		tsqlHistory = 4
		allHistory  = 32
		cmdExecKill = 64
	)
	if from == to {
		return flags
	}
	if to != cmdExecSubsystem {
		flags &^= cmdExecKill
	}
	switch {
	case to != tsqlSubsystem && flags&tsqlHistory != 0:
		flags = flags&^tsqlHistory | allHistory
	case to == tsqlSubsystem && flags&allHistory != 0:
		flags = flags&^allHistory | tsqlHistory
	}
	return flags
}
