package tui

import (
	"context"
	"errors"
	"time"

	"github.com/radix29/gokit/slicex"
	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/db"
	"github.com/radix29/tuikit/controls"
)

// errNotConnected is returned by fetchChildren when a node's connection
// has already been closed (or was never resolved) by the time its
// children are fetched.
var errNotConnected = errors.New("not connected")

// loaderCtx is what every childLoader needs to build child nodes: the
// cancellable/timeout-bound context for its gosmo calls, and the
// connection to make them on. Bundling the two avoids repeating both as
// separate parameters across every loader.
type loaderCtx struct {
	ctx context.Context
	sc  *db.ServerConn
}

// node builds a child explorerNode bound to the same connection as the
// loader itself. id/parent are assigned later, on the UI goroutine, by
// ObjectExplorer.SetChildren.
func (l loaderCtx) node(label string, t NodeType, schema, name, dbName string) *explorerNode {
	return &explorerNode{
		label: label,
		data:  nodeData{Type: t, Schema: schema, Name: name, DBName: dbName, conn: l.sc},
	}
}

// schemaNode is node for a schema-scoped object, labelled schema.name.
func (l loaderCtx) schemaNode(t NodeType, schema, name, dbName string) *explorerNode {
	return l.node(schema+"."+name, t, schema, name, dbName)
}

// childLoader fetches the children of one explorer node. Implementations
// live in the explorer_*.go files, grouped by domain (databases, schema
// objects, security, management); this file only holds the registry that
// ties a NodeType to its loader and the shared machinery every loader uses.
type childLoader func(l loaderCtx, node *explorerNode) ([]*explorerNode, error)

// childLoaders maps every expandable NodeType to the function that fetches
// its children. A NodeType with no entry (a leaf, or NodeLoading/NodeError)
// simply yields no children.
var childLoaders = map[NodeType]childLoader{
	NodeServer:            loadServerChildren,
	NodeDatabases:         loadDatabasesChildren,
	NodeSystemDatabases:   loadSystemDatabasesChildren,
	NodeDatabaseSnapshots: loadDatabaseSnapshotsChildren,
	NodeDatabaseSnapshot:  loadDatabaseSnapshotChildren,
	NodeDatabase:          loadDatabaseChildren,
	NodeDatabaseSecurity:  loadDatabaseSecurityChildren,
	NodeUsers:             loadUsersChildren,
	NodeRoles:             loadRolesChildren,
	NodeDatabaseRoles:     loadDatabaseRolesChildren,
	NodeApplicationRoles:  loadApplicationRolesChildren,
	NodeSchemas:           loadSchemasChildren,

	NodeDatabaseAuditSpecifications: loadDatabaseAuditSpecificationsChildren,
	NodeDatabaseScopedCredentials:   loadDatabaseScopedCredentialsChildren,
	NodeAsymmetricKeys:              loadAsymmetricKeysChildren,
	NodeCertificates:                loadCertificatesChildren,
	NodeSymmetricKeys:               loadSymmetricKeysChildren,

	NodeStorage:            loadStorageChildren,
	NodePartitionFunctions: loadPartitionFunctionsChildren,
	NodePartitionSchemes:   loadPartitionSchemesChildren,

	NodeFullTextCatalogs:     loadFullTextCatalogsChildren,
	NodeFullTextStoplists:    loadFullTextStoplistsChildren,
	NodeSearchPropertyLists:  loadSearchPropertyListsChildren,
	NodeSecurityPolicies:     loadSecurityPoliciesChildren,
	NodeQueryStore:           loadQueryStoreChildren,
	NodeQueryInsights:        loadQueryInsightsChildren,
	NodeAlwaysEncryptedKeys:  loadAlwaysEncryptedKeysChildren,
	NodeColumnMasterKeys:     loadColumnMasterKeysChildren,
	NodeColumnEncryptionKeys: loadColumnEncryptionKeysChildren,

	NodeTables:           loadTablesChildren,
	NodeSystemTables:     tablesOfKindLoader(gosmo.TableKindSystem, true),
	NodeFileTables:       tablesOfKindLoader(gosmo.TableKindFileTable, false),
	NodeExternalTables:   tablesOfKindLoader(gosmo.TableKindExternal, false),
	NodeGraphTables:      tablesOfKindLoader(gosmo.TableKindGraph, false),
	NodeTable:            loadTableChildren,
	NodeColumns:          loadColumnsChildren,
	NodeKeys:             loadKeysChildren,
	NodeChecks:           loadConstraintsChildren,
	NodeIndexes:          loadIndexesChildren,
	NodeStatistics:       loadStatisticsChildren,
	NodeUsedBy:           loadUsedByChildren,
	NodeViews:            loadViewsChildren,
	NodeView:             loadViewChildren,
	NodeViewColumns:      loadViewColumnsChildren,
	NodeSystemViews:      loadSystemViewsChildren,
	NodeStoredProcedures: loadStoredProceduresChildren,
	NodeStoredProcedure:  loadModuleChildren,
	NodeSystemProcedures: loadSystemProceduresChildren,
	NodeFunctions:        loadFunctionsChildren,
	NodeFunction:         loadModuleChildren,
	NodeSystemFunctions:  loadSystemFunctionsChildren,
	NodeProgrammability:  loadProgrammabilityChildren,
	NodeTriggers:         loadTriggersChildren,
	NodeDatabaseTriggers: loadDatabaseTriggersChildren,
	NodeSequences:        loadSequencesChildren,
	NodeSynonyms:         loadSynonymsChildren,

	NodeExternalFunctions: loadExternalFunctionsChildren,

	NodeTypes:                 loadTypesChildren,
	NodeSystemDataTypes:       loadSystemDataTypesChildren,
	NodeUserDefinedDataTypes:  loadUserDefinedDataTypesChildren,
	NodeUserDefinedTableTypes: loadUserDefinedTableTypesChildren,
	NodeUserDefinedTypes:      loadUserDefinedTypesChildren,
	NodeXMLSchemaCollections:  loadXMLSchemaCollectionsChildren,
	NodeAssemblies:            loadAssembliesChildren,
	NodeRules:                 loadRulesChildren,
	NodeDefaults:              loadDefaultsChildren,
	NodePlanGuides:            loadPlanGuidesChildren,

	NodeServiceBroker:         loadServiceBrokerChildren,
	NodeMessageTypes:          loadMessageTypesChildren,
	NodeContracts:             loadContractsChildren,
	NodeBrokerQueues:          loadBrokerQueuesChildren,
	NodeBrokerServices:        loadBrokerServicesChildren,
	NodeRoutes:                loadRoutesChildren,
	NodeRemoteServiceBindings: loadRemoteServiceBindingsChildren,
	NodeBrokerPriorities:      loadBrokerPrioritiesChildren,

	NodeExternalResources:   loadExternalResourcesChildren,
	NodeExternalDataSources: loadExternalDataSourcesChildren,
	NodeExternalFileFormats: loadExternalFileFormatsChildren,
	NodeExternalLibraries:   loadExternalLibrariesChildren,

	NodeSecurity:                  loadSecurityChildren,
	NodeLogins:                    loadLoginsChildren,
	NodeServerRoles:               loadServerRolesChildren,
	NodeCredentials:               loadCredentialsChildren,
	NodeCryptographicProviders:    loadCryptographicProvidersChildren,
	NodeAudits:                    loadAuditsChildren,
	NodeServerAuditSpecifications: loadServerAuditSpecificationsChildren,

	NodeServerObjects:  loadServerObjectsChildren,
	NodeBackupDevices:  loadBackupDevicesChildren,
	NodeServerTriggers: loadServerTriggersChildren,
	NodeEndpoints:      loadEndpointsChildren,
	NodeLinkedServers:  loadLinkedServersChildren,

	NodeManagement:     loadManagementChildren,
	NodeSQLServerLogs:  loadSQLServerLogsChildren,
	NodeExtendedEvents: loadExtendedEventsChildren,
	NodeEventSessions:  loadEventSessionsChildren,
	NodeEventSession:   loadEventSessionChildren,
	NodeXEventProfiler: loadXEventProfilerChildren,

	NodeResourceGovernor:      loadResourceGovernorChildren,
	NodeResourcePools:         loadResourcePoolsChildren,
	NodeResourcePool:          loadResourcePoolChildren,
	NodeWorkloadGroups:        loadWorkloadGroupsChildren,
	NodeExternalResourcePools: loadExternalResourcePoolsChildren,

	NodePolicyManagement:       loadPolicyManagementChildren,
	NodePolicies:               loadPoliciesChildren,
	NodeSystemPolicies:         loadSystemPoliciesChildren,
	NodePolicyConditions:       loadPolicyConditionsChildren,
	NodeSystemPolicyConditions: loadSystemPolicyConditionsChildren,
	NodePolicyFacets:           loadPolicyFacetsChildren,

	NodeSSISCatalogs:     loadSSISCatalogsChildren,
	NodeSSISCatalog:      loadSSISCatalogChildren,
	NodeSSISFolder:       loadSSISFolderChildren,
	NodeSSISProjects:     loadSSISProjectsChildren,
	NodeSSISProject:      loadSSISProjectChildren,
	NodeSSISEnvironments: loadSSISEnvironmentsChildren,

	NodeReplication:        loadReplicationChildren,
	NodeLocalPublications:  loadLocalPublicationsChildren,
	NodeLocalSubscriptions: loadLocalSubscriptionsChildren,

	NodeAlwaysOn:              loadAlwaysOnChildren,
	NodeAvailabilityGroups:    loadAvailabilityGroupsChildren,
	NodeAvailabilityGroup:     loadAvailabilityGroupChildren,
	NodeAvailabilityReplicas:  loadAvailabilityReplicasChildren,
	NodeAvailabilityDatabases: loadAvailabilityDatabasesChildren,
	NodeAGListeners:           loadAGListenersChildren,

	NodeAgentJobs:        loadAgentRootChildren,
	NodeAgentJobsFolder:  loadAgentJobsFolderChildren,
	NodeAgentUserJobs:    loadAgentUserJobsChildren,
	NodeAgentSystemJobs:  loadAgentSystemJobsChildren,
	NodeAgentSchedules:   loadAgentSchedulesChildren,
	NodeAgentAlerts:      loadAgentAlertsChildren,
	NodeAgentEventAlerts: loadAgentEventAlertsChildren,
	NodeAgentOperators:   loadAgentOperatorsChildren,
	NodeAgentAdmin:       loadAgentAdminChildren,
	NodeAgentErrorLogs:   loadAgentErrorLogsChildren,
}

// menuBuilder builds one node type's own context menu. newQuery and refresh
// are built once by nodeMenuItems, since nearly every menu carries both and
// Refresh is what insertBeforeRefresh anchors on. Implementations sit beside
// their family's loaders in the explorer_*.go files, and in alwayson_menu.go
// and agent_menu.go.
type menuBuilder func(a *App, sc *db.ServerConn, node *explorerNode, newQuery, refresh controls.MenuItem) []controls.MenuItem

// nodeMenus maps a NodeType to its menu builder. A NodeType with no entry gets
// New Query and Refresh only: the folders with nothing to create (Server
// Triggers, Database Triggers, Endpoints) and Cryptographic Providers. That one
// is read-only on purpose: registering a provider takes a DLL path on the
// server's filesystem, which SSMS answers with a file browser this build can't
// offer, and everything sys.cryptographic_providers records is already in the
// Detail Browser's grid.
var nodeMenus map[NodeType]menuBuilder

// Footer drawing reads node menus; some menu actions can redraw while connecting.
// Install the registry after variable initialization to avoid that dependency cycle.
func init() {
	nodeMenus = map[NodeType]menuBuilder{
		NodeServer:            serverMenuItems,
		NodeDatabases:         databasesMenuItems,
		NodeDatabase:          databaseMenuItems,
		NodeDatabaseSnapshots: databaseSnapshotsMenuItems,
		NodeDatabaseSnapshot:  databaseSnapshotMenuItems,
		NodeQueryStore:        queryStoreMenuItems,
		NodeQueryStoreReport:  queryStoreReportMenuItems,
		NodeQueryInsightsView: queryInsightsViewMenuItems,
		NodeUsers:             usersMenuItems,
		NodeUser:              userMenuItems,
		NodeDatabaseRoles:     databaseRolesMenuItems,
		NodeDatabaseRole:      databaseRoleMenuItems,
		NodeApplicationRoles:  applicationRolesMenuItems,
		NodeApplicationRole:   applicationRoleMenuItems,
		NodeSchemas:           schemasMenuItems,
		NodeSchema:            schemaMenuItems,
		NodeSchemaGroup:       schemaGroupMenuItems,
		NodeDatabaseTrigger:   databaseTriggerMenuItems,
		NodeSecurityPolicy:    securityPolicyMenuItems,

		NodeDatabaseAuditSpecifications: databaseAuditSpecificationsMenuItems,
		NodeDatabaseAuditSpecification:  databaseAuditSpecificationMenuItems,
		NodeDatabaseScopedCredentials:   databaseScopedCredentialsMenuItems,
		NodeDatabaseScopedCredential:    databaseScopedCredentialMenuItems,
		NodeAsymmetricKeys:              asymmetricKeysMenuItems,
		NodeAsymmetricKey:               asymmetricKeyMenuItems,
		NodeCertificates:                certificatesMenuItems,
		NodeCertificate:                 certificateMenuItems,
		NodeSymmetricKeys:               symmetricKeysMenuItems,
		NodeSymmetricKey:                symmetricKeyMenuItems,
		NodeMasterKey:                   masterKeyMenuItems,
		NodeColumnMasterKeys:            columnMasterKeysMenuItems,
		NodeColumnMasterKey:             columnMasterKeyMenuItems,
		NodeColumnEncryptionKeys:        columnEncryptionKeysMenuItems,
		NodeColumnEncryptionKey:         columnEncryptionKeyMenuItems,

		NodePartitionFunction: partitionFunctionMenuItems,
		NodePartitionScheme:   partitionSchemeMenuItems,

		NodeFullTextCatalogs:    fullTextCatalogsMenuItems,
		NodeFullTextCatalog:     fullTextCatalogMenuItems,
		NodeFullTextStoplists:   fullTextStoplistsMenuItems,
		NodeFullTextStoplist:    fullTextStoplistMenuItems,
		NodeSearchPropertyLists: searchPropertyListsMenuItems,
		NodeSearchPropertyList:  searchPropertyListMenuItems,

		NodeTable:           tableMenuItems,
		NodeKey:             keyMenuItems,
		NodeForeignKey:      foreignKeyMenuItems,
		NodeIndexes:         indexesMenuItems,
		NodeIndex:           indexMenuItems,
		NodeStatistics:      statisticsMenuItems,
		NodeStatistic:       statisticMenuItems,
		NodeView:            viewMenuItems,
		NodeStoredProcedure: storedProcedureMenuItems,
		NodeTrigger:         triggerMenuItems,
		NodeSequences:       sequencesMenuItems,
		NodeSequence:        sequenceMenuItems,
		NodeSynonyms:        synonymsMenuItems,

		NodeUserDefinedDataType:  userDefinedDataTypeMenuItems,
		NodeUserDefinedTableType: userDefinedTableTypeMenuItems,
		NodeUserDefinedType:      userDefinedTypeMenuItems,
		NodeXMLSchemaCollection:  xmlSchemaCollectionMenuItems,
		NodeAssembly:             assemblyMenuItems,
		NodeRule:                 ruleMenuItems,
		NodeDefault:              defaultObjectMenuItems,
		NodePlanGuide:            planGuideMenuItems,

		NodeMessageType:          messageTypeMenuItems,
		NodeContract:             contractMenuItems,
		NodeBrokerQueue:          brokerQueueMenuItems,
		NodeBrokerService:        brokerServiceMenuItems,
		NodeRoute:                routeMenuItems,
		NodeRemoteServiceBinding: remoteServiceBindingMenuItems,
		NodeBrokerPriority:       brokerPriorityMenuItems,

		NodeExternalDataSources: externalDataSourcesMenuItems,
		NodeExternalDataSource:  externalDataSourceMenuItems,
		NodeExternalFileFormat:  externalFileFormatMenuItems,
		NodeExternalLibrary:     externalLibraryMenuItems,

		NodeLogins:                    loginsMenuItems,
		NodeLogin:                     loginMenuItems,
		NodeServerRoles:               serverRolesMenuItems,
		NodeServerRole:                serverRoleMenuItems,
		NodeCredentials:               credentialsMenuItems,
		NodeCredential:                credentialMenuItems,
		NodeAudits:                    auditsMenuItems,
		NodeAudit:                     auditMenuItems,
		NodeServerAuditSpecifications: serverAuditSpecificationsMenuItems,
		NodeServerAuditSpecification:  serverAuditSpecificationMenuItems,

		NodeBackupDevices: backupDevicesMenuItems,
		NodeBackupDevice:  backupDeviceMenuItems,
		NodeServerTrigger: serverTriggerMenuItems,
		NodeEndpoint:      endpointMenuItems,

		NodeManagement:            managementMenuItems,
		NodeSQLServerLogs:         errorLogsMenuItems,
		NodeSQLServerLog:          errorLogMenuItems,
		NodeAgentErrorLogs:        errorLogsMenuItems,
		NodeAgentErrorLog:         errorLogMenuItems,
		NodeExtendedEvents:        extendedEventsMenuItems,
		NodeEventSessions:         eventSessionsMenuItems,
		NodeEventSession:          eventSessionMenuItems,
		NodeEventTarget:           eventTargetMenuItems,
		NodeXEventProfilerSession: xeventProfilerMenuItems,
		NodeResourceGovernor:      resourceGovernorMenuItems,
		NodeResourcePools:         resourcePoolsMenuItems,
		NodeResourcePool:          resourcePoolMenuItems,
		NodeWorkloadGroups:        workloadGroupsMenuItems,
		NodeWorkloadGroup:         workloadGroupMenuItems,
		NodeExternalResourcePools: externalResourcePoolsMenuItems,
		NodeExternalResourcePool:  externalResourcePoolMenuItems,
		NodeDatabaseMail:          databaseMailMenuItems,
		NodePolicyManagement:      policyManagementMenuItems,
		NodePolicies:              policiesMenuItems,
		NodePolicy:                policyMenuItems,
		NodePolicyConditions:      policyConditionsMenuItems,
		NodePolicyCondition:       policyConditionMenuItems,
		NodePolicyFacet:           policyFacetMenuItems,

		NodeSSISCatalogs:     ssisCatalogsMenuItems,
		NodeSSISCatalog:      ssisCatalogMenuItems,
		NodeSSISFolder:       ssisFolderMenuItems,
		NodeSSISProjects:     ssisProjectsMenuItems,
		NodeSSISProject:      ssisProjectMenuItems,
		NodeSSISPackage:      ssisPackageMenuItems,
		NodeSSISEnvironments: ssisEnvironmentsMenuItems,
		NodeSSISEnvironment:  ssisEnvironmentMenuItems,

		NodeReplication:       replicationMenuItems,
		NodeLocalPublications: localPublicationsMenuItems,
		NodePublication:       publicationMenuItems,
		NodeLocalSubscription: localSubscriptionMenuItems,

		NodeAlwaysOn:              alwaysOnRootMenuItems,
		NodeAvailabilityGroups:    agGroupsFolderMenuItems,
		NodeAvailabilityGroup:     agGroupMenuItems,
		NodeAvailabilityReplicas:  agReplicasFolderMenuItems,
		NodeAvailabilityReplica:   agReplicaMenuItems,
		NodeAvailabilityDatabases: agDatabasesFolderMenuItems,
		NodeAvailabilityDatabase:  agDatabaseMenuItems,
		NodeAGListeners:           agListenersFolderMenuItems,
		NodeAGListener:            agListenerMenuItems,

		NodeAgentJobs:        agentRootMenuItems,
		NodeAgentUserJobs:    agentUserJobsMenuItems,
		NodeAgentJob:         agentJobMenuItems,
		NodeAgentSchedules:   agentSchedulesMenuItems,
		NodeAgentSchedule:    agentScheduleMenuItems,
		NodeAgentEventAlerts: agentEventAlertsMenuItems,
		NodeAgentAlert:       agentAlertMenuItems,
		NodeAgentOperators:   agentOperatorsMenuItems,
		NodeAgentOperator:    agentOperatorMenuItems,
	}
}

// propertiesOnlyMenu is the menu shape shared by every leaf whose only
// command is Properties — New Query, Refresh, Properties. Written once so a
// hand-copied one is not where the divider goes missing.
//
// Delete, Script as and Rename are not here: explorer_object_ops.go and
// scripting.go add them from their own tables, on the node types they list.
func propertiesOnlyMenu(newQuery, refresh controls.MenuItem, show func()) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		refresh,
		{Label: "Properties...", Action: show},
	}
}

// toggleMenu is propertiesOnlyMenu with one command, toggle, between New Query
// and Refresh: the Enable/Disable menu of a server audit and of both kinds of
// audit specification.
func toggleMenu(newQuery, refresh, toggle controls.MenuItem, show func()) []controls.MenuItem {
	return []controls.MenuItem{
		newQuery,
		{Divider: true},
		toggle,
		{Divider: true},
		refresh,
		{Label: "Properties...", Action: show},
	}
}

// folderMenu is the menu shape shared by every folder whose commands are what
// it creates or opens — New Query, those items, Refresh — written once for the
// same reason as propertiesOnlyMenu.
func folderMenu(newQuery, refresh controls.MenuItem, items ...controls.MenuItem) []controls.MenuItem {
	menu := make([]controls.MenuItem, 0, len(items)+4)
	menu = append(menu, newQuery, controls.MenuItem{Divider: true})
	menu = append(menu, items...)
	return append(menu, controls.MenuItem{Divider: true}, refresh)
}

// fetchChildren looks up and runs the loader for node.data.Type. Runs on a
// background goroutine (see App.loadChildren) — must not touch
// ObjectExplorer's id-allocation or map state; node.id is left zero and
// assigned later by SetChildren on the UI goroutine.
func (a *App) fetchChildren(ctx context.Context, node *explorerNode) []*explorerNode {
	sc := resolveConn(node)
	if sc == nil {
		return []*explorerNode{errExplorerNode(errNotConnected)}
	}
	loader, ok := childLoaders[node.data.Type]
	if !ok {
		return nil
	}
	children, err := loader(loaderCtx{ctx: ctx, sc: sc}, node)
	if err != nil {
		a.logStatus("fetchChildren [%v]: %v", node.data.Type, err)
		return []*explorerNode{errExplorerNode(err)}
	}
	a.restoreFilters(sc, children)
	return filterChildren(node.data.Filter, children)
}

// listChildren runs a gosmo collection fetch and maps each item to an
// explorerNode via toNode, the shape every simple loader shares: fetch a
// collection, fail together or map every element.
func listChildren[T any](fetch func() ([]T, error), toNode func(T) *explorerNode) ([]*explorerNode, error) {
	items, err := fetch()
	if err != nil {
		return nil, err
	}
	out := slicex.Map(items, toNode)
	return out, nil
}

// listDatabaseChildren is listChildren for a folder of one database's
// objects: it reads node's database, then lists with fetch — a gosmo.Database
// method expression such as (*gosmo.Database).Rules.
func listDatabaseChildren[T any](l loaderCtx, node *explorerNode, fetch func(*gosmo.Database, context.Context) ([]T, error), toNode func(T) *explorerNode) ([]*explorerNode, error) {
	dbObj, err := l.sc.Server.DatabaseByName(l.ctx, node.data.DBName)
	if err != nil {
		return nil, err
	}
	return listChildren(func() ([]T, error) { return fetch(dbObj, l.ctx) }, toNode)
}

// facetList, facetRead and facetSchemaRead adapt a gosmo facet's method
// expression — gosmo.ServiceBroker.Routes, gosmo.FullText.CatalogByName — to
// the Database-first shapes listDatabaseChildren, inDB and inDBSchema take;
// facet is the Database accessor, (*gosmo.Database).ServiceBroker.
func facetList[F, T any](facet func(*gosmo.Database) F,
	list func(F, context.Context) ([]T, error)) func(*gosmo.Database, context.Context) ([]T, error) {
	return func(d *gosmo.Database, ctx context.Context) ([]T, error) { return list(facet(d), ctx) }
}

func facetRead[F, T any](facet func(*gosmo.Database) F,
	read func(F, context.Context, string) (T, error)) func(*gosmo.Database, context.Context, string) (T, error) {
	return func(d *gosmo.Database, ctx context.Context, name string) (T, error) { return read(facet(d), ctx, name) }
}

func facetSchemaRead[F, T any](facet func(*gosmo.Database) F,
	read func(F, context.Context, string, string) (T, error)) func(*gosmo.Database, context.Context, string, string) (T, error) {
	return func(d *gosmo.Database, ctx context.Context, schema, name string) (T, error) {
		return read(facet(d), ctx, schema, name)
	}
}

// errExplorerNode builds a placeholder error node. It carries no id; the id is
// assigned later by ObjectExplorer.SetChildren on the UI goroutine.
//
// A permission refusal is rendered as the server's own sentence rather than
// the nested plumbing string the wrapping produces ("gosmo: list tables in
// \"x\": cannot enter database x: mssql: The server principal..."). Only a
// refusal: any other failure keeps its full text, because a truncated read
// reported as a permissions problem sends the user after the wrong thing.
func errExplorerNode(err error) *explorerNode {
	label := err.Error()
	if denied := accessDeniedText(err); denied != "" {
		label = denied
	}
	return &explorerNode{label: label, data: nodeData{Type: NodeError}}
}

// disabledLabel is an explorer node's label with the " (Disabled)" suffix
// every enable-able object carries when it is off — a disabled trigger, audit,
// policy or queue does nothing, and nothing else in the row says so.
func disabledLabel(name string, enabled bool) string {
	if enabled {
		return name
	}
	return name + " (Disabled)"
}

// enabledNode is the node of an object the folder lists by name, state and
// creation date — server and database triggers, audits, server and database
// audit specifications: the disabledLabel label, and the two fields the
// folder filter's Created and the Enable/Disable menu read. dbName is "" at
// server scope.
func (l loaderCtx) enabledNode(t NodeType, dbName, name string, enabled bool, created time.Time) *explorerNode {
	n := l.node(disabledLabel(name, enabled), t, "", name, dbName)
	n.data.CreateDate = created
	n.data.IsEnabled = enabled
	return n
}
