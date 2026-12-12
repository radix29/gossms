package tui

func userDetailsInfo(_ *explorerNode, tab int) string {
	switch tab {
	case 1:
		return "Direct SQL role memberships; public is implicit.\nNo nested-role or group expansion. Catalog visibility applies."
	case 2:
		return "Explicit permissions: database, schema, supported objects, types, certificates and columns.\nNo role expansion or effective-access calculation. Catalog visibility applies."
	case 3:
		return "Owned schemas and database roles only; not a full object inventory.\nOwnership is not membership or a grant. Catalog visibility applies."
	default:
		return "SQL user identity; default schema resolves unqualified names.\nA default schema does not grant access. Catalog visibility applies."
	}
}
