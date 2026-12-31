package gate

// sets.go is the named right sets an action asks about, one function per action
// family so a set is never written twice and cannot drift. What each set may
// contain is docs/db-rules.md § Permission gating.

// DBScopedCredentialRights are what permits CREATE/ALTER/DROP DATABASE SCOPED
// CREDENTIAL: CONTROL on the database, and nothing else.
//
// The single entry is the point (why this is a function, not an inline
// ControlDB): all three statements succeed under GRANT CONTROL ON DATABASE and
// are refused under GRANT ALTER ON DATABASE, so AlterDatabase is deliberately
// absent, unlike every other database-scoped set; adding it "for symmetry" would
// offer New/Delete/Properties the server refuses. ALTER ANY CREDENTIAL is not
// the narrower twin: asked of a database, HAS_PERMS_BY_NAME reads it NULL, not 0,
// which a gate takes for "unknown" forever.
func DBScopedCredentialRights() []Right {
	return []Right{ControlDB}
}

// ExternalDataSourceCreateRights are what permits CREATE EXTERNAL DATA SOURCE
// without a CREDENTIAL; any one (probed on HealthClinic, 2026-12-31). Binding
// a credential needs DBScopedCredentialRights besides: under ALTER ANY
// EXTERNAL DATA SOURCE or ALTER the credentials are invisible and naming one
// is refused 46516.
func ExternalDataSourceCreateRights() []Right {
	return []Right{AlterAnyExtDataSource, AlterDatabase, ControlDB}
}

// DatabaseWriteRights are what permits the ALTER DATABASE-shaped writes every
// Database Properties page but Permissions makes — any one of them.
func DatabaseWriteRights() []Right {
	return []Right{AlterDatabase, ControlDB, AlterAnyDatabase}
}

// ObjectWriteRights are what permits a write aimed at one object in a schema
// (rename, new index, new statistics, dropping a part of a table). Any one of
// them. Dropping the object itself is ClassOneDropRights, moving it
// ClassOneTransferRights.
//
// The set reaches the object itself. A grant made directly on one table shows at
// no wider scope: such a principal reads 0 for every database- and schema-scope
// permission, so the four wider rights all deny and the action would be withheld
// from someone who can perform it. AlterOnObject speaks for them. OBJECT scope
// costs no per-object query: gosmo's object block reads the whole database in one
// pass, as a fourth part of the existing probe.
func ObjectWriteRights() []Right {
	return []Right{
		AlterDatabase, ControlDB, AlterAnySchema,
		AlterOnSchema, AlterOnObject,
	}
}

// ServiceBrokerWriteRights are what permits ALTER and DROP on one of the five
// schemaless Service Broker families. Any one of them.
//
// The narrow right comes first, for ItemOn's note; the two database-wide rights
// stay because ALTER on the database altered and dropped all seven families on
// majors 13, 14 and 17. ALTER ANY SCHEMA is absent: these objects have no
// schema, so it permits nothing, which is why ObjectWriteRights() cannot stand
// in (see TestSchemalessDatabaseOpsAreGated).
func ServiceBrokerWriteRights(narrow Right) []Right {
	return []Right{narrow, AlterDatabase, ControlDB}
}

// RouteWriteRights are what permits ALTER ROUTE and DROP ROUTE alike; Properties
// and Delete share one entry, unlike a queue's.
func RouteWriteRights() []Right {
	return ServiceBrokerWriteRights(AlterAnyRoute)
}

// BrokerPriorityWriteRights are what permits CREATE/ALTER/DROP BROKER PRIORITY:
// ALTER on the database, and the right that subsumes it.
//
// There is no narrow right to lead with (see AlterAnyMessageType's comment), so
// unlike other sets the note names ALTER, which the server checks.
func BrokerPriorityWriteRights() []Right {
	return []Right{AlterDatabase, ControlDB}
}

// QueueAlterRights are what permits ALTER QUEUE: the one Service Broker family
// that is a schema object (sys.objects type 'SQ'), so the ordinary object set
// fits. Probed live on majors 13, 14 and 17: ALTER on the queue, CONTROL on it,
// ALTER on its schema, ALTER ANY SCHEMA and ALTER or CONTROL on the database
// each altered it.
//
// Not what permits Delete (see ClassOneDropRights); never reuse one for both.
func QueueAlterRights() []Right { return ObjectWriteRights() }

// ClassOneDropRights are what permits DROP on a class-1 object standing on its
// own (table, view, procedure, function, sequence, synonym, queue):
// ObjectWriteRights minus the object-scoped ALTER. ALTER ON OBJECT::<name> alters
// and renames the object and is refused the drop (Msg 3701; a queue 15151), which
// needs CONTROL on the object or ALTER on its schema. A DENY of ALTER on the
// object refuses the rename (Msg 297) and not the drop; a DENY of CONTROL refuses
// both. Probed on 13 and 17, a queue on 14 too (TestLiveObjectOpsGate).
//
// What belongs to a table (column, key, constraint, index, statistic, trigger) is
// not here: ALTER on the table drops it, so ObjectWriteRights fits.
//
// CONTROL on the object is in the set and the object-scoped ALTER is not, the
// distinction ControlOnObject exists for: gosmo's object block matches CONTROL
// alongside whatever it asks about, so the ALTER map reads 1 for a holder of
// either, and AlterOnObject would offer the drop to every ALTER holder the
// server refuses. The CONTROL map answers only for a CONTROL grant and the
// object's owner, both allowed.
func ClassOneDropRights() []Right {
	return []Right{
		AlterDatabase, ControlDB, AlterAnySchema, AlterOnSchema,
		ControlOnObject,
	}
}

// ClassOneTransferRights are what permits Move to Schema on a class-1 object
// (every sys.objects family the tree offers a transfer on, queues included, but
// a rule or a default: objectTransferRights), and
// are neither of that family's other two sets: ALTER SCHEMA ... TRANSFER wants
// CONTROL on the object, which no ALTER substitutes for.
//
// With ALTER on the target schema held, CONTROL on the object, owning it,
// CONTROL on the source schema and CONTROL on the database each transfer it,
// while ALTER on the object, ALTER on the source schema, ALTER ANY SCHEMA,
// db_ddladmin and ALTER on the database are refused Msg 15151 (the split
// securableTransferRights found for a type and an XML schema collection). One set
// serves all families because the server checks the class, not the family.
//
// Two of the four permitting rights are deliberately missing. CONTROL on the
// source schema reads through gosmo's schema probe as ALTER, which ALTER alone
// also reads, so asking for it would offer the move to principals the server
// refuses; and the object's own CONTROL already covers its owner, since the
// object block records an owned object under every name it probes. As with
// ClassOneDropRights, a principal holding only CONTROL on the schema is not offered
// a move the server would allow. See docs/decisions.md § Permission gating.
func ClassOneTransferRights() []Right {
	return []Right{ControlOnObject, ControlDB}
}

// AgentWriteRights are what permits SQL Agent's job and schedule writes. Any one
// of them. Alerts and operators are AgentAdminRights'.
//
// Three facts shape this set; assuming any the other way breaks the gate:
//
//   - A sysadmin reads IS_ROLEMEMBER = 0 for all three SQLAgent* roles (it maps
//     to dbo, a member of none). Gating on the roles alone withholds every Agent
//     action from the login that certainly may perform them, hence CONTROL
//     SERVER.
//   - The roles nest, and IS_ROLEMEMBER resolves it: a member of
//     SQLAgentOperatorRole reads 1 for SQLAgentUserRole. The narrowest role is
//     the whole test for "or above".
//   - msdb db_owner is a real non-sysadmin case covered by neither.
//
// The order is the message, not the test: Item shows only rights[0] in a
// withheld note, so the narrowest sufficient right goes first. Leading with
// CONTROL SERVER would send a user who wants to create a job off to ask for
// sysadmin.
func AgentWriteRights() []Right {
	return []Right{SQLAgentUser, MsdbOwner, ControlServer}
}

// AgentAdminRights are what permits creating, changing or deleting an alert, an
// operator or a notification: every such procedure asks IS_SRVROLEMEMBER itself
// and refuses the SQLAgent* roles, msdb db_owner and CONTROL SERVER alike
// (Msg 15003; its text on 17, 2026-12-30).
func AgentAdminRights() []Right {
	return []Right{Sysadmin}
}

// AgentAlertReadRights are what permits reading SQL Agent's alerts (the Alerts
// folder, Alert Properties, an alert's or operator's notifications). Any one.
// msdb grants sysalerts, sysnotifications and every procedure listing them to
// SQLAgentOperatorRole only, so a Reader or User member is refused Msg 229
// (gosmo.Server.Alerts); db_owner and CONTROL SERVER read the tables
// directly. A sysadmin passes through CONTROL SERVER, as in AgentWriteRights.
func AgentAlertReadRights() []Right {
	return []Right{SQLAgentOperator, MsdbOwner, ControlServer}
}

// AgentPropertiesRights are what permits SQL Server Agent Properties' writes
// (sp_set_sqlagent_properties). EXECUTE on it is granted to nobody, so msdb
// db_owner runs it as owner, and sysadmin as sysadmin; CONTROL SERVER without
// sysadmin is refused partway (see Sysadmin), and SQLAgent* roles and public
// get Msg 229 (probed on 17).
func AgentPropertiesRights() []Right {
	return []Right{MsdbOwner, Sysadmin}
}

// DatabaseMailConfigRights are what permits configuring Database Mail
// (accounts, profiles, grants, parameters, Start/Stop, purging the log). Any
// one: no sysmail_* procedure checks sysadmin, so access is ordinary msdb
// permission, and CONTROL SERVER without sysadmin configures too (probed on 13
// and 17; docs/decisions.md).
func DatabaseMailConfigRights() []Right {
	return []Right{MsdbOwner, ControlServer}
}

// DatabaseMailSendRights are what permits sp_send_dbmail (Send Test E-Mail).
// DatabaseMailUserRole leads as the narrowest sufficient right (see
// AgentWriteRights on order); a member sends through profiles granted to them,
// the other two through any.
func DatabaseMailSendRights() []Right {
	return []Right{DatabaseMailUser, MsdbOwner, ControlServer}
}

// DatabaseMailLogReadRights are what permits reading msdb.dbo.sysmail_event_log
// (View Database Mail Log). SELECT on the view is granted to DatabaseMailUserRole
// alone; db_datareader, db_owner and CONTROL SERVER read it too, and a login
// holding none (public, msdb's guest) gets Msg 229 (probed on 17). A
// DatabaseMailUserRole member alone sees only its own items' events; the other
// three read the whole log (docs/decisions.md). An explicit GRANT SELECT on the
// view is not probed and reads as withheld.
func DatabaseMailLogReadRights() []Right {
	return []Right{DatabaseMailUser, MsdbDataReader, MsdbOwner, ControlServer}
}

// PolicyWriteRights are what permits a Policy Management write: creating,
// altering, renaming and deleting policies, conditions and categories, and the
// history retention and log-on-success settings. Any one.
//
// Unlike every other msdb set, neither MsdbOwner nor ControlServer is here. Both
// may execute the sp_syspolicy_* procedures, which then ask for the role or for
// dbo itself and refuse them with Msg 15003; a sysadmin is dbo in msdb (probed
// on 13, 14 and 17). Reading needs no right: the views are granted to public.
func PolicyWriteRights() []Right {
	return []Right{PolicyAdmin, Sysadmin}
}

// PolicyEnableRights are what permits turning Policy Management itself on or off
// (the Enabled setting). The role alone is not enough: the procedure alters
// msdb's syspolicy_event_queue as the caller, Msg 15151 (same probe). A member
// of both the role and msdb db_owner got past that, but two memberships together
// cannot be said here, so that login reads as withheld.
func PolicyEnableRights() []Right {
	return []Right{Sysadmin}
}
