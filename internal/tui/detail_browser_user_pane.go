package tui

func userDetailsInfo(_ *explorerNode, tab int) string {
	switch tab {
	case 1:
		return "Direct SQL role memberships only; public membership is implicit.\nNo nested-role or group expansion. Catalog visibility applies."
	case 2:
		return "Explicit database/schema/object/type/certificate/column permissions.\nNo role expansion or effective access. Catalog visibility applies."
	case 3:
		return "Owned schemas and database roles only; not a full object inventory.\nOwnership is not membership or a grant. Catalog visibility applies."
	default:
		return "SQL user identity; default schema resolves unqualified names.\nA default schema does not grant access. Catalog visibility applies."
	}
}
