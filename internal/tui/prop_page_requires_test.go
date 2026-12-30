package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/radix29/gossms/internal/db"
)

// propPageSets is every Properties dialog's page set, named as the user would
// name the dialog. It exists so the tests below can ask the same question of
// all of them at once — "does this page say what its writes need?" — which is
// the only form in which withRequires's promise is enforceable. A dialog absent
// from here is checked by nothing, so propPageConstructors pins the list.
func propPageSets(sc *db.ServerConn, d *PropDialog) map[string][]propPage {
	return map[string][]propPage{
		"Server":                       serverPropPages(sc),
		"Database":                     databasePropPages(sc, "HealthClinic"),
		"Login":                        loginPropPages(d, sc, "sa"),
		"Server Role":                  serverRolePropPages(sc, "sysadmin"),
		"Credential":                   credentialPropPages(sc, "app_cred"),
		"Backup Device":                backupDevicePropPages(sc, "NightlyDev"),
		"Audit":                        auditPropPages(sc, "HIPAA"),
		"Server Audit Specification":   serverAuditSpecificationPropPages(sc, "HIPAA_spec"),
		"Database Audit Specification": databaseAuditSpecificationPropPages(sc, "HealthClinic", "HIPAA_spec"),
		"Database Scoped Credential":   databaseScopedCredentialPropPages(sc, "HealthClinic", "app_cred"),
		"Server Trigger":               serverTriggerPropPages(sc, "ddl_audit"),
		"Database Trigger":             databaseTriggerPropPages(sc, "HealthClinic", "ddl_audit"),
		"Endpoint":                     endpointPropPages(sc, "AGEP"),
		"User":                         userPropPages(d, sc, "HealthClinic", "dbo"),
		"Database Role":                rolePropPages(d, sc, "HealthClinic", "db_owner"),
		"Application Role":             applicationRolePropPages(d, sc, "HealthClinic", "app"),
		"Sequence":                     sequencePropPages(sc, "HealthClinic", "dbo", "OrderNo"),
		"Schema":                       schemaPropPages(sc, "HealthClinic", "dbo"),
		"Table":                        tablePropPages(sc, "HealthClinic", "dbo", "Patient"),
		"Index":                        indexPropPages(d, sc, "HealthClinic", "dbo", "Patient", "IX_Patient", false),
		"Statistic":                    statisticPropPages(d, sc, "HealthClinic", "dbo", "Patient", "ST_Patient", false),
		"Key":                          keyPropPages(d, sc, "HealthClinic", "dbo", "Patient", "PK_Patient"),
		"Foreign Key":                  fkPropPages(sc, "HealthClinic", "dbo", "Patient", "FK_Patient"),
		"Partition Function":           partitionFunctionPropPages(sc, "HealthClinic", "pf"),
		"Partition Scheme":             partitionSchemePropPages(sc, "HealthClinic", "ps"),
		"Security Policy":              securityPolicyPropPages(sc, "HealthClinic", "dbo", "pol"),
		"Column Master Key":            columnMasterKeyPropPages(sc, "HealthClinic", "CMK1"),
		"Column Encryption Key":        columnEncryptionKeyPropPages(sc, "HealthClinic", "CEK1"),
		"Availability Group":           agPropPages(sc, "ag1"),
		"Resource Governor":            rgPropPages(d, sc, rgFocus{}),
		"Database Mail":                databaseMailPropPages(d, sc),
		"AG Listener":                  agListenerPropPages(sc, "ag1", "listener"),
		"SQL Server Agent":             agentPropPages(sc),
		"Job":                          jobPropPages(d, sc, "nightly"),
		"Alert":                        alertPropPages(sc, "alert1"),
		"Operator":                     operatorPropPages(sc, "oncall"),
		"Schedule":                     schedulePropPages(sc, agentScheduleID, "nightly"),
		"User-Defined Data Type":       userDefinedDataTypePropPages(sc, "HealthClinic", "dbo", "Phone"),
		"User-Defined Table Type":      userDefinedTableTypePropPages(sc, "HealthClinic", "dbo", "IdList"),
		"User-Defined Type":            clrTypePropPages(sc, "HealthClinic", "dbo", "Geo"),
		"XML Schema Collection":        xmlSchemaCollectionPropPages(sc, "HealthClinic", "dbo", "Claims"),
		"Assembly":                     assemblyPropPages(sc, "HealthClinic", "GeoUtils"),
		"Rule":                         rulePropPages(sc, "HealthClinic", "dbo", "PhoneRule"),
		"Default":                      defaultPropPages(sc, "HealthClinic", "dbo", "TodayDefault"),
		"Plan Guide":                   planGuidePropPages(sc, "HealthClinic", "pg_reports", "dbo", "GetClaims"),
		"Message Type":                 messageTypePropPages(sc, "HealthClinic", "//claims/Submit"),
		"Contract":                     contractPropPages(sc, "HealthClinic", "//claims/Contract"),
		"Certificate":                  certificatePropPages(sc, "HealthClinic", "claims_cert"),
		"Asymmetric Key":               asymmetricKeyPropPages(sc, "HealthClinic", "claims_key"),
		"Symmetric Key":                symmetricKeyPropPages(sc, "HealthClinic", "claims_symkey"),
		"Database Master Key":          masterKeyPropPages(sc, "HealthClinic"),
		"Queue":                        brokerQueuePropPages(sc, "HealthClinic", "dbo", "ClaimQueue"),
		"Service":                      brokerServicePropPages(sc, "HealthClinic", "//claims/Service"),
		"Route":                        routePropPages(sc, "HealthClinic", "ClaimRoute"),
		"Remote Service Binding":       remoteServiceBindingPropPages(sc, "HealthClinic", "ClaimBinding"),
		"Broker Priority":              brokerPriorityPropPages(sc, "HealthClinic", "ClaimPriority"),
		"External Data Source":         externalDataSourcePropPages(sc, "HealthClinic", "HadoopCluster"),
		"External File Format":         externalFileFormatPropPages(sc, "HealthClinic", "CsvFormat"),
		"External Library":             externalLibraryPropPages(sc, "HealthClinic", "ggplot2"),
		"Database Snapshot":            databaseSnapshotPropPages(sc, "HealthClinic_snapshot"),
		"Event Session":                eventSessionPropPages(d, sc, xeScope{}, "gossms_trace"),
		"Publication":                  publicationPropPages(sc, "HealthClinic", "claims_pub"),
		"Subscription":                 localSubscriptionPropPages(sc, "HealthClinic", "PUB1", "claims", "claims_pub"),
		"Full-Text Catalog":            fullTextCatalogPropPages(sc, "HealthClinic", "ftc"),
		"Policy Management":            policyManagementPropPages(sc),
		"SSIS Catalog":                 ssisCatalogPropPages(sc),
		"SSIS Folder":                  ssisFolderPropPages(sc, nodeData{SSISFolder: "f"}),
		"SSIS Project":                 ssisProjectPropPages(sc, nodeData{SSISFolder: "f", SSISProject: "p"}),
		"SSIS Environment":             ssisEnvironmentPropPages(sc, nodeData{SSISFolder: "f", Name: "e"}),
		"Policy Categories":            policyCategoryPropPages(sc),
		"Policy":                       policyPropPages(sc, "no_autoclose"),
		"Policy Condition":             policyConditionPropPages(sc, "autoclose_off"),
		"Policy Facet":                 policyFacetPropPages(sc, "IDatabaseOptions"),
		"Full-Text Stoplist":           fullTextStoplistPropPages(sc, "HealthClinic", "sl"),
		"Search Property List":         searchPropertyListPropPages(sc, "HealthClinic", "spl"),
		"Full-Text Index":              fullTextIndexPropPages(sc, "HealthClinic", "dbo", "Notes"),
	}
}

// pagesThatOnlyRead names every Properties page allowed to arrive without
// requires, as "<dialog>/<page>". A page belongs here only because it has no
// apply at all — showing "this login cannot change these settings" above a page
// with nothing to change sends the reader after a permission that would not
// help them.
//
// The entries that are not read-only pages are Login/User Mapping, Login/Server
// Roles and User/Membership, whose answer differs per row; the reason is written
// where their pages are assembled.
var pagesThatOnlyRead = []string{
	"Server/General",
	"Login/User Mapping", "Login/Server Roles", "User/Membership",
	"Login/Effective Permissions",
	"User/Effective Permissions",
	"Table/General", "Table/Columns", "Table/Storage",
	"Index/General", "Index/Storage", "Index/Filter", "Index/Fragmentation",
	"Statistic/General", "Statistic/Columns", "Statistic/Filter",
	"Statistic/Details", "Statistic/Histogram", "Statistic/Density Vector",
	"Key/Storage", "Key/Fragmentation",
	"Foreign Key/General",
	"Partition Function/General", "Partition Scheme/General",
	"Security Policy/General",
	"Column Master Key/General",
	"Backup Device/General", "Backup Device/Media Contents",
	"Server Trigger/General", "Server Trigger/Definition",
	// Same shape one scope down: ENABLE/DISABLE/DROP ... ON DATABASE are
	// Object Explorer commands, and the body is edited by scripting an ALTER.
	"Database Trigger/General", "Database Trigger/Definition",
	"Endpoint/General", "Endpoint/Type Properties",
	"Job/Targets", "Job/History",
	"Operator/Notifications",
	"SSIS Project/General", // its name and description are the deployed project's
	"Schedule/Jobs",
	// The Programmability and related families. Every one of these is read-only
	// because the object has no ALTER a form could build, or needs a binary
	// payload no dialog can supply — argued in each family's props file, and
	// recorded in docs/decisions.md § Deferred scope. Plan Guide/General is the
	// one exception and is deliberately absent from this list: it enables and
	// disables the guide, and declares gate.AlterDatabase for it.
	"User-Defined Data Type/General",
	"User-Defined Table Type/General", "User-Defined Table Type/Columns",
	"User-Defined Type/General",
	"XML Schema Collection/General", "XML Schema Collection/Schema",
	"Assembly/General", "Assembly/Files", "Assembly/Routines",
	"Rule/General", "Default/General",
	"Plan Guide/Query",
	// The Service Broker families. Five of the seven are read-only, each for
	// a reason its props file argues: a message type's and a service's ALTER
	// changes a running application's wire contract, a contract has no ALTER
	// at all, a binding's ALTER is a key-management step, and a broker
	// priority's write cannot be gated on any right the server publishes.
	// Queue/General and Route/General are deliberately absent — they write,
	// and declare gate.QueueAlterRights() and gate.RouteWriteRights() for it.
	"Message Type/General", "Contract/General", "Service/General",
	"Remote Service Binding/General", "Broker Priority/General",
	"External Data Source/General", "External File Format/General",
	"External Library/General",
	// A snapshot is read-only by construction: it has no ALTER, no recovery
	// model and no files to add. Its two operations, revert and drop, are
	// Object Explorer commands — see database_snapshot_props.go.
	"Database Snapshot/General", "Database Snapshot/Files",
	// The master key's General page shows it; its writes are on Encryption,
	// Regenerate and Back Up.
	"Database Master Key/General",
	// Replication is browsed, never configured (docs/decisions.md §
	// Replication): no page of either dialog has an apply.
	"Publication/General", "Publication/Articles", "Publication/Filter Rows",
	"Publication/Snapshot", "Publication/Subscription Options", "Publication/Subscriptions",
	"Subscription/General", "Subscription/Agent", "Subscription/Synchronization",
	// Full-text: the catalog's indexes are changed from their tables, and the
	// stoplist's and property list's General pages show what their other page
	// edits (fulltext_props.go).
	"Full-Text Catalog/Tables/Views",
	"Full-Text Stoplist/General",
	"Search Property List/General",
	"Policy Condition/Dependent Policies",
	"Policy Facet/General",
	"Policy Facet/Dependent Policies",
	"Policy Facet/Dependent Conditions",
}

// allPropPageKeys is every page in every dialog, as "<dialog>/<page>".
func allPropPageKeys(t *testing.T) (keys []string, pages map[string]propPage) {
	t.Helper()
	sc, _ := newGConn(t)
	pages = map[string]propPage{}
	for dialog, set := range propPageSets(sc, &PropDialog{}) {
		for _, p := range set {
			key := dialog + "/" + p.title
			keys = append(keys, key)
			pages[key] = p
		}
	}
	return keys, pages
}

// TestEveryWritablePropPageDeclaresItsRights is what makes withRequires's
// docstring true. A page that can write and says nothing about what permits it
// opens fully editable for a login that will be refused on Apply — which is
// exactly the case the read-only banner was built for.
func TestEveryWritablePropPageDeclaresItsRights(t *testing.T) {
	keys, pages := allPropPageKeys(t)
	for _, key := range keys {
		listed := slices.Contains(pagesThatOnlyRead, key)
		declares := len(pages[key].requires) > 0 || pages[key].refusal != nil
		switch {
		case !declares && !listed:
			t.Errorf("%s declares no rights: wrap it in withRequires, set refusal, or add it to pagesThatOnlyRead if it has no apply", key)
		case declares && listed:
			t.Errorf("%s is in pagesThatOnlyRead but declares rights — drop it from the list", key)
		}
	}
}

// TestPagesThatOnlyReadHasNoStaleEntries. A renamed or deleted page leaves its
// exemption behind, and the exemption is what the test above trusts.
func TestPagesThatOnlyReadHasNoStaleEntries(t *testing.T) {
	keys, _ := allPropPageKeys(t)
	for _, key := range pagesThatOnlyRead {
		if !slices.Contains(keys, key) {
			t.Errorf("pagesThatOnlyRead names %q, which no dialog builds", key)
		}
	}
}

// TestAnObjectScopedPageNamesItsSecurable. gate.ObjectWriteRights()'s last two
// entries are asked about a schema and an object, and answer for nobody when
// the page did not say which — the principal granted ALTER on one table reads 0
// everywhere else, so the page they can write would come up read-only. Wrapping
// such a page in plain withRequires compiles and looks right.
func TestAnObjectScopedPageNamesItsSecurable(t *testing.T) {
	keys, pages := allPropPageKeys(t)
	for _, key := range keys {
		p := pages[key]
		for _, r := range p.requires {
			if (r.Object || r.Schema) && p.requiresSchema == "" {
				t.Errorf("%s requires %q at object/schema scope but names no schema — use withRequiresOn", key, r.Name)
				break
			}
			if r.Object && p.requiresObject == "" {
				t.Errorf("%s requires %q on the object itself but names no object — use withRequiresOn", key, r.Name)
				break
			}
			// The three DENY arms are asked about a *name* and nothing else — a
			// user, a role, a login, a server role, an endpoint — so a page
			// that carries one of these rights on plain withRequires asks the
			// question about "" and withholds nothing, silently. This is the
			// failure TestServerScopedPagesAreGatedOnTheSecurableTheyEdit pins for
			// the pages that exist today; this catches the next one to arrive.
			if (r.DeniedOnPrincipal != "" || r.DeniedOnServer != "" || r.DeniedOnAG != "") && p.requiresObject == "" {
				t.Errorf("%s requires %q with a DENY arm but names no securable — use withRequiresOn", key, r.Name)
				break
			}
		}
	}
}

// propPageConstructors names every function in this package returning a
// []propPage for a Properties dialog. The test below reads the package back and
// fails when the two disagree — a new dialog absent from propPageSets is
// checked by neither test above, which is the silent failure this file exists
// to prevent.
var propPageConstructors = []string{
	"agListenerPropPages", "agPropPages", "rgPropPages", "databaseMailPropPages", "alertPropPages",
	"agentPropPages",
	"columnEncryptionKeyPropPages", "columnMasterKeyPropPages",
	"databasePropPages", "fkPropPages", "indexPropPages", "jobPropPages",
	"keyPropPages", "loginPropPages", "operatorPropPages",
	"partitionFunctionPropPages", "partitionSchemePropPages", "rolePropPages", "applicationRolePropPages", "sequencePropPages",
	"credentialPropPages", "backupDevicePropPages", "serverTriggerPropPages", "endpointPropPages",
	"auditPropPages", "serverAuditSpecificationPropPages",
	"databaseAuditSpecificationPropPages", "databaseTriggerPropPages",
	"databaseScopedCredentialPropPages",
	"schedulePropPages", "schemaPropPages", "securityPolicyPropPages",
	"policyManagementPropPages", "policyCategoryPropPages",
	"ssisCatalogPropPages", "ssisFolderPropPages", "ssisProjectPropPages", "ssisEnvironmentPropPages",
	"serverPropPages", "serverRolePropPages", "statisticPropPages",
	"tablePropPages", "userPropPages",
	"userDefinedDataTypePropPages", "userDefinedTableTypePropPages",
	"clrTypePropPages", "xmlSchemaCollectionPropPages",
	"assemblyPropPages", "rulePropPages", "defaultPropPages",
	"planGuidePropPages",
	"messageTypePropPages", "contractPropPages", "brokerQueuePropPages",
	"brokerServicePropPages", "routePropPages",
	"remoteServiceBindingPropPages", "brokerPriorityPropPages",
	"externalDataSourcePropPages", "externalFileFormatPropPages",
	"externalLibraryPropPages",
	"databaseSnapshotPropPages",
	"certificatePropPages", "asymmetricKeyPropPages", "symmetricKeyPropPages", "masterKeyPropPages",
	"eventSessionPropPages",
	"publicationPropPages", "localSubscriptionPropPages",
	"fullTextCatalogPropPages", "fullTextStoplistPropPages", "searchPropertyListPropPages", "fullTextIndexPropPages",
	"policyConditionPropPages", "policyPropPages", "policyFacetPropPages",
}

func TestEveryPropPagesConstructorIsListed(t *testing.T) {
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	var found []string
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
				continue
			}
			arr, ok := fn.Type.Results.List[0].Type.(*ast.ArrayType)
			if !ok {
				continue
			}
			if id, ok := arr.Elt.(*ast.Ident); ok && id.Name == "propPage" {
				found = append(found, fn.Name.Name)
			}
		}
	}
	slices.Sort(found)
	want := slices.Clone(propPageConstructors)
	slices.Sort(want)
	if !slices.Equal(found, want) {
		t.Errorf("functions returning []propPage:\n  found  %v\n  listed %v", found, want)
	}
	if n := len(propPageSets(nil, nil)); n != len(propPageConstructors) {
		t.Errorf("propPageSets covers %d dialogs, but %d constructors exist", n, len(propPageConstructors))
	}
}
