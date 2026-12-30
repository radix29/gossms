package tui

import (
	"strings"

	gosmo "github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/config"
)

// tree_node_icons.go is the Object Explorer's glyphs: nodeIcon, which picks
// one for a node from its type and state in a style (Emoji, Symbols,
// Portable), and the substitutions a node's state makes (stopped session,
// publication kind). Each type's own glyphs, and whether it
// is a folder, are nodeKinds' columns (tree_node_kinds.go).

// nodeIcon returns the icon glyph for a node, in the given icon style.
// expanded only affects container ("folder") node types, which show a
// different glyph open vs. closed. style == config.IconStyleNone always
// returns 0 (no icon), which TreeView's Draw treats as "don't draw one".
// NodeAgentJobs (the "SQL Server Agent" node) gets a style-specific clock glyph
// rather than the generic folder icon its container status would give it, and
// a NodeSchemaGroup the schema glyph.
// d.IsPrimaryKey overrides the normal NodeColumn glyph with the primary-key
// glyph, since that's per-column data, not something Type alone expresses.
func nodeIcon(d nodeData, style config.IconStyle, expanded bool) rune {
	if style == config.IconStyleNone {
		return 0
	}
	if d.Type == NodeUsedByObject {
		d.Type, d.FuncType = dependencyObjectType(d.DependencyType)
	}
	if d.Type == NodeAgentJobs {
		if style == config.IconStyleEmoji {
			return '⏱'
		}
		return '◷'
	}
	if d.Type == NodeSchemaGroup {
		return objectIcon(NodeSchema, style)
	}
	if isContainerNode(d.Type) || listsFolder(d) {
		return folderIcon(style, expanded)
	}
	if d.Type == NodeColumn && d.IsPrimaryKey {
		return primaryKeyIcon(style)
	}
	if d.Type == NodeDatabase && d.conn.IsFabricDW() && !strings.EqualFold(d.DBName, "master") {
		if style == config.IconStyleEmoji {
			return '🏦'
		}
		return '⌂'
	}
	if d.Type == NodeFunction && d.FuncType == gosmo.FunctionTypeExternal && style == config.IconStyleEmoji {
		return '🐍'
	}
	if d.Type == NodeFunction && style != config.IconStyleEmoji {
		switch d.FuncType {
		case gosmo.FunctionTypeExternal:
			return 'λ'
		case gosmo.FunctionTypeInlineTable, gosmo.FunctionTypeTable, gosmo.FunctionTypeCLRTable:
			return 'F'
		}
	}
	if d.Type == NodeEventSession && !d.IsEnabled {
		return stoppedEventSessionIcon(style)
	}
	if d.Type == NodePublication {
		return publicationIcon(d.ReplPubType, style)
	}
	return objectIcon(d.Type, style)
}

// listsFolder reports whether d's Details list a folder (an External Data
// Source whose Location listingRoot lists: a host folder or Azure Storage; a
// OneLake Files node): the tree draws it as a folder, though it is a leaf.
func listsFolder(d nodeData) bool {
	return (d.Type == NodeExternalDataSource || d.Type == NodeOneLakeFiles) && d.LocalFolder
}

// nodeIconText requests emoji presentation for text-default pictographs.
// Only standardized emoji variations belong here: symbols such as the table's
// ▤ must keep their single-column presentation even in Emoji mode.
func nodeIconText(icon rune, style config.IconStyle) string {
	if style == config.IconStyleEmoji {
		switch icon {
		case '🖥', '🛢', '🏷', '🗝', '⚙', '⏱', '🗂', '✉', '🛎',
			'🛣', '🎚', '✔', '🗄', '🛡', '🗒', '⚠', '⏹':
			return string(icon) + "\uFE0F"
		}
	}
	return ""
}

// publicationIcon returns a NodePublication's glyph by its kind, as SSMS
// draws each kind its own: objectIcon's NodePublication glyph is the
// transactional one, and the other three substitute here.
func publicationIcon(t gosmo.PublicationType, style config.IconStyle) rune {
	emoji := style == config.IconStyleEmoji
	switch t {
	case gosmo.PublicationSnapshot:
		if emoji {
			return '📷'
		}
		return '◘'
	case gosmo.PublicationPeerToPeer:
		if emoji {
			return '🔁'
		}
		return '⇋'
	case gosmo.PublicationMerge:
		if emoji {
			return '🔀'
		}
		return '⋔'
	}
	return objectIcon(NodePublication, style)
}

// stoppedEventSessionIcon returns the glyph substituted for a NodeEventSession
// that is not running — the hollow twin of the running one. With visible icons,
// labels omit the state, as SSMS's do: mostly stopped sessions would crowd the
// names with suffixes. The projected row supplies the cue in MC Portable.
func stoppedEventSessionIcon(style config.IconStyle) rune {
	if style == config.IconStyleEmoji {
		return '⏹'
	}
	return '✧'
}

// primaryKeyIcon returns the glyph substituted for a primary-key column's
// normal NodeColumn icon — the 🗝/⚿ "Primary Key" glyph, shared with NodeKey
// (the same glyph a Keys-folder primary/unique key entry uses).
func primaryKeyIcon(style config.IconStyle) rune {
	if style == config.IconStyleEmoji {
		return '🗝'
	}
	return '⚿'
}

// folderIcon returns the container glyph for a style, open vs. closed.
func folderIcon(style config.IconStyle, expanded bool) rune {
	if style == config.IconStyleEmoji {
		if expanded {
			return '📂'
		}
		return '📁'
	}
	// Symbols and Portable share the same geometric folder glyphs.
	if expanded {
		return '▾'
	}
	return '▸'
}

// objectIcon returns the glyph for a concrete (non-container) node type.
func objectIcon(t NodeType, style config.IconStyle) rune {
	switch style {
	case config.IconStyleEmoji:
		return objectIconEmoji(t)
	case config.IconStylePortable:
		return objectIconPortable(t)
	default: // Symbols
		return objectIconSymbols(t)
	}
}

// objectIconEmoji and objectIconSymbols read nodeKinds' glyphs; '•' is the
// shared fallback for a type with none.
func objectIconEmoji(t NodeType) rune {
	if r := kindOf(t).emoji; r != 0 {
		return r
	}
	return '•'
}

func objectIconSymbols(t NodeType) rune {
	if r := kindOf(t).symbol; r != 0 {
		return r
	}
	return '•'
}

// objectIconPortable is the Symbols set with one substitution: a column (a
// table's or a view's) keeps the plain '•' bullet instead of the Symbols diamond.
func objectIconPortable(t NodeType) rune {
	if t == NodeColumn || t == NodeViewColumn {
		return '•'
	}
	return objectIconSymbols(t)
}

// dimmed reports whether the node is an enable-able object that is currently
// off, which the tree draws in the muted foreground (TreeNode.Dim). It is an
// allowlist because IsEnabled is false for every type that never sets it. A
// stopped event session is not here: its hollow glyph or MC suffix says so. A
// database (or snapshot) not ONLINE keeps its own glyph and is dimmed instead,
// as a disabled job is — OFFLINE, RESTORING, RECOVERING alike, since none can
// be browsed.
func (d nodeData) dimmed() bool {
	switch d.Type {
	case NodeDatabase, NodeDatabaseSnapshot:
		return d.IsOffline
	case NodeLogin:
		return d.LoginDisabled
	case NodeServerTrigger, NodeEndpoint, NodeBrokerQueue, NodePlanGuide,
		NodeDatabaseTrigger, NodeDatabaseAuditSpecification, NodeSecurityPolicy,
		NodeIndex, NodeTrigger, NodeCryptographicProvider, NodeAudit,
		NodeServerAuditSpecification, NodeAgentJob, NodeAgentSchedule,
		NodeAgentAlert, NodeAgentOperator, NodePolicy:
		return !d.IsEnabled
	}
	return false
}
