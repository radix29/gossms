package tui

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"time"

	gosmo "github.com/radix29/gosmo"
	dbconn "github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/core"
)

// detail_browser_ssis.go is the Details pane for Integration Services Catalogs.
// The catalog's own is SSMS's Integration Services Dashboard.

// ssisDashboardPeriod is how far back the dashboard counts, as SSMS's does.
const ssisDashboardPeriod = 24 * time.Hour

// ssisDashboardFailures is the most failed executions the dashboard lists.
const ssisDashboardFailures = 10

// ssisCatalogDetail is the dashboard: how the last day's executions ended, what
// runs now, the last failures, and the catalog's settings.
func ssisCatalogDetail(ctx context.Context, sc *dbconn.ServerConn) ([]string, [][]string, error) {
	is := sc.Server.IntegrationServices()
	access, err := is.Access(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !access.Accessible {
		return propertyRows("Status", "SSISDB cannot be read by this login, or is not online")
	}
	c, err := is.Catalog(ctx)
	if err != nil {
		return nil, nil, err
	}
	runs, err := is.Executions(ctx, gosmo.SSISOperationFilter{Since: time.Now().Add(-ssisDashboardPeriod)})
	if err != nil {
		return nil, nil, err
	}
	active, err := is.Operations(ctx, gosmo.SSISOperationFilter{Statuses: ssisActiveStatuses})
	if err != nil {
		return nil, nil, err
	}
	pairs := []string{"Executions in the past 24 hours", strconv.Itoa(len(runs))}
	count := map[gosmo.SSISStatus]int{}
	for _, r := range runs {
		count[r.Status]++
	}
	for _, st := range []gosmo.SSISStatus{gosmo.SSISStatusSucceeded, gosmo.SSISStatusFailed, gosmo.SSISStatusRunning,
		gosmo.SSISStatusCreated, gosmo.SSISStatusPending, gosmo.SSISStatusStopping, gosmo.SSISStatusCanceled,
		gosmo.SSISStatusEndedUnexpectedly, gosmo.SSISStatusCompleted} {
		if count[st] > 0 {
			pairs = append(pairs, "  "+st.String(), strconv.Itoa(count[st]))
		}
	}
	pairs = append(pairs, "Active operations", strconv.Itoa(len(active)))
	listed := 0
	for _, r := range runs {
		if (r.Status == gosmo.SSISStatusFailed || r.Status == gosmo.SSISStatusEndedUnexpectedly) && listed < ssisDashboardFailures {
			listed++
			pairs = append(pairs, fmt.Sprintf("Failed execution %d", r.ExecutionID),
				fmt.Sprintf("%s\\%s\\%s, %s", r.Folder, r.Project, r.Package, dashIfZero(r.StartTime)))
		}
	}
	pairs = append(pairs,
		"Schema version", strconv.Itoa(c.SchemaVersion),
		"Schema build", c.SchemaBuild,
		"Encryption algorithm", c.EncryptionAlgorithm,
		"Default logging level", ssisLoggingText(c.LoggingLevel, c.CustomizedLoggingLevel),
		"Retention", ssisCleanupText(c.CleanupOperations, c.RetentionDays, "days"),
		"Versions kept per project", ssisCleanupText(c.CleanupVersions, c.MaxProjectVersions, "versions"))
	if access.SQLLogin {
		pairs = append(pairs, "Changes", ssisLoginRefusal)
	}
	return propertyRows(pairs...)
}

func ssisLoggingText(l gosmo.SSISLoggingLevel, customized string) string {
	if l == gosmo.SSISLoggingCustomized && customized != "" {
		return customized
	}
	return l.String()
}

func ssisCleanupText(on bool, n int, unit string) string {
	if !on {
		return fmt.Sprintf("not cleaned up (%d %s when on)", n, unit)
	}
	return fmt.Sprintf("%d %s", n, unit)
}

func ssisProjectsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	projects, err := ssisFolderOf(sc, node.data).Projects(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]string, 0, len(projects))
	for _, p := range projects {
		rows = append(rows, []string{p.Name, p.DeployedBy, dashIfZero(p.LastDeployedTime), p.Validation.String(), flattenLogText(p.Description)})
		n := ssisRow(node.data, NodeSSISProject, p.Name)
		n.SSISProject = p.Name
		*objs = append(*objs, n)
	}
	return []string{"Name", "Deployed by", "Last deployed", "Last validation", "Description"}, rows, nil
}

// ssisRow is a Details row's object: the node the tree has for it under parent.
func ssisRow(parent nodeData, t NodeType, name string) nodeData {
	return nodeData{Type: t, Name: name, SSISFolder: parent.SSISFolder, SSISProject: parent.SSISProject,
		SSISSQLLogin: parent.SSISSQLLogin, conn: parent.conn}
}

// ssisProjectDetail lists the project's packages.
func ssisProjectDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	packages, err := ssisProjectOf(sc, node.data).Packages(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]string, 0, len(packages))
	for _, k := range packages {
		rows = append(rows, []string{k.Name, yesNo(k.EntryPoint), ssisPackageVersion(k), k.Validation.String(), flattenLogText(k.Description)})
		*objs = append(*objs, ssisRow(node.data, NodeSSISPackage, k.Name))
	}
	return []string{"Name", "Entry point", "Version", "Last validation", "Description"}, rows, nil
}

func ssisPackageVersion(k *gosmo.SSISPackage) string {
	return fmt.Sprintf("%d.%d.%d", k.VersionMajor, k.VersionMinor, k.VersionBuild)
}

// ssisPackageRuns is how many of a package's executions its Details list.
const ssisPackageRuns = 20

// ssisPackageDetail is a package's properties and its last executions.
func ssisPackageDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	n := node.data
	packages, err := ssisProjectOf(sc, n).Packages(ctx)
	if err != nil {
		return nil, nil, err
	}
	pairs := []string{"Name", n.Name, "Project", n.SSISProject, "Folder", n.SSISFolder}
	for _, k := range packages {
		if k.Name == n.Name {
			pairs = append(pairs, "Description", flattenLogText(k.Description), "Entry point", yesNo(k.EntryPoint),
				"Version", ssisPackageVersion(k), "Last validation", k.Validation.String(), "Last validated", dashIfZero(k.LastValidationTime))
		}
	}
	runs, err := sc.Server.IntegrationServices().Executions(ctx, gosmo.SSISOperationFilter{
		Folder: n.SSISFolder, Project: n.SSISProject, Package: n.Name, Limit: ssisPackageRuns})
	if err != nil {
		return nil, nil, err
	}
	for _, r := range runs {
		text := r.Status.String() + ", " + dashIfZero(cmp.Or(r.StartTime, r.CreatedTime))
		if r.Status.Finished() && !r.StartTime.IsZero() && !r.EndTime.IsZero() {
			text += ", " + core.FormatClock(r.Duration(time.Time{}))
		}
		pairs = append(pairs, fmt.Sprintf("Execution %d", r.ExecutionID), text)
	}
	return propertyRows(pairs...)
}

func ssisEnvironmentsFolderDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode, objs *[]nodeData) ([]string, [][]string, error) {
	envs, err := ssisFolderOf(sc, node.data).Environments(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]string, 0, len(envs))
	for _, e := range envs {
		rows = append(rows, []string{e.Name, e.CreatedBy, dashIfZero(e.CreatedTime), flattenLogText(e.Description)})
		*objs = append(*objs, ssisRow(node.data, NodeSSISEnvironment, e.Name))
	}
	return []string{"Name", "Created by", "Created", "Description"}, rows, nil
}

// ssisSensitiveText stands for a value the catalog does not return.
const ssisSensitiveText = "******"

// ssisEnvironmentDetail lists an environment's variables.
func ssisEnvironmentDetail(ctx context.Context, sc *dbconn.ServerConn, node *explorerNode) ([]string, [][]string, error) {
	vars, err := ssisEnvironmentOf(sc, node.data).Variables(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows := make([][]string, 0, len(vars))
	for _, v := range vars {
		rows = append(rows, []string{v.Name, v.DataType, ssisValueText(v.Value, v.Sensitive), yesNo(v.Sensitive), flattenLogText(v.Description)})
	}
	return []string{"Variable", "Type", "Value", "Sensitive", "Description"}, rows, nil
}

func ssisValueText(v *string, sensitive bool) string {
	switch {
	case sensitive:
		return ssisSensitiveText
	case v == nil:
		return ""
	}
	return flattenLogText(*v)
}
