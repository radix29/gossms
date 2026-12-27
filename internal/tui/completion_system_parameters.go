package tui

import (
	"strings"

	"github.com/radix29/gosmo"

	"github.com/radix29/gossms/internal/db"
)

// ---------------------------------------------------------------------------
// Shipped procedures' parameters, for "EXEC sp_help @|"
//
// The commonly called sys procedures map straight to their parameters, in
// order, as "@name type": a lookup needs no catalog read and no inventory.
// One not listed here is read from the catalog (catalogSystemParameters).
//
// They are grouped by where they run, and a platform offers the union of its
// groups (systemProcedureGroups). The groups were probed live on SQL Server
// 2022, Azure SQL Database and Fabric Warehouse, calling each procedure with
// an unknown @name (Msg 8145) or no arguments (Msg 201, 313) so that none
// ran: Azure SQL Database answers Msg 2812, 40515 or 534 for one it lacks,
// Fabric Msg 15871. Fabric's catalog lists every one, and the documentation's
// "Applies to" disagrees with both servers (sp_who is not "SQL Server" only),
// so neither decides. Managed Instance, not probed, is taken to run all but
// sqlServerOnlyProcedures.
// ---------------------------------------------------------------------------

// everywhereProcedures run on every platform, Fabric Warehouse included.
var everywhereProcedures = map[string][]string{
	"sp_columns":                        {"@table_name nvarchar(384)", "@table_owner nvarchar(384)", "@table_qualifier sysname", "@column_name nvarchar(384)", "@ODBCVer int"},
	"sp_describe_first_result_set":      {"@tsql nvarchar(MAX)", "@params nvarchar(MAX)", "@browse_information_mode tinyint"},
	"sp_describe_undeclared_parameters": {"@tsql nvarchar(MAX)", "@params nvarchar(MAX)"},
	"sp_executesql":                     {"@stmt nvarchar(MAX)", "@params nvarchar(MAX)"},
	"sp_fkeys":                          {"@pktable_name sysname", "@pktable_owner sysname", "@pktable_qualifier sysname", "@fktable_name sysname", "@fktable_owner sysname", "@fktable_qualifier sysname"},
	"sp_helpindex":                      {"@objname nvarchar(776)"},
	"sp_pkeys":                          {"@table_name sysname", "@table_owner sysname", "@table_qualifier sysname"},
	"sp_refreshview":                    {"@viewname nvarchar(776)"},
	"sp_rename":                         {"@objname nvarchar(1035)", "@newname sysname", "@objtype varchar(13)"},
	"sp_set_session_context":            {"@key sysname", "@value sql_variant", "@read_only bit"},
	"sp_sproc_columns":                  {"@procedure_name nvarchar(390)", "@procedure_owner nvarchar(384)", "@procedure_qualifier sysname", "@column_name nvarchar(384)", "@ODBCVer int", "@fUsePattern bit"},
	"sp_stored_procedures":              {"@sp_name nvarchar(390)", "@sp_owner nvarchar(384)", "@sp_qualifier sysname", "@fUsePattern bit"},
	"sp_tables":                         {"@table_name nvarchar(384)", "@table_owner nvarchar(384)", "@table_qualifier sysname", "@table_type varchar(100)", "@fUsePattern bit"},
}

// notOnFabricProcedures run on SQL Server, Managed Instance and Azure SQL
// Database.
var notOnFabricProcedures = map[string][]string{
	"sp_addextendedproperty":               {"@name sysname", "@value sql_variant", "@level0type varchar(128)", "@level0name sysname", "@level1type varchar(128)", "@level1name sysname", "@level2type varchar(128)", "@level2name sysname"},
	"sp_addrolemember":                     {"@rolename sysname", "@membername sysname"},
	"sp_autostats":                         {"@tblname nvarchar(776)", "@flagc varchar(10)", "@indname sysname"},
	"sp_cdc_disable_table":                 {"@source_schema sysname", "@source_name sysname", "@capture_instance sysname"},
	"sp_cdc_enable_db":                     {"@fCreateCDCUserImplicit bit"},
	"sp_cdc_enable_table":                  {"@source_schema sysname", "@source_name sysname", "@capture_instance sysname", "@supports_net_changes bit", "@role_name sysname", "@index_name sysname", "@captured_column_list nvarchar(MAX)", "@filegroup_name sysname", "@allow_partition_switch bit", "@enable_extended_ddl_handling bit"},
	"sp_createstats":                       {"@indexonly char(9)", "@fullscan char(9)", "@norecompute char(12)", "@incremental char(12)"},
	"sp_depends":                           {"@objname nvarchar(776)"},
	"sp_describe_parameter_encryption":     {"@tsql nvarchar(MAX)", "@params nvarchar(MAX)"},
	"sp_dropextendedproperty":              {"@name sysname", "@level0type varchar(128)", "@level0name sysname", "@level1type varchar(128)", "@level1name sysname", "@level2type varchar(128)", "@level2name sysname"},
	"sp_droprolemember":                    {"@rolename sysname", "@membername sysname"},
	"sp_estimate_data_compression_savings": {"@schema_name sysname", "@object_name sysname", "@index_id int", "@partition_number int", "@data_compression nvarchar(60)", "@xml_compression bit"},
	"sp_getapplock":                        {"@Resource nvarchar(255)", "@LockMode varchar(32)", "@LockOwner varchar(32)", "@LockTimeout int", "@DbPrincipal sysname"},
	"sp_getbindtoken":                      {"@out_token varchar(255) OUTPUT"},
	"sp_help":                              {"@objname nvarchar(776)"},
	"sp_helpconstraint":                    {"@objname nvarchar(776)", "@nomsg varchar(5)"},
	"sp_helpfile":                          {"@filename sysname"},
	"sp_helprole":                          {"@rolename sysname"},
	"sp_helprolemember":                    {"@rolename sysname"},
	"sp_helprotect":                        {"@name nvarchar(776)", "@username sysname", "@grantorname sysname", "@permissionarea varchar(10)"},
	"sp_helpstats":                         {"@objname nvarchar(776)", "@results nvarchar(5)"},
	"sp_helptext":                          {"@objname nvarchar(776)", "@columnname sysname"},
	"sp_helptrigger":                       {"@tabname nvarchar(776)", "@triggertype char(6)"},
	"sp_helpuser":                          {"@name_in_db sysname"},
	"sp_invoke_external_rest_endpoint":     {"@url nvarchar(4000)", "@payload nvarchar(MAX)", "@headers nvarchar(4000)", "@method nvarchar(6)", "@timeout smallint", "@credential sysname", "@response nvarchar(MAX) OUTPUT"},
	"sp_procoption":                        {"@ProcName nvarchar(776)", "@OptionName varchar(35)", "@OptionValue varchar(12)"},
	"sp_query_store_clear_hints":           {"@query_id bigint"},
	"sp_query_store_force_plan":            {"@query_id bigint", "@plan_id bigint"},
	"sp_query_store_remove_plan":           {"@plan_id bigint"},
	"sp_query_store_remove_query":          {"@query_id bigint"},
	"sp_query_store_reset_exec_stats":      {"@plan_id bigint"},
	"sp_query_store_set_hints":             {"@query_id bigint", "@query_hints nvarchar(MAX)"},
	"sp_query_store_unforce_plan":          {"@query_id bigint", "@plan_id bigint"},
	"sp_recompile":                         {"@objname nvarchar(776)"},
	"sp_refreshsqlmodule":                  {"@name nvarchar(776)", "@namespace nvarchar(20)"},
	"sp_releaseapplock":                    {"@Resource nvarchar(255)", "@LockOwner varchar(32)", "@DbPrincipal sysname"},
	"sp_sequence_get_range":                {"@sequence_name nvarchar(776)", "@range_size bigint", "@range_first_value sql_variant OUTPUT", "@range_last_value sql_variant OUTPUT", "@range_cycle_count int OUTPUT", "@sequence_increment sql_variant OUTPUT", "@sequence_min_value sql_variant OUTPUT", "@sequence_max_value sql_variant OUTPUT"},
	"sp_settriggerorder":                   {"@triggername nvarchar(517)", "@order varchar(10)", "@stmttype varchar(50)", "@namespace varchar(10)"},
	"sp_spaceused":                         {"@objname nvarchar(776)", "@updateusage varchar(5)", "@mode varchar(11)", "@oneresultset bit", "@include_total_xtp_storage bit"},
	"sp_statistics":                        {"@table_name sysname", "@table_owner sysname", "@table_qualifier sysname", "@index_name sysname", "@is_unique char(1)", "@accuracy char(1)"},
	"sp_tableoption":                       {"@TableNamePattern nvarchar(776)", "@OptionName varchar(35)", "@OptionValue varchar(12)"},
	"sp_updateextendedproperty":            {"@name sysname", "@value sql_variant", "@level0type varchar(128)", "@level0name sysname", "@level1type varchar(128)", "@level1name sysname", "@level2type varchar(128)", "@level2name sysname"},
	"sp_updatestats":                       {"@resample char(8)"},
	"sp_verify_database_ledger":            {"@digests", "@table_name"},
	"sp_who":                               {"@loginame sysname"},
	"sp_who2":                              {"@loginame sysname"},
}

// notOnSQLDatabaseProcedures run on SQL Server, Managed Instance and Fabric
// Warehouse.
var notOnSQLDatabaseProcedures = map[string][]string{
	"sp_configure": {"@configname varchar(35)", "@configvalue int"},
}

// instanceProcedures run on SQL Server and Managed Instance only.
var instanceProcedures = map[string][]string{
	"sp_add_trusted_assembly":    {"@hash varbinary(64)", "@description"},
	"sp_addlinkedserver":         {"@server sysname", "@srvproduct nvarchar(128)", "@provider nvarchar(128)", "@datasrc nvarchar(4000)", "@location nvarchar(4000)", "@provstr nvarchar(4000)", "@catalog sysname", "@linkedstyle bit"},
	"sp_addlinkedsrvlogin":       {"@rmtsrvname sysname", "@useself varchar(8)", "@locallogin sysname", "@rmtuser sysname", "@rmtpassword sysname"},
	"sp_addmessage":              {"@msgnum int", "@severity smallint", "@msgtext nvarchar(255)", "@lang sysname", "@with_log varchar(5)", "@replace varchar(7)"},
	"sp_addsrvrolemember":        {"@loginame sysname", "@rolename sysname"},
	"sp_changedbowner":           {"@loginame sysname", "@map varchar(5)"},
	"sp_drop_trusted_assembly":   {"@hash varbinary(64)"},
	"sp_droplinkedsrvlogin":      {"@rmtsrvname sysname", "@locallogin sysname"},
	"sp_dropserver":              {"@server sysname", "@droplogins char(10)"},
	"sp_dropsrvrolemember":       {"@loginame sysname", "@rolename sysname"},
	"sp_execute_external_script": {"@language sysname", "@script nvarchar(MAX)", "@input_data_1 nvarchar(MAX)", "@input_data_1_name sysname"},
	"sp_helpdb":                  {"@dbname sysname"},
	"sp_helplogins":              {"@LoginNamePattern sysname"},
	"sp_helpserver":              {"@server sysname", "@optname varchar(35)", "@show_topology varchar(1)"},
	"sp_helpsrvrolemember":       {"@srvrolename sysname"},
	"sp_lock":                    {"@spid1 int", "@spid2 int"},
	"sp_readerrorlog":            {"@p1 int", "@p2 int", "@p3 nvarchar(4000)", "@p4 nvarchar(4000)"},
	"sp_server_diagnostics":      {"@repeat_interval int"},
	"sp_serveroption":            {"@server sysname", "@optname varchar(35)", "@optvalue nvarchar(128)"},
	"sp_testlinkedserver":        {"@servername sysname"},
	"sp_trace_create":            {"@traceid int OUTPUT", "@options int", "@tracefile nvarchar(256)", "@maxfilesize bigint", "@stoptime datetime", "@filecount int"},
	"sp_trace_setevent":          {"@traceid int", "@eventid int", "@columnid int", "@on bit"},
	"sp_trace_setfilter":         {"@traceid int", "@columnid int", "@logical_operator int", "@comparison_operator int", "@value"},
	"sp_trace_setstatus":         {"@traceid int", "@status int"},
	"xp_logininfo":               {"@acctname sysname", "@option varchar(10)", "@privilege varchar(10) OUTPUT"},
}

// sqlServerOnlyProcedures run on SQL Server alone: Managed Instance does not
// detach or attach a database.
var sqlServerOnlyProcedures = map[string][]string{
	"sp_detach_db": {"@dbname sysname", "@skipchecks nvarchar(10)", "@keepfulltextindexfile nvarchar(10)"},
}

// extendedProcedures are the extended stored procedures (type X) above, which
// sys.all_parameters does not list: written from their Microsoft Learn pages
// and checked against SQL Server 2022, where an xml variable at each position
// makes it name the parameter it expected (Msg 214) and one more argument is
// Msg 8144. Its type wins where they differ (@tracefile is nvarchar(256), not
// the page's 245); a type neither states is left out. Names stay the page's:
// the server binds these arguments by position, ignoring the names, so an
// optional parameter whose place moved between versions is left out
// (sp_query_store_force_plan's third is @replica_group_id on 2022, the page
// has @disable_optimized_plan_forcing there). Arguments the page shows
// without an @name (sp_prepare, sp_xml_preparedocument, xp_cmdshell) are not
// listed.
var extendedProcedures = map[string]bool{
	"sp_add_trusted_assembly":           true,
	"sp_describe_first_result_set":      true,
	"sp_describe_parameter_encryption":  true,
	"sp_describe_undeclared_parameters": true,
	"sp_drop_trusted_assembly":          true,
	"sp_execute_external_script":        true,
	"sp_executesql":                     true,
	"sp_getbindtoken":                   true,
	"sp_query_store_clear_hints":        true,
	"sp_query_store_force_plan":         true,
	"sp_query_store_remove_plan":        true,
	"sp_query_store_remove_query":       true,
	"sp_query_store_reset_exec_stats":   true,
	"sp_query_store_set_hints":          true,
	"sp_query_store_unforce_plan":       true,
	"sp_server_diagnostics":             true,
	"sp_set_session_context":            true,
	"sp_testlinkedserver":               true,
	"sp_trace_create":                   true,
	"sp_trace_setevent":                 true,
	"sp_trace_setfilter":                true,
	"sp_trace_setstatus":                true,
	"sp_verify_database_ledger":         true,
}

var allSystemProcedureGroups = []map[string][]string{
	everywhereProcedures, notOnFabricProcedures, notOnSQLDatabaseProcedures, instanceProcedures, sqlServerOnlyProcedures,
}

// systemProcedureGroups is the groups sc's platform runs: SQL Server all
// five, Managed Instance four, Azure SQL Database (and Fabric SQL database,
// taken to match it) two, Fabric Warehouse two.
func systemProcedureGroups(sc *db.ServerConn) []map[string][]string {
	var info *gosmo.ServerInfo
	if sc != nil && sc.Server != nil {
		info = sc.Server.Info()
	}
	switch {
	case sc.IsFabricDW():
		return []map[string][]string{everywhereProcedures, notOnSQLDatabaseProcedures}
	case info.IsDatabaseScoped():
		return []map[string][]string{everywhereProcedures, notOnFabricProcedures}
	case info.IsManagedInstance():
		return []map[string][]string{everywhereProcedures, notOnFabricProcedures, notOnSQLDatabaseProcedures, instanceProcedures}
	}
	return allSystemProcedureGroups
}

// systemParameters is the sys procedure name's parameters as "@name type",
// and whether the server binds them by position, from groups. System object
// names are lower case on every server.
func systemParameters(groups []map[string][]string, name string) (params []string, positional, ok bool) {
	name = strings.ToLower(name)
	for _, g := range groups {
		if params, ok = g[name]; ok {
			return params, extendedProcedures[name], true
		}
	}
	return nil, false, false
}

// supportedSystemProcedure reports whether a catalog's sys procedure may be
// offered under groups: listed in one of them, or in none at all.
func supportedSystemProcedure(groups []map[string][]string, name string) bool {
	if _, _, ok := systemParameters(groups, name); ok {
		return true
	}
	_, _, listed := systemParameters(allSystemProcedureGroups, name)
	return !listed
}

// knownSystemProcedures are groups' procedures: offered while the inventory
// is still loading, and Fabric's whole list, which reads none.
func knownSystemProcedures(groups []map[string][]string) (out []*gosmo.StoredProcedure) {
	for _, g := range groups {
		for name := range g {
			out = append(out, &gosmo.StoredProcedure{Schema: "sys", Name: name})
		}
	}
	return out
}
