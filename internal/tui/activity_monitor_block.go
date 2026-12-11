package tui

import (
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/radix29/gossms/internal/query"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls"
	"github.com/radix29/tuikit/core"
)

type blockGridRows struct {
	query.ResultSet
	treeCol, typeCol, blockerCol, resourceCol, sqlCol, commandCol int
	prefixes                                                      []string
}

func newBlockGridRows(set query.ResultSet) blockGridRows {
	source := blockGridRows{
		ResultSet:   set,
		treeCol:     slices.Index(set.Columns, "blktree"),
		typeCol:     slices.Index(set.Columns, "type"),
		blockerCol:  slices.Index(set.Columns, "blocking_spid"),
		resourceCol: slices.Index(set.Columns, "wait resource"),
		sqlCol:      slices.Index(set.Columns, "sql text"),
		commandCol:  slices.Index(set.Columns, "command"),
	}
	source.Rows = slices.Clone(set.Rows)
	source.ColumnTypes = slices.Clone(set.ColumnTypes)
	source.prefixes = make([]string, len(set.Rows))
	sqlCol := source.sqlCol
	for row, cells := range set.Rows {
		if sqlCol >= 0 && sqlCol < len(cells) && sqlCol < len(set.ColumnTypes) &&
			strings.EqualFold(set.ColumnTypes[sqlCol], "xml") && !set.IsNull(row, sqlCol) {
			if body, ok := blockSQLText(cells[sqlCol]); ok {
				cells = slices.Clone(cells)
				cells[sqlCol] = body
				source.Rows[row] = cells
				source.ColumnTypes[sqlCol] = "nvarchar(max)"
			}
		}
		col := source.treeCol
		if col < 0 || col >= len(cells) || set.IsNull(row, col) {
			continue
		}
		fields := strings.Fields(cells[col])
		if len(fields) == 0 {
			continue
		}
		value := fields[len(fields)-1]
		if _, err := strconv.Atoi(value); err != nil {
			continue
		}
		at := strings.LastIndex(cells[col], value)
		prefix := cells[col][:at]
		if strings.Trim(prefix, " \t|-│├└─") != "" {
			continue
		}
		source.prefixes[row] = prefix
		source.Rows[row] = slices.Clone(cells)
		source.Rows[row][col] = value
	}
	compactBlockPrefixes(source.prefixes)
	return source
}

func blockSQLText(raw string) (string, bool) {
	body, ok := strings.CutPrefix(raw, "<?query --")
	if !ok {
		return "", false
	}
	if strings.HasSuffix(body, "--?&gt;") {
		// The procedure's own '?>' closes the PI early. SQL Server serializes
		// the remainder as XML text; entities inside the PI must stay literal.
		head, tail, found := strings.Cut(body, "?>")
		if !found {
			return "", false
		}
		var decoded strings.Builder
		decoded.WriteString(head)
		decoded.WriteString("?>")
		reader := xml.NewDecoder(strings.NewReader(tail))
		for {
			token, err := reader.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "", false
			}
			text, ok := token.(xml.CharData)
			if !ok {
				return "", false
			}
			decoded.Write(text)
		}
		body = decoded.String()
	}
	body, ok = strings.CutSuffix(body, "--?>")
	if !ok {
		return "", false
	}
	if strings.HasPrefix(body, "\r\n") {
		body = strings.TrimPrefix(body, "\r\n")
	} else {
		body = strings.TrimPrefix(body, "\n")
	}
	if strings.HasSuffix(body, "\r\n") {
		body = strings.TrimSuffix(body, "\r\n")
	} else {
		body = strings.TrimSuffix(body, "\n")
	}
	return body, true
}

func compactBlockPrefixes(prefixes []string) {
	depths := make([]int, len(prefixes))
	legacy := make([]bool, len(prefixes))
	maxDepth := 0
	for row, prefix := range prefixes {
		depths[row] = core.DisplayWidth(prefix) / 3
		if stem, ok := strings.CutSuffix(prefix, "|------  "); ok &&
			strings.ReplaceAll(stem, "|         ", "") == "" {
			depths[row], legacy[row] = len(stem)/len("|         ")+1, true
		}
		maxDepth = max(maxDepth, depths[row])
	}
	last := make([]bool, len(prefixes))
	var stack []int
	for row := len(prefixes) - 1; row >= 0; row-- {
		for len(stack) > 0 && depths[stack[len(stack)-1]] > depths[row] {
			stack = stack[:len(stack)-1]
		}
		last[row] = len(stack) == 0 || depths[stack[len(stack)-1]] < depths[row]
		stack = append(stack, row)
	}
	continuation := make([]bool, maxDepth)
	for i := range continuation {
		continuation[i] = true
	}
	for row, depth := range depths {
		if depth == 0 {
			continue
		}
		if legacy[row] {
			var prefix strings.Builder
			core.AppendTreePrefix(&prefix, core.TreePrefixRow{
				Depth: depth, LastSibling: last[row], Continuation: continuation[:depth-1],
			}, core.TreePrefixLayout{ChildLeaf: 3, LevelWidth: 3})
			prefixes[row] = prefix.String()
		}
		continuation[depth-1] = !last[row]
	}
}

func (s blockGridRows) CellPrefix(row, col int) string {
	if col == s.treeCol && row >= 0 && row < len(s.prefixes) {
		return s.prefixes[row]
	}
	return ""
}

func (s blockGridRows) CellTooltip(row, col int) string {
	if row < 0 || row >= len(s.Rows) ||
		col < 0 || col >= len(s.Rows[row]) || s.IsNull(row, col) {
		return ""
	}
	if col != s.typeCol {
		return ""
	}
	blocker := 0
	if c := s.blockerCol; c >= 0 && c < len(s.Rows[row]) && !s.IsNull(row, c) {
		blocker, _ = strconv.Atoi(s.Rows[row][c])
	}
	resource := ""
	if c := s.resourceCol; c >= 0 && c < len(s.Rows[row]) && !s.IsNull(row, c) {
		resource = s.Rows[row][c]
	}
	statement := ""
	if c := s.sqlCol; c >= 0 && c < len(s.Rows[row]) && !s.IsNull(row, c) {
		statement = s.Rows[row][c]
	}
	command := ""
	if c := s.commandCol; c >= 0 && c < len(s.Rows[row]) && !s.IsNull(row, c) {
		command = s.Rows[row][c]
	}
	switch strings.ToUpper(strings.TrimSpace(command)) {
	case "", "EXEC", "EXECUTE":
		command = blockSQLCommand(statement)
	default:
		command = blockStatementCommand(command)
	}
	return blockWaitTooltip(s.Rows[row][col], blocker, resource, command)
}

// Meanings follow Microsoft Learn's sys.dm_os_wait_stats and locking guide:
// https://learn.microsoft.com/en-us/sql/relational-databases/system-dynamic-management-views/sys-dm-os-wait-stats-transact-sql
// https://learn.microsoft.com/en-us/sql/relational-databases/sql-server-transaction-locking-and-row-versioning-guide
// https://learn.microsoft.com/en-us/sql/relational-databases/system-stored-procedures/sp-getapplock-transact-sql
func blockWaitTooltip(wait string, blocker int, resource, command string) string {
	base, variant := strings.ToUpper(strings.TrimSpace(wait)), ""
	for _, suffix := range []string{"_LOW_PRIORITY", "_ABORT_BLOCKERS"} {
		if strings.HasSuffix(base, suffix) {
			base, variant = strings.TrimSuffix(base, suffix), suffix
			break
		}
	}
	if variant != "" && strings.HasPrefix(base, "LCK_M_S_XACT") {
		return ""
	}
	template, ok := blockLockTemplates[base]
	if !ok {
		return ""
	}
	kind, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(resource)), ":")
	kind, _, _ = strings.Cut(kind, " ")
	if base == "LCK_M_S" {
		switch kind {
		case "KEY", "KEYLOCK":
			template = blockLockDescription{"a shared (S) lock on an index key", "The key may hold table data or catalog metadata. Once granted, S permits shared readers and update (U) locks, but not exclusive changes to the same key. An unfinished write or DDL can make it wait."}
		case "OBJECT", "OBJECTLOCK":
			template = blockLockDescription{"a shared (S) lock on a whole object", "It can wait behind row/page writers' intent locks, a whole-object exclusive lock, or ALTER TABLE. Once granted, it allows shared readers but prevents writes to the object."}
		case "PAGE", "PAGELOCK":
			template = blockLockDescription{"a shared (S) lock on a database page", "This can be a data or index page. An X or intent-exclusive (IX) lock here can delay the read. Once granted, S permits shared readers and update (U) locks here. Other pages can have separate locks."}
		case "RID", "RIDLOCK":
			template = blockLockDescription{"a shared (S) lock on a heap row", "An exclusive write to this row can make the read wait. Once granted, shared readers and update (U) locks can coexist on this row. Locks on other rows are checked separately."}
		case "METADATA", "METADATALOCK":
			template = blockLockDescription{"a shared (S) metadata lock", "DDL can block a read of this metadata resource. Once granted, this lock allows compatible shared readers but prevents exclusive changes to the same metadata."}
		}
	}
	resourceKind := strings.TrimSuffix(kind, "LOCK")
	application := resourceKind == "APPLICATION" || resourceKind == "APP"
	if application {
		template.explanation = "An application-defined resource coordinates work; this is not a data or object-definition lock. "
		switch base {
		case "LCK_M_S":
			template.explanation += "S/U requests can coexist; IX/X requests conflict."
		case "LCK_M_U":
			template.explanation += "S requests can coexist; other U/IX/X requests conflict."
		case "LCK_M_IS":
			template.explanation += "All supported application lock modes except X can coexist."
		case "LCK_M_IX":
			template.explanation += "Other IX requests can coexist; S/U/X requests conflict."
		case "LCK_M_X":
			template.explanation += "Once granted, it excludes other lock owners."
		case "LCK_M_SIX", "LCK_M_UIX":
			template.explanation += "Only intent-shared (IS) requests can coexist."
		default:
			template.explanation += "Other requests need compatible lock modes."
		}
		template.explanation += " Session-owned locks survive COMMIT."
	}
	var mode, subresource string
	if resourceKind == "OBJECT" || resourceKind == "METADATA" {
		for _, field := range strings.Fields(resource) {
			key, value, _ := strings.Cut(field, "=")
			switch strings.ToLower(key) {
			case "mode":
				mode = strings.ToUpper(value)
			case "subresource":
				subresource = strings.ToUpper(value)
			}
		}
		switch {
		case base == "LCK_M_SCH_S" && resourceKind == "OBJECT":
			template.name = "a schema stability (Sch-S) lock on the object"
			template.explanation = "This statement needs a stable object definition, even with NOLOCK. Once granted, Sch-S permits data reads/writes but delays definition changes by others. Separate row/key locks may still block reads."
			if mode == "SCH-M" {
				template.explanation = "A schema modification (Sch-M) lock is in the way, often from ALTER TABLE or index work. Sch-S needs a stable object definition even with NOLOCK. A queued schema change can also delay access."
			}
		case base == "LCK_M_SCH_M" && resourceKind == "OBJECT":
			template.name = "a schema modification (Sch-M) lock on the object"
			template.explanation = "It needs exclusive access to this object's definition. Once granted, Sch-M blocks reads/writes here, including NOLOCK. Unfinished transactions can delay it."
			if mode == "SCH-S" {
				template.explanation = "A query's schema stability (Sch-S) lock is in the way. Once this session gets Sch-M, it can change the object definition; reads/writes needing this object must wait, including NOLOCK."
			}
		case base == "LCK_M_SCH_S" && resourceKind == "METADATA":
			template.name = "a schema stability (Sch-S) lock on metadata"
			template.explanation = "This statement needs this metadata resource to remain stable. DDL can block this access. NOLOCK does not bypass metadata locks. The exact object/schema scope is not resolved."
		case base == "LCK_M_SCH_M" && resourceKind == "METADATA":
			template.name = "a schema modification (Sch-M) lock on metadata"
			template.explanation = "This session needs exclusive access to this metadata resource. Once granted, conflicting access here must wait, including NOLOCK reads. The exact object/schema scope is not resolved."
		case base == "LCK_M_X" && kind == "OBJECTLOCK" && subresource == "COMPILE":
			template.name = "an exclusive (X) compile lock on a stored procedure"
			template.explanation = "SQL Server serializes parts of stored-procedure compilation with this lock. Another compilation can make this session wait. The X code here does not necessarily mean a data write."
		}
	}
	if explanation, ok := blockCommandTemplates[blockCommandTemplateKey{base, command, resourceKind}]; ok &&
		!(base == "LCK_M_X" && kind == "OBJECTLOCK" && subresource == "COMPILE") {
		template.explanation = explanation
		switch {
		case base == "LCK_M_SCH_S" && mode == "SCH-M":
			template.explanation += " A schema modification (Sch-M) lock is in the way."
		case base == "LCK_M_SCH_M" && mode == "SCH-S":
			template.explanation += " A schema stability (Sch-S) lock is in the way."
		}
	}
	if resourceKind == "OBJECT" && (base == "LCK_M_SCH_S" || base == "LCK_M_SCH_M") {
		template.explanation += " The scope is this object, not an entire named schema."
	}
	blockerName := "Another lock owner"
	if blocker > 0 {
		blockerName = fmt.Sprintf("Session %d", blocker)
	}
	text := fmt.Sprintf("%s is preventing this session from getting %s. %s", blockerName, template.name, template.explanation)
	if strings.HasPrefix(base, "LCK_M_S_XACT") {
		text = "This session is waiting for another transaction to commit or roll back."
		if blocker > 0 {
			text += fmt.Sprintf(" Session %d is blocking it.", blocker)
		}
		text += " " + template.explanation
	}
	switch variant {
	case "_LOW_PRIORITY":
		text += " It waits at low priority."
	case "_ABORT_BLOCKERS":
		text += " Low priority; may terminate blockers."
	}
	return text
}

func blockStatementCommand(statement string) string {
	const maxCommandBytes = 4 * 1024
	if len(statement) > maxCommandBytes {
		return ""
	}
	text, state, at := []rune(statement), sqltext.State{}, 0
	var words [2]string
	for i := range words {
		for {
			var token sqltext.Token
			token, state = sqltext.Next(text, at, len(text), state)
			at = token.End
			if token.Kind == sqltext.KindComment || token.Kind == sqltext.KindNewline ||
				token.Kind == sqltext.KindPunct && string(text[token.Start:token.End]) == ";" {
				continue
			}
			if token.Kind != sqltext.KindWord {
				break
			}
			words[i] = strings.ToUpper(string(text[token.Start:token.End]))
			break
		}
	}
	switch words[0] {
	case "SELECT", "INSERT", "UPDATE", "DELETE":
		return words[0]
	case "ALTER", "CREATE", "DROP":
		if words[1] == "TABLE" {
			return words[0] + " TABLE"
		}
	}
	return ""
}

func blockSQLCommand(statement string) string {
	command := blockStatementCommand(statement)
	if command == "" {
		return ""
	}
	// A batch's first verb need not describe its currently blocked operation.
	count, seenCommand := 0, false
	cutter := sqltext.NewStatementCutter(func(int) { count++ })
	text, state, at := []rune(statement), sqltext.State{}, 0
	for {
		var token sqltext.Token
		token, state = sqltext.Next(text, at, len(text), state)
		at = token.End
		if token.Kind == sqltext.KindEnd {
			break
		}
		cutter.Feed(text, token, token.Start)
		if count > 1 {
			return ""
		}
		if token.Kind == sqltext.KindWord {
			switch strings.ToUpper(string(text[token.Start:token.End])) {
			case "SELECT", "INSERT", "UPDATE", "DELETE", "ALTER", "CREATE", "DROP":
				if seenCommand {
					return ""
				}
				seenCommand = true
			}
		}
	}
	if state.Mode != sqltext.ModeNormal {
		return ""
	}
	return command
}

type blockCommandTemplateKey struct {
	wait, command, resource string
}

var blockCommandTemplates = map[blockCommandTemplateKey]string{
	{"LCK_M_SCH_S", "SELECT", "OBJECT"}:      "SELECT needs a stable object definition, even with NOLOCK or snapshot reads. This is a definition lock, not a shared data lock.",
	{"LCK_M_SCH_S", "INSERT", "OBJECT"}:      "INSERT needs a stable object definition. It needs Sch-S, not an exclusive lock to insert a row. A definition change or queued request can delay it.",
	{"LCK_M_SCH_S", "UPDATE", "OBJECT"}:      "UPDATE needs a stable object definition. It is waiting for Sch-S, not a data lock. A definition change or queued request can delay it.",
	{"LCK_M_SCH_S", "DELETE", "OBJECT"}:      "DELETE needs a stable object definition to continue. This wait is for Sch-S, not for an exclusive lock on the rows it removes.",
	{"LCK_M_SCH_S", "ALTER TABLE", "OBJECT"}: "ALTER TABLE needs Sch-S to inspect a stable object definition. It needs Sch-M to change that definition. This wait is for Sch-S, not Sch-M.",
	{"LCK_M_SCH_S", "DROP TABLE", "OBJECT"}:  "DROP TABLE needs Sch-S to inspect a stable object definition. It is waiting for that definition check, not for Sch-M.",
	{"LCK_M_SCH_M", "ALTER TABLE", "OBJECT"}: "ALTER TABLE needs exclusive access to this object's definition. Once granted, Sch-M blocks reads/writes here, including NOLOCK.",
	{"LCK_M_S", "SELECT", "KEY"}:             "SELECT is waiting to read an index key. This can be table data or a system catalog entry. An unfinished change or earlier queued request can delay the read. Granted shared readers do not block each other.",
	{"LCK_M_S", "SELECT", "RID"}:             "SELECT is waiting to read a row in a heap. An unfinished write or earlier queued request can make it wait. This is a shared data lock, not a schema stability lock.",
	{"LCK_M_U", "UPDATE", "RID"}:             "UPDATE needs a U lock to reserve a heap row while finding rows to change. Other U/X locks or an earlier queued request can delay it. Granted shared read locks alone do not block U.",
	{"LCK_M_U", "DELETE", "RID"}:             "DELETE needs a U lock to reserve a heap row while finding rows to remove. Other U/X locks or an earlier queued request can delay it. Granted shared read locks alone do not block U.",
	{"LCK_M_X", "CREATE TABLE", "KEY"}:       "CREATE TABLE needs exclusive access to this index key. The key may hold catalog metadata; its owner is not resolved here. An unfinished transaction using the key can make it wait.",
	{"LCK_M_X", "DROP TABLE", "OBJECT"}:      "DROP TABLE needs exclusive access to this resource while removing the table. An unfinished transaction or earlier queued request can make it wait. This is an X-lock wait, not a Sch-M wait.",
}

type blockLockDescription struct {
	name, explanation string
}

var blockLockTemplates = map[string]blockLockDescription{
	"LCK_M_BU":            {"a bulk update (BU) lock", "Used for table-level bulk loading. Compatible bulk loads can share the table; ordinary lock-based reads/writes or definition changes can make it wait."},
	"LCK_M_IS":            {"an intent shared (IS) lock", "It marks an intention to read rows or keys within an object/page. It can coexist with readers and row-level writers, but not a whole-resource exclusive lock. A compatible intent lock does not guarantee every row is available."},
	"LCK_M_IU":            {"an intent update (IU) page lock", "It signals planned update locks within a page; it does not reserve a particular row. Shared readers can coexist, but an incompatible page lock can make it wait. It changes to intent-exclusive (IX) when data is modified."},
	"LCK_M_IX":            {"an intent exclusive (IX) lock", "It marks an intention to change rows or keys within an object/page. Other writers can hold compatible intent locks. A shared/exclusive lock on the whole resource can block it, and the same row can still have a separate conflict."},
	"LCK_M_RIN_NL":        {"an insert-range (RangeI-N) lock", "An insert checks the gap between index keys before adding a row. A SERIALIZABLE/HOLDLOCK scan can protect that gap. Ordinary S/U/X key locks do not block this check, although the later insert may still wait on the key."},
	"LCK_M_RIN_S":         {"an insert-range/shared-key conversion lock (RangeI-S)", "This combines an insert-gap check with a shared key lock. A protected index range or an incompatible lock on this key can make it wait. Compatible shared readers do not guarantee that an insert can proceed."},
	"LCK_M_RIN_U":         {"an insert-range/update-key conversion lock (RangeI-U)", "This combines an insert-gap check with a reserved update. Protected index ranges, competing updaters or exclusive key locks can block it. Shared key locks alone are compatible."},
	"LCK_M_RIN_X":         {"an insert-range/exclusive-key conversion lock (RangeI-X)", "This combines an insert-gap check with exclusive key access. A protected index range or other lock-based reads/writes on this key can make it wait."},
	"LCK_M_RS_S":          {"a serializable read lock (RangeS-S)", "A SERIALIZABLE or HOLDLOCK read protects matching keys and the gaps between them. Once granted, it allows compatible readers but prevents inserts into the range and changes to protected keys. A conflicting key/range lock can delay the read."},
	"LCK_M_RS_U":          {"a serializable update-scan lock (RangeS-U)", "An UPDATE or UPDLOCK scan under SERIALIZABLE/HOLDLOCK can request this lock. Shared readers can coexist, but competing updaters and inserts into the protected range can be blocked."},
	"LCK_M_RX_S":          {"a range/shared-key conversion lock (RangeX-S)", "This combines range protection with a shared key lock. Compatible key readers may coexist, but range protection can block inserts. Incompatible range/key locks can make it wait."},
	"LCK_M_RX_U":          {"a range/update-key conversion lock (RangeX-U)", "This combines range protection with a reserved update. Compatible shared key readers may coexist, but inserts and competing range/key changes can be blocked."},
	"LCK_M_RX_X":          {"an exclusive range/key lock (RangeX-X)", "Once granted, it prevents other lock-based reads, updates and inserts in the protected index range. Existing range/key locks can make it wait. Versioned data reads may avoid these data-lock conflicts."},
	"LCK_M_S":             {"a shared (S) lock", "Commonly used for data or catalog reads. Once granted, it allows other shared readers and update (U) locks but prevents exclusive writes on this resource. An unfinished write or DDL transaction can make even a SELECT wait."},
	"LCK_M_S_XACT":        {"an owning transaction to finish", "Optimized locking waits on a transaction ID (TID), not a row/page lock. This mode alone does not identify a read or a write."},
	"LCK_M_S_XACT_READ":   {"a transaction to finish before reading", "Optimized locking uses a transaction ID (TID). A read must wait for an earlier data change. This is not a shared table/key lock."},
	"LCK_M_S_XACT_MODIFY": {"a transaction to finish before writing", "Optimized locking uses a transaction ID (TID). A write must wait for an earlier conflicting change. This is not a shared table/key lock."},
	"LCK_M_SCH_M":         {"a schema modification (Sch-M) lock", "ALTER TABLE, TRUNCATE and some index work need exclusive access to definitions or metadata. Once granted, Sch-M blocks reads/writes needing the locked resource, including NOLOCK. An unfinished transaction can delay it."},
	"LCK_M_SCH_S":         {"a schema stability (Sch-S) lock", "This statement needs stable object definitions or metadata, even with NOLOCK. Once granted, Sch-S permits data reads/writes but delays ALTER TABLE by other sessions. Separate row/key locks can still block a SELECT."},
	"LCK_M_SIU":           {"a shared + intent update (SIU) lock", "Combines a shared page lock with intent to take update locks on rows/keys below it. Shared readers can coexist; incompatible page locks or definition changes can make it wait."},
	"LCK_M_SIX":           {"a shared + intent exclusive (SIX) lock", "This session wants to read the whole resource while changing rows beneath it. Once granted, it allows intent-shared (IS) access but conflicts with other writers and whole-resource shared reads. Separate row locks can still block readers."},
	"LCK_M_U":             {"an update (U) lock", "An UPDATE, DELETE or SELECT WITH (UPDLOCK) can request this lock. Once granted, it allows shared readers but reserves the update for one session. Writing needs an exclusive lock next, which can still wait for readers."},
	"LCK_M_UIX":           {"an update + intent exclusive (UIX) lock", "Combines an update lock here with intent-exclusive access below it. Competing updaters and incompatible shared or exclusive locks can make it wait. Lower-level readers can also delay later writes."},
	"LCK_M_X":             {"an exclusive (X) lock", "INSERT, UPDATE and DELETE commonly need this lock. Once granted, it prevents other lock-based reads and writes on this resource. Versioned data reads may avoid this wait, but schema and catalog locks still apply."},
}

var _ controls.CellPrefixSource = blockGridRows{}
var _ controls.CellTooltipSource = blockGridRows{}
