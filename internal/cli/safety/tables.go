package safety

import (
	"strings"

	"github.com/radix29/gossms/internal/cli/spec"
)

// readLeaders are statement leaders that change nothing: control flow, local
// variables, cursors over a query (the query itself is floored), messages,
// context switches.
var readLeaders = map[string]bool{
	"USE": true, "DECLARE": true, "PRINT": true, "RAISERROR": true, "THROW": true,
	"IF": true, "ELSE": true, "WHILE": true, "BREAK": true, "CONTINUE": true,
	"RETURN": true, "GOTO": true, "WAITFOR": true, "TRY": true, "CATCH": true,
	"OPEN": true, "CLOSE": true, "FETCH": true, "DEALLOCATE": true,
	"REVERT": true, "READTEXT": true,
}

// verbs are the statement verbs, a word or a phrase, and the class each gives
// (docs/cli.md § Safety). It is the one table both rules read, so a verb
// cannot be known to one and missing from the other: the leader rule gives a
// statement that opens with one its class, and the floor raises a statement
// containing one anywhere outside literals, comments and quoted identifiers —
// so one nested behind IF, ELSE, WHILE or BEGIN, where the statement splitter
// does not cut, still counts. A verb that is also a common name (SEND, MOVE,
// GET, END, ADD, COPY) is listed only as the phrase it begins, as NEXT VALUE FOR is,
// so a column named after it stays read; a single word that is a column name
// over-classifies, and the reason names the word. The longest phrase at a
// position wins.
//
// Verbs the leader rule handles itself (UPDATE STATISTICS, CREATE/ALTER/DROP
// of an administration object, BEGIN TRAN, …) are listed at the class the
// floor gives them.
//
// LOGIN is not a verb on its own: CREATE/ALTER/DROP before an administration
// object (adminObjects) raises to admin wherever it stands, and a bare login
// is a common column name.
var verbs = map[string]spec.Class{
	"INSERT": spec.ClassWrite, "UPDATE": spec.ClassWrite, "DELETE": spec.ClassWrite,
	"MERGE": spec.ClassWrite, "INTO": spec.ClassWrite, "RECEIVE": spec.ClassWrite,
	"WRITETEXT": spec.ClassWrite, "UPDATETEXT": spec.ClassWrite,
	"SEND ON CONVERSATION": spec.ClassWrite, "MOVE CONVERSATION": spec.ClassWrite,
	"GET CONVERSATION": spec.ClassWrite, "END CONVERSATION": spec.ClassWrite,
	"BEGIN DIALOG": spec.ClassWrite, "BEGIN CONVERSATION": spec.ClassWrite,
	"COPY INTO": spec.ClassWrite, // Fabric Warehouse and Synapse's bulk load

	"CREATE": spec.ClassDDL, "ALTER": spec.ClassDDL, "DROP": spec.ClassDDL,
	"TRUNCATE": spec.ClassDDL, "DISABLE": spec.ClassDDL, "ENABLE": spec.ClassDDL,
	"ADD SIGNATURE": spec.ClassDDL, "ADD COUNTER SIGNATURE": spec.ClassDDL,
	"ADD SENSITIVITY CLASSIFICATION": spec.ClassDDL,

	"KILL": spec.ClassAdmin, "SHUTDOWN": spec.ClassAdmin, "BACKUP": spec.ClassAdmin,
	"RESTORE": spec.ClassAdmin, "GRANT": spec.ClassAdmin, "DENY": spec.ClassAdmin,
	"REVOKE": spec.ClassAdmin, "RECONFIGURE": spec.ClassAdmin, "CHECKPOINT": spec.ClassAdmin,
	"SETUSER": spec.ClassAdmin,
}

// verbForm is one verbs entry split into its words.
type verbForm struct {
	name  string
	words []string
	class spec.Class
}

// verbsByFirst indexes verbs by their first word.
var verbsByFirst = func() map[string][]verbForm {
	m := map[string][]verbForm{}
	for name, c := range verbs {
		words := strings.Fields(name)
		m[words[0]] = append(m[words[0]], verbForm{name, words, c})
	}
	return m
}()

// moduleTypes are the objects CREATE/ALTER of which must be alone in their
// batch: everything after the header is the body.
var moduleTypes = map[string]bool{
	"PROCEDURE": true, "PROC": true, "FUNCTION": true, "TRIGGER": true, "VIEW": true,
}

// indexModifiers stand between CREATE and INDEX.
var indexModifiers = map[string]bool{
	"UNIQUE": true, "CLUSTERED": true, "NONCLUSTERED": true, "COLUMNSTORE": true,
	"PRIMARY": true, "SPATIAL": true,
}

// objectWords continue an object type word into a longer one, keyed by the
// type so far: ALTER DATABASE SCOPED CONFIGURATION, CREATE MASTER KEY.
var objectWords = map[string]bool{
	"DATABASE SCOPED": true, "DATABASE SCOPED CONFIGURATION": true, "DATABASE SCOPED CREDENTIAL": true,
	"DATABASE AUDIT": true, "DATABASE ENCRYPTION": true, "DATABASE ENCRYPTION KEY": true,
	"SERVER CONFIGURATION": true, "SERVER AUDIT": true, "SERVER ROLE": true,
	"AVAILABILITY GROUP": true, "APPLICATION ROLE": true, "MASTER KEY": true,
	"SYMMETRIC KEY": true, "ASYMMETRIC KEY": true, "EVENT SESSION": true,
	"RESOURCE POOL": true, "RESOURCE GOVERNOR": true, "WORKLOAD GROUP": true,
	"FULLTEXT CATALOG": true, "FULLTEXT INDEX": true, "FULLTEXT STOPLIST": true,
	"CRYPTOGRAPHIC PROVIDER": true, "EXTERNAL RESOURCE": true, "EXTERNAL RESOURCE POOL": true,
	"COUNTER SIGNATURE": true, "SENSITIVITY CLASSIFICATION": true, "SERVICE MASTER": true, "SERVICE MASTER KEY": true, "XML INDEX": true, "SELECTIVE XML": true,
	"SELECTIVE XML INDEX": true, "XML SCHEMA": true, "XML SCHEMA COLLECTION": true,
}

// unnamedObjects are the object types that name no object: ALTER SERVER
// CONFIGURATION SET …, not an object called SET; ALTER MASTER KEY
// REGENERATE …, not one called REGENERATE.
var unnamedObjects = map[string]bool{
	"DATABASE SCOPED CONFIGURATION": true, "SERVER CONFIGURATION": true, "RESOURCE GOVERNOR": true,
	"DATABASE ENCRYPTION KEY": true, "MASTER KEY": true, "SERVICE MASTER KEY": true,
}

// adminObjects make CREATE/ALTER/DROP of them admin: databases, the server,
// security principals and secrets, high availability, resource governance and
// event sessions. Keyed by the object type word, or by the whole type
// (objectType) where the word alone is not admin: SERVICE MASTER KEY, but a
// Service Broker SERVICE is ddl.
var adminObjects = map[string]bool{
	"DATABASE": true, "SERVER": true, "LOGIN": true, "USER": true, "ROLE": true,
	"APPLICATION": true, "AUTHORIZATION": true, "CERTIFICATE": true, "CREDENTIAL": true,
	"MASTER": true, "SYMMETRIC": true, "ASYMMETRIC": true, "CRYPTOGRAPHIC": true,
	"ENDPOINT": true, "AVAILABILITY": true, "RESOURCE": true, "WORKLOAD": true,
	"EVENT": true, "SERVICE MASTER KEY": true,
}

// notInTransactionObjects are the CREATE/ALTER/DROP objects SQL Server refuses
// inside a user transaction, every form of them (notInTransaction holds the
// other refused statements, EVENT SESSION among them). Every DATABASE form is
// listed, scoped configuration included: a refusal is cheaper than a partial
// commit.
var notInTransactionObjects = map[string]bool{
	"DATABASE": true, "FULLTEXT": true,
}

// dbccRead is the DBCC read allow-list; every other DBCC command is admin.
var dbccRead = map[string]bool{
	"SHOW_STATISTICS": true, "SQLPERF": true, "TRACESTATUS": true, "OPENTRAN": true,
	"INPUTBUFFER": true, "USEROPTIONS": true,
}

// readSystemProcs are the resource-database procedures that only read:
// catalog and help procedures, session and lock lists, the error log. Names
// are lower-cased. Each is read only where the server resolves the name to
// the system procedure (readProcedure) — an sp_ one with no schema, or dbo or
// sys; an xp_ one with no schema, sys, or master.dbo: evil.sp_who, and
// dbo.xp_msver outside master, are the user's own procedure.
//
// Not here, though they look like reads: sp_WhoIsActive and sp_block are user
// code installed by whoever installed them (sp_WhoIsActive inserts into its
// @destination_table), and sp_monitor updates master.dbo.spt_monitor.
var readSystemProcs = map[string]bool{
	"sp_help": true, "sp_helptext": true, "sp_helpindex": true, "sp_helpdb": true,
	"sp_helpfile": true, "sp_helpfilegroup": true, "sp_helpconstraint": true,
	"sp_helprotect": true, "sp_helpuser": true, "sp_helplogins": true, "sp_helprole": true,
	"sp_helprolemember": true, "sp_helpsrvrole": true, "sp_helpsrvrolemember": true,
	"sp_helpserver": true, "sp_helpstats": true, "sp_helptrigger": true, "sp_helpsort": true,
	"sp_helpdevice": true, "sp_spaceused": true, "sp_who": true, "sp_who2": true,
	"sp_lock": true, "sp_columns": true,
	"sp_tables": true, "sp_stored_procedures": true, "sp_fkeys": true, "sp_pkeys": true,
	"sp_statistics": true, "sp_server_info": true, "sp_databases": true, "sp_depends": true,
	"sp_describe_first_result_set": true, "sp_describe_undeclared_parameters": true,
	"sp_readerrorlog": true, "sp_server_diagnostics": true,
	"xp_readerrorlog": true, "xp_fixeddrives": true, "xp_msver": true,
}

// readMsdbProcs are the Agent procedures that only read. They live in msdb,
// not the resource database, so outside msdb an unqualified sp_help_job
// resolves to the current database's dbo.sp_help_job. The classifier runs
// without connecting and cannot know the session's database, so each is read
// only as msdb.dbo.<name> or msdb..<name> (readProcedure).
var readMsdbProcs = map[string]bool{
	"sp_help_job": true, "sp_help_jobhistory": true, "sp_help_jobstep": true,
	"sp_help_schedule": true, "sp_help_jobactivity": true, "sp_help_jobschedule": true,
}

// ddlProcs are the system procedures that do what a ddl statement does, each
// with the reason a classified call gives: sp_updatestats is UPDATE STATISTICS
// over every table, sp_createstats CREATE STATISTICS — so maint update-stats
// --all and query run agree (D1); sp_rename is ALTER … WITH NAME, sp_addtype
// CREATE TYPE, sp_bindrule and sp_tableoption an ALTER TABLE. sp_rename of a
// database and sp_settriggerorder of a server trigger are admin
// (execTarget).
var ddlProcs = map[string]string{
	"sp_updatestats": "changes statistics", "sp_createstats": "changes statistics",
	"sp_autostats": "changes statistics",

	"sp_rename": "changes the schema", "sp_refreshview": "changes the schema",
	"sp_refreshsqlmodule": "changes the schema", "sp_recompile": "changes the schema",
	"sp_addextendedproperty": "changes the schema", "sp_updateextendedproperty": "changes the schema",
	"sp_dropextendedproperty": "changes the schema", "sp_bindrule": "changes the schema",
	"sp_unbindrule": "changes the schema", "sp_bindefault": "changes the schema",
	"sp_unbindefault": "changes the schema", "sp_settriggerorder": "changes the schema",
	"sp_tableoption": "changes the schema", "sp_indexoption": "changes the schema",
	"sp_changeobjectowner": "changes the schema", "sp_addtype": "changes the schema",
	"sp_droptype": "changes the schema", "sp_create_plan_guide": "changes the schema",
	"sp_create_plan_guide_from_handle": "changes the schema", "sp_control_plan_guide": "changes the schema",
}

// adminProcs are system procedures that change the server, its security or its
// databases. Every xp_ procedure not in readSystemProcs, every sp_trace_ and sp_OA
// procedure, every procedure msdb ships (msdbProcs: Agent, Database Mail, backup
// history, log shipping, …) and every sp_ one called as msdb.<schema>.<name> is
// admin too.
var adminProcs = map[string]bool{
	"sp_configure": true, "sp_addlogin": true, "sp_droplogin": true, "sp_password": true,
	"sp_grantlogin": true, "sp_revokelogin": true, "sp_denylogin": true,
	"sp_addsrvrolemember": true, "sp_dropsrvrolemember": true, "sp_addrolemember": true,
	"sp_droprolemember": true, "sp_addrole": true, "sp_droprole": true, "sp_adduser": true,
	"sp_dropuser": true, "sp_grantdbaccess": true, "sp_revokedbaccess": true,
	"sp_changedbowner": true, "sp_change_users_login": true, "sp_addlinkedserver": true,
	"sp_dropserver": true, "sp_addlinkedsrvlogin": true, "sp_droplinkedsrvlogin": true,
	"sp_serveroption": true, "sp_dboption": true, "sp_detach_db": true, "sp_attach_db": true,
	"sp_attach_single_file_db": true, "sp_renamedb": true, "sp_procoption": true,
	"sp_addumpdevice": true, "sp_dropdevice": true, "sp_cycle_errorlog": true,
	"sp_setapprole": true, "sp_addmessage": true, "sp_altermessage": true,
	"sp_dropmessage": true,
}
