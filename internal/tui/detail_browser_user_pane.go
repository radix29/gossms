package tui

func userDetailsInfo(_ *explorerNode, tab int) string {
	switch tab {
	case 1:
		return "Direct SQL database role memberships. public is implicit; nested roles and group memberships are not expanded. Ctrl+PgUp/PgDn: tabs."
	case 2:
		return "Explicit SQL permissions assigned directly to this user: database, schema, supported objects, types, certificates and columns only. Other securable classes are omitted. No role expansion or effective-access calculation. Catalog visibility applies. Ctrl+PgUp/PgDn: tabs."
	case 3:
		return "Schemas and database roles owned by this user. Ownership is not membership; this is not an object ownership inventory. Catalog visibility applies. Ctrl+PgUp/PgDn: tabs."
	default:
		return "SQL database user identity. The default schema resolves unqualified names; it does not grant access. Ctrl+PgUp/PgDn switches tabs."
	}
}
