package sqlparse

import (
	"slices"

	"github.com/radix29/gossms/internal/sqltext"
)

// option_list.go reads the parenthesised option lists of DDL: an index's or a
// table's WITH (...) and SET (...), and the groups inside ALTER DATABASE ...
// SET's options. Which options a list takes is the caller's to know.

// OptionOwner is what an option list belongs to.
type OptionOwner uint8

const (
	OptionsDatabase              OptionOwner = iota // ALTER DATABASE d SET option (
	OptionsIndex                                    // CREATE INDEX ... WITH (
	OptionsColumnstore                              // CREATE ... COLUMNSTORE INDEX ... WITH (
	OptionsXMLIndex                                 // CREATE [PRIMARY] XML INDEX ... WITH (
	OptionsSpatialIndex                             // CREATE SPATIAL INDEX ... WITH (
	OptionsJSONIndex                                // CREATE JSON INDEX ... WITH (
	OptionsVectorIndex                              // CREATE VECTOR INDEX ... WITH (
	OptionsFullTextIndex                            // CREATE FULLTEXT INDEX ... WITH, its parentheses optional
	OptionsRebuild                                  // ALTER INDEX ... REBUILD WITH (
	OptionsRebuildPartition                         // ... REBUILD PARTITION = n WITH (
	OptionsReorganize                               // ... REORGANIZE WITH (
	OptionsResume                                   // ... RESUME WITH (
	OptionsIndexSet                                 // ALTER INDEX ... SET (
	OptionsDropIndex                                // DROP INDEX, or a constraint, ... WITH (
	OptionsAddConstraint                            // ALTER TABLE ... ADD CONSTRAINT ... WITH (
	OptionsInline                                   // a key or index in a CREATE TABLE or DECLARE
	OptionsInlineColumnstore                        // a columnstore index there
	OptionsTypeKey                                  // a key in a CREATE TYPE ... AS TABLE
	OptionsHash                                     // a hash index
	OptionsTable                                    // CREATE TABLE (...) WITH (
	OptionsTableType                                // CREATE TYPE ... AS TABLE (...) WITH (
	OptionsTableSet                                 // ALTER TABLE ... SET (
	OptionsTableRebuild                             // ALTER TABLE ... REBUILD WITH (
	OptionsTableRebuildPartition                    // ... REBUILD PARTITION = n WITH (
	OptionsAlterColumn                              // ALTER TABLE ... ALTER COLUMN ... WITH (
	OptionsSwitch                                   // ALTER TABLE ... SWITCH ... WITH (
	OptionsChangeTracking                           // ALTER TABLE ... ENABLE CHANGE_TRACKING WITH (
	OptionsExternalFileFormat                       // CREATE EXTERNAL FILE FORMAT ... WITH (
	OptionsStatistics                               // CREATE STATISTICS ... WITH, unparenthesised
	OptionsView                                     // CREATE VIEW ... WITH, unparenthesised as the rest
	OptionsProcedure                                // CREATE PROCEDURE ... WITH
	OptionsScalarFunction                           // CREATE FUNCTION ... RETURNS type WITH
	OptionsInlineFunction                           // ... RETURNS TABLE WITH
	OptionsTableFunction                            // ... RETURNS @t TABLE (...) WITH
	OptionsTrigger                                  // CREATE TRIGGER ... ON table WITH
	OptionsDDLTrigger                               // ... ON DATABASE or ALL SERVER WITH
	OptionsHintSource                               // FROM, JOIN, APPLY or USING t WITH (, read by TableHintsAt as the rest
	OptionsHintInsert                               // INSERT t WITH (
	OptionsHintUpdate                               // UPDATE or DELETE t WITH (
	OptionsHintMerge                                // MERGE t WITH (
	OptionsExec                                     // EXEC p ... WITH, unparenthesised, read by CallPlaceAt as the rest
	OptionsInsertExec                               // INSERT t EXEC p ... WITH
	OptionsExecString                               // EXEC ('...') WITH
	OptionOwners                                    // how many there are
)

// OptionList is a position inside such a list.
type OptionList struct {
	Owner OptionOwner
	// Path is the options whose own group the position is in, outermost first:
	// ONLINE = ON (WAIT_AT_LOW_PRIORITY ( has two. A database's starts with the
	// option after SET.
	Path [][]string
	// Items are the innermost list's, as Setting.Items has them.
	Items [][]string
	// Tessellation is a spatial index's USING, upper-cased: GEOMETRY_GRID.
	Tessellation string
	// Table is the table a list of hints is on (TableHintsAt).
	Table FromRef
	// Bare reports a list without parentheses, which nothing closes.
	Bare bool
}

// OptionListAt reads buf[start:at], a statement up to the name being typed. ok
// is false outside every option list it knows.
func OptionListAt(buf []rune, start, at int) (l OptionList, ok bool) {
	groups := optionGroups(buf, start, at)
	if owner, bare := bareOptionOwner(groups[0]); bare && len(groups) == 1 {
		if with := slices.Index(groups[0], "WITH"); with >= 0 {
			return OptionList{Owner: owner, Bare: true, Items: splitItems(withoutQualifierWords(groups[0][with+1:]))}, true
		}
	}
	if len(groups) < 2 {
		return l, false
	}
	owner, from, ok := optionOwner(groups[0], groups[1:len(groups)-1])
	if !ok {
		return l, false
	}
	l.Owner = owner
	if using := slices.Index(groups[0], "USING"); owner == OptionsSpatialIndex && using >= 0 {
		l.Tessellation = groups[0][using+1] // before the WITH that ends it
	}
	for _, words := range groups[from : len(groups)-1] {
		items := splitItems(words)
		l.Path = append(l.Path, items[len(items)-1])
	}
	if owner == OptionsDatabase {
		first := &l.Path[0]
		if set := slices.Index(*first, "SET"); set >= 0 {
			*first = (*first)[set+1:]
		}
	}
	l.Items = splitItems(withoutQualifierWords(groups[len(groups)-1]))
	return l, true
}

// bareOptionOwner is the owner of the list a statement's WITH takes without
// parentheses, lead being its words outside any.
func bareOptionOwner(lead []string) (owner OptionOwner, ok bool) {
	switch {
	case len(lead) < 4 || lead[0] != "CREATE":
		return 0, false
	case lead[1] == "FULLTEXT":
		return OptionsFullTextIndex, lead[2] == "INDEX"
	}
	return OptionsStatistics, lead[1] == "STATISTICS"
}

// ModuleOptionsAt reads buf[start:at], a view's, procedure's, function's or
// trigger's header up to the name being typed. ok is false outside its WITH
// options: before the WITH, and from the body's AS (or a trigger's FOR) on.
func ModuleOptionsAt(buf []rune, start, at int) (l OptionList, ok bool) {
	groups := optionGroups(buf, start, at)
	if len(groups) != 1 {
		return l, false
	}
	owner, with, ok := moduleOwner(groups[0])
	if !ok {
		return l, false
	}
	words := groups[0][with+1:]
	for i, w := range words {
		if w == "FOR" && owner == OptionsProcedure && (i+1 == len(words) || i+2 == len(words) && words[i+1] == "REPLICATION") {
			return OptionList{Owner: owner, Items: [][]string{words[i:]}}, true // after the options, before AS
		}
		if w == "AS" && (i == 0 || words[i-1] != "EXECUTE" && words[i-1] != "EXEC") ||
			w == "FOR" || w == "AFTER" || w == "INSTEAD" || w == "BEGIN" || w == "RETURN" {
			return l, false
		}
	}
	return OptionList{Owner: owner, Items: splitItems(withoutQualifierWords(words))}, true
}

// moduleOwner is the owner of the WITH at lead[with], the first after a
// module's name, when no body starts before it.
func moduleOwner(lead []string) (owner OptionOwner, with int, ok bool) {
	kind := 1
	switch {
	case len(lead) > 3 && lead[0] == "CREATE" && lead[1] == "OR" && lead[2] == "ALTER":
		kind = 3
	case len(lead) < 3 || lead[0] != "CREATE" && lead[0] != "ALTER":
		return 0, 0, false
	}
	with = slices.Index(lead[kind+1:], "WITH")
	if with < 0 {
		return 0, 0, false
	}
	with += kind + 1
	header := lead[kind+1 : with]
	for i, w := range header {
		if w == "AS" && (i == 0 || !HasSigil(header[i-1])) { // not a parameter's AS
			return 0, 0, false
		}
	}
	switch lead[kind] {
	case "VIEW":
		return OptionsView, with, true
	case "PROC", "PROCEDURE":
		return OptionsProcedure, with, true
	case "FUNCTION":
		r := slices.Index(header, "RETURNS")
		switch {
		case r < 0 || r+1 >= len(header):
		case header[r+1] == "TABLE":
			return OptionsInlineFunction, with, r+2 == len(header) // not a CLR function's TABLE (...)
		case HasSigil(header[r+1]):
			return OptionsTableFunction, with, true
		default:
			return OptionsScalarFunction, with, true
		}
	case "TRIGGER":
		if on := slices.Index(header, "ON"); on >= 0 && on+1 < len(header) {
			if header[on+1] == "DATABASE" || header[on+1] == "ALL" {
				return OptionsDDLTrigger, with, true
			}
			return OptionsTrigger, with, true
		}
	}
	return 0, 0, false
}

// optionGroups is the words outside parentheses, then those of each group open
// at at, outermost first. A closed group is a SettingGroup in the one it is in.
func optionGroups(buf []rune, start, at int) [][]string {
	groups := [][]string{nil}
	for pos := start; pos < at; {
		tok, _ := sqltext.Next(buf, pos, at, sqltext.State{})
		if tok.Kind == sqltext.KindEnd {
			break
		}
		pos = tok.End
		word, ok := settingWord(buf, tok)
		if !ok {
			continue
		}
		last := len(groups) - 1
		switch {
		case word == "(":
			groups = append(groups, nil)
		case word != ")":
			groups[last] = append(groups[last], word)
		case last > 0:
			groups = groups[:last]
			groups[last-1] = append(groups[last-1], SettingGroup)
		}
	}
	return groups
}

// optionOwner names the owner of the list that lead, the statement's words
// outside parentheses, or the first of inner, the open groups after it, ends at.
// from is the first group of OptionList.Path, counting lead.
func optionOwner(lead []string, inner [][]string) (owner OptionOwner, from int, ok bool) {
	if len(lead) < 3 {
		return 0, 0, false
	}
	last := lead[len(lead)-1]
	switch lead[0] {
	case "ALTER":
		switch lead[1] {
		case "DATABASE":
			return OptionsDatabase, 0, len(lead) > 4 && lead[3] == "SET"
		case "INDEX":
			owner, ok = alterIndexOptions(lead[2:], last)
			return owner, 1, ok
		case "TABLE":
			owner, ok = alterTableOptions(lead[2:], last)
			return owner, 1, ok
		}
	case "DROP":
		return OptionsDropIndex, 1, lead[1] == "INDEX" && last == "WITH"
	case "CREATE":
		if lead[1] == "EXTERNAL" {
			return OptionsExternalFileFormat, 1, len(lead) > 5 && lead[2] == "FILE" && lead[3] == "FORMAT" && last == "WITH"
		}
		if lead[1] != "TABLE" && lead[1] != "TYPE" {
			owner, ok = createIndexOptions(lead)
			return owner, 1, ok
		}
	case "DECLARE":
	default:
		return 0, 0, false
	}
	// The groups of a table's definition: its elements', then its own WITH.
	if slices.Contains(lead, "SELECT") { // CREATE TABLE t AS SELECT
		return 0, 0, false
	}
	typ := lead[1] == "TYPE"
	if lead[0] == "CREATE" && slices.Contains(lead, SettingGroup) {
		if typ {
			return OptionsTableType, 1, last == "WITH"
		}
		return OptionsTable, 1, last == "WITH"
	}
	if lead[1] != "TABLE" && last != "TABLE" || len(inner) == 0 {
		return 0, 0, false
	}
	items := splitItems(inner[0])
	owner, ok = keyOptions(items[len(items)-1], OptionsInline)
	if typ && owner == OptionsInline {
		owner = OptionsTypeKey
	}
	return owner, 2, ok
}

// createIndexOptions is the owner after CREATE ... INDEX ... WITH.
func createIndexOptions(lead []string) (OptionOwner, bool) {
	index := slices.Index(lead, "INDEX")
	if index < 0 || lead[len(lead)-1] != "WITH" {
		return 0, false
	}
	owner := OptionsIndex
	for _, w := range lead[1:index] {
		switch w {
		case "COLUMNSTORE":
			owner = OptionsColumnstore
		case "XML":
			owner = OptionsXMLIndex
		case "SPATIAL":
			owner = OptionsSpatialIndex
		case "JSON":
			owner = OptionsJSONIndex
		case "VECTOR":
			owner = OptionsVectorIndex
		case "FULLTEXT":
			owner = OptionsFullTextIndex
		case "UNIQUE", "CLUSTERED", "NONCLUSTERED", "PRIMARY":
		default:
			return 0, false
		}
	}
	return owner, true
}

// alterIndexOptions is the owner after ALTER INDEX, words being those past it.
func alterIndexOptions(words []string, last string) (OptionOwner, bool) {
	on := slices.Index(words, "ON")
	if on < 0 {
		return 0, false
	}
	action := afterName(words[on+1:])
	switch {
	case len(action) == 0:
	case action[0] == "SET":
		return OptionsIndexSet, len(action) == 1
	case last != "WITH":
	case action[0] == "REBUILD":
		if onePartition(action) {
			return OptionsRebuildPartition, true
		}
		return OptionsRebuild, true
	case action[0] == "REORGANIZE":
		return OptionsReorganize, true
	case action[0] == "RESUME":
		return OptionsResume, true
	}
	return 0, false
}

// alterTableOptions is alterIndexOptions for ALTER TABLE.
func alterTableOptions(words []string, last string) (OptionOwner, bool) {
	action := afterName(words)
	if len(action) > 2 && action[0] == "WITH" { // CHECK or NOCHECK
		action = action[2:]
	}
	switch {
	case len(action) == 0:
	case action[0] == "SET":
		return OptionsTableSet, len(action) == 1
	case last != "WITH" || len(action) < 2:
	case action[0] == "REBUILD":
		if onePartition(action) {
			return OptionsTableRebuildPartition, true
		}
		return OptionsTableRebuild, true
	case action[0] == "ADD":
		items := splitItems(action[1:])
		return keyOptions(items[len(items)-1], OptionsAddConstraint)
	case action[0] == "DROP":
		return OptionsDropIndex, action[1] != "COLUMN"
	case action[0] == "ALTER" && action[1] == "INDEX":
		return OptionsHash, true
	case action[0] == "ALTER":
		return OptionsAlterColumn, !maskOrEncryption(action)
	case action[0] == "SWITCH":
		return OptionsSwitch, true
	case action[0] == "ENABLE":
		return OptionsChangeTracking, action[1] == "CHANGE_TRACKING"
	}
	return 0, false
}

// keyOptions is the owner after the WITH that ends item, a key constraint or an
// index of a table's definition; rowstore is an ordinary one's.
func keyOptions(item []string, rowstore OptionOwner) (OptionOwner, bool) {
	if len(item) == 0 || item[len(item)-1] != "WITH" || maskOrEncryption(item) {
		return 0, false
	}
	switch {
	case slices.Contains(item, "HASH"):
		return OptionsHash, true
	case slices.Contains(item, "COLUMNSTORE"):
		return OptionsInlineColumnstore, true
	}
	return rowstore, slices.ContainsFunc(item, func(w string) bool { return w == "PRIMARY" || w == "UNIQUE" || w == "INDEX" })
}

// maskOrEncryption reports words ending in the WITH of a column's MASKED or
// ENCRYPTED, whose group is no option list.
func maskOrEncryption(words []string) bool {
	return len(words) > 1 && (words[len(words)-2] == "MASKED" || words[len(words)-2] == "ENCRYPTED")
}

// onePartition reports a REBUILD PARTITION = of one partition, not ALL.
func onePartition(action []string) bool {
	return len(action) > 3 && action[1] == "PARTITION" && action[3] != "ALL"
}

// afterName is words past the dotted name they start with.
func afterName(words []string) []string {
	i := 1
	for i < len(words) && words[i] == "." {
		if i++; i < len(words) && words[i] != "." { // "db..t"
			i++
		}
	}
	return words[min(i, len(words)):]
}
