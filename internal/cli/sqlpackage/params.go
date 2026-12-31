// Package sqlpackage is `gossms sqlpackage`: the command line of Microsoft's
// sqlpackage (docs/cli.md § sqlpackage). Its syntax is not that of the other
// commands, so Read takes the place of internal/cli/args here.
//
// Where the syntax is Microsoft's, it is what sqlpackage 170.4.83.3 was seen to
// do, which is not in every point what its help says.
package sqlpackage

import (
	"slices"
	"strings"
)

// Action is an /Action, or a set of them in the tables of parameters and
// properties.
type Action int

const (
	Extract Action = 1 << iota
	Export
	Import
	Publish
	Script
	DeployReport
	DriftReport
	Inspect // ours
	Compare // ours

	deploys  = Publish | Script | DeployReport
	allProps = deploys | Extract | Export | Import
	inDB     = Extract | Export | deploys | Compare     // can have a source database
	outDB    = Import | deploys | DriftReport | Compare // can have a target database
	allDB    = inDB | outDB                             // everything that connects
	all      = allDB | Inspect
)

// actions is every action with what it does, in the order of help. run is nil
// until its step of docs/sqlpackage-plan.md is done: the reader knows its command
// line, and nothing else does.
var actions = []struct {
	action Action
	name   string
	help   string
	run    handler
}{
	{Extract, "Extract", "Write a database's schema to a DACPAC", nil},
	{Export, "Export", "Write a database's schema and data to a BACPAC", nil},
	{Import, "Import", "Create a database from a BACPAC", nil},
	{Publish, "Publish", "Bring a database to the schema of a DACPAC", nil},
	{Script, "Script", "Write the script that Publish would run", nil},
	{DeployReport, "DeployReport", "Report what Publish would change", nil},
	{DriftReport, "DriftReport", "Report what changed in a database since it was registered", nil},
	{Inspect, "Inspect", "Check a DACPAC or BACPAC and show what is in it, offline", inspect},
	{Compare, "Compare", "Compare two schemas", nil},
}

func (a Action) String() string {
	for _, x := range actions {
		if x.action == a {
			return x.name
		}
	}
	return ""
}

func (a Action) handler() handler {
	for _, x := range actions {
		if x.action == a {
			return x.run
		}
	}
	return nil
}

// actionNames is the names of the actions, of those that run or of all.
func actionNames(available bool) []string {
	var out []string
	for _, a := range actions {
		if !available || a.run != nil {
			out = append(out, a.name)
		}
	}
	return out
}

// kind is what a value is.
type kind int

const (
	text    kind = iota
	boolean      // True or False
	integer
	choice // one of values
)

// support is what gossms does with a parameter or property it knows.
type support int

const (
	supported support = iota
	later             // refused, but for its default: docs/sqlpackage-plan.md says when
	never             // the same, for good
	ignored           // accepted without effect, with a warning
)

type parameter struct {
	name, short string
	actions     Action
	kind        kind
	values      []string
	repeat      bool // may be given more than once; Properties and Variables only
	secret      bool // never in a message or a log
	support     support
	help        string
}

type property struct {
	name    string
	actions Action
	kind    kind
	values  []string
	def     string // empty when there is none
	repeat  bool
	support support
}

var encryptValues = []string{"Optional", "Mandatory", "Strict", "True", "False"}

// The names of parameters the code asks for.
const (
	paramAction       = "Action"
	paramDiagnostics  = "Diagnostics"
	paramOutputFormat = "OutputFormat"
	paramProperties   = "Properties"
	paramQuiet        = "Quiet"
	paramSourceFile   = "SourceFile"
	paramTargetFile   = "TargetFile"
	paramVariables    = "Variables"
)

// parameters is every parameter but /? and /version, which end the reading.
// Those without a short name are ours.
var parameters = []parameter{
	{name: paramAction, short: "a", actions: all, kind: choice, values: actionNames(false), help: "What to do"},
	{name: paramSourceFile, short: "sf", actions: Import | deploys | Inspect | Compare, help: "The package to read"},
	{name: "SourceServerName", short: "ssn", actions: inDB, help: "Server of the source database"},
	{name: "SourceDatabaseName", short: "sdn", actions: inDB, help: "The source database"},
	{name: "SourceUser", short: "su", actions: inDB, help: "SQL Server login for the source"},
	{name: "SourcePassword", short: "sp", actions: inDB, secret: true, help: "Its password; prefer one of the next two"},
	{name: "SourcePasswordEnv", actions: inDB, help: "Environment variable holding the source password"},
	{name: "SourcePasswordStdin", actions: inDB, kind: boolean, help: "Read the source password from stdin"},
	{name: "SourceProfile", actions: inDB, help: "Saved gossms connection to the source"},
	{name: "SourceConnectionString", short: "scs", actions: inDB, secret: true, help: "Connection string of the source, in place of the other source parameters"},
	{name: "SourceTimeout", short: "st", actions: inDB, kind: integer, help: "Connect timeout of the source, in seconds"},
	{name: "SourceEncryptConnection", short: "sec", actions: inDB, kind: choice, values: encryptValues, help: "Encryption of the source connection"},
	{name: "SourceTrustServerCertificate", short: "stsc", actions: inDB, kind: boolean, help: "Do not validate the certificate of the source server"},
	{name: "SourceHostNameInCertificate", short: "shnic", actions: inDB, help: "Host name the source server's certificate must name"},
	{name: paramTargetFile, short: "tf", actions: Extract | Export | Script | DeployReport | Compare, help: "The package to write, or to compare with"},
	{name: "TargetServerName", short: "tsn", actions: outDB, help: "Server of the target database"},
	{name: "TargetDatabaseName", short: "tdn", actions: outDB, help: "The target database"},
	{name: "TargetUser", short: "tu", actions: outDB, help: "SQL Server login for the target"},
	{name: "TargetPassword", short: "tp", actions: outDB, secret: true, help: "Its password; prefer one of the next two"},
	{name: "TargetPasswordEnv", actions: outDB, help: "Environment variable holding the target password"},
	{name: "TargetPasswordStdin", actions: outDB, kind: boolean, help: "Read the target password from stdin"},
	{name: "TargetProfile", actions: outDB, help: "Saved gossms connection to the target"},
	{name: "TargetConnectionString", short: "tcs", actions: outDB, secret: true, help: "Connection string of the target, in place of the other target parameters"},
	{name: "TargetTimeout", short: "tt", actions: outDB, kind: integer, help: "Connect timeout of the target, in seconds"},
	{name: "TargetEncryptConnection", short: "tec", actions: outDB, kind: choice, values: encryptValues, help: "Encryption of the target connection"},
	{name: "TargetTrustServerCertificate", short: "ttsc", actions: outDB, kind: boolean, help: "Do not validate the certificate of the target server"},
	{name: "TargetHostNameInCertificate", short: "thnic", actions: outDB, help: "Host name the target server's certificate must name"},
	{name: "AccessToken", short: "at", actions: allDB, secret: true, help: "Microsoft Entra access token"},
	{name: "TenantId", short: "tid", actions: allDB, help: "Microsoft Entra tenant"},
	{name: "UniversalAuthentication", short: "ua", actions: allDB, kind: boolean, support: later, help: "Interactive sign-in"},
	{name: paramProperties, short: "p", actions: allProps | Compare, repeat: true, help: "A property of the action, as Name=Value"},
	{name: paramVariables, short: "v", actions: deploys, repeat: true, help: "A SQLCMD variable, as Name=Value"},
	{name: "Profile", short: "pr", actions: deploys, help: "Publish profile: a file of properties and variables"},
	{name: "ModelFilePath", short: "mfp", actions: deploys | Import, help: "A model.xml to use in place of the package's"},
	{name: "ReferencePaths", short: "rp", actions: deploys, support: later, help: "Folders of referenced packages"},
	{name: "OutputPath", short: "op", actions: Script | DeployReport | DriftReport, help: "The file to write"},
	{name: "DeployScriptPath", short: "dsp", actions: Publish | Script, help: "Write the script here too"},
	{name: "DeployReportPath", short: "drp", actions: Publish | Script, help: "Write the report here too"},
	{name: "OverwriteFiles", short: "of", actions: allDB &^ Import, kind: boolean, help: "Replace existing files (default True)"},
	{name: "ConfirmDatabase", actions: Publish, help: "The name of the database that CreateNewDatabase=True replaces"},
	{name: "MaxParallelism", short: "mp", actions: allDB, kind: integer, help: "How many things to do at once (default 8)"},
	{name: paramOutputFormat, actions: all, kind: choice, values: []string{"text", "json"}, help: "Format of the answer (default text)"},
	{name: paramQuiet, short: "q", actions: all, kind: boolean, help: "Leave out the header of a text answer"},
	{name: paramDiagnostics, short: "d", actions: all, kind: boolean, help: "Diagnostic logging to stderr"},
	{name: "DiagnosticsFile", short: "df", actions: allDB, help: "Write the diagnostic log to this file"},
	{name: "DiagnosticsLevel", short: "dl", actions: allDB, kind: choice, values: []string{"None", "Off", "Critical", "Error", "Warning", "Information", "Verbose"}, help: "What the diagnostic log has"},
	{name: "DiagnosticsPackageFile", short: "dpf", actions: Publish | Import, support: never, help: "Microsoft's support package"},
	{name: "AzureCloudConfig", short: "acc", actions: allDB, support: later, help: "Endpoints of a sovereign cloud"},
	{name: "AzureKeyVaultAuthMethod", short: "akv", actions: Publish, support: later, help: "Sign-in to Azure Key Vault"},
	{name: "ClientId", short: "cid", actions: Publish, support: later, help: "Client of the Azure Key Vault sign-in"},
	{name: "Secret", short: "secr", actions: Publish, secret: true, support: later, help: "Secret of the Azure Key Vault sign-in"},
	{name: "ThreadMaxStackSize", short: "tmss", actions: all, kind: integer, support: ignored, help: "A .NET setting"},
}

func findParameter(name string) *parameter {
	i := slices.IndexFunc(parameters, func(p parameter) bool {
		return strings.EqualFold(p.name, name) || p.short != "" && strings.EqualFold(p.short, name)
	})
	if i < 0 {
		return nil
	}
	return &parameters[i]
}

func findProperty(a Action, name string) *property {
	i := slices.IndexFunc(properties, func(p property) bool { return p.actions&a != 0 && strings.EqualFold(p.name, name) })
	if i < 0 {
		return nil
	}
	return &properties[i]
}

// parse checks a value and gives it in the spelling of the table.
func (k kind) parse(value string, values []string) (string, bool) {
	switch k {
	case boolean:
		values = []string{"True", "False"}
	case integer:
		return value, isInteger(value)
	case text:
		return value, true
	}
	i := slices.IndexFunc(values, func(v string) bool { return strings.EqualFold(v, value) })
	if i < 0 {
		return "", false
	}
	return values[i], true
}

// want says what values there are.
func (k kind) want(values []string) string {
	switch k {
	case boolean:
		return "True or False"
	case integer:
		return "a whole number"
	}
	return "one of " + strings.Join(values, ", ")
}
