package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// completion_option_lists.go is the options inside parentheses: an index's and
// a table's WITH (...) and SET (...), and the groups of ALTER DATABASE ... SET's
// options. sqlparse.OptionListAt reads the statement. As in
// completion_settings.go, SQL Server's entries were run on 2016, 2017 and 2025.

// The options with their own group in databaseOptions.
var (
	versionStoreOptions = []setOption{{name: "PERSISTENT_VERSION_STORE_FILEGROUP =", on: settingBoxed}}
	incrementalOptions  = []setOption{{name: "INCREMENTAL =", on: settingSQLServer, values: settingOnOff}}
	logBufferOptions    = []setOption{{name: "DIRECTORY_NAME =", on: settingBoxed}}

	tuningOptions = []setOption{
		{name: "CREATE_INDEX =", on: settingAzureDB, values: tuningValues},
		{name: "DROP_INDEX =", on: settingAzureDB, values: tuningValues},
		{name: "FORCE_LAST_GOOD_PLAN =", on: settingAzure, values: tuningValues},
		{name: "FORCE_LAST_GOOD_PLAN =", on: settingBoxed, since: gosmo.SQLServer2019, values: tuningValues},
		{name: "FORCE_LAST_GOOD_PLAN =", on: settingBoxed, values: settingOnOff},
	}
	tuningValues = []string{"DEFAULT", "ON", "OFF"}

	changeTrackingOptions = []setOption{
		{name: "AUTO_CLEANUP =", on: settingSQLServer, values: settingOnOff},
		{name: "CHANGE_RETENTION =", on: settingSQLServer, values: []string{"# DAYS", "# HOURS", "# MINUTES"}},
	}
	filestreamOptions = []setOption{
		{name: "DIRECTORY_NAME =", on: settingBoxed},
		{name: "NON_TRANSACTED_ACCESS =", on: settingBoxed, values: []string{"OFF", "READ_ONLY", "FULL"}},
	}
	queryStoreOptions = []setOption{
		{name: "CLEANUP_POLICY =", on: settingSQLServer, inside: []setOption{
			{name: "STALE_QUERY_THRESHOLD_DAYS =", on: settingSQLServer},
		}},
		{name: "DATA_FLUSH_INTERVAL_SECONDS =", on: settingSQLServer},
		{name: "INTERVAL_LENGTH_MINUTES =", on: settingSQLServer},
		{name: "MAX_PLANS_PER_QUERY =", on: settingSQLServer},
		{name: "MAX_STORAGE_SIZE_MB =", on: settingSQLServer},
		{name: "OPERATION_MODE =", on: settingSQLServer, values: []string{"READ_WRITE", "READ_ONLY"}},
		{name: "QUERY_CAPTURE_MODE =", on: settingSQLServer, since: gosmo.SQLServer2019, values: []string{"ALL", "AUTO", "CUSTOM", "NONE"}},
		{name: "QUERY_CAPTURE_MODE =", on: settingSQLServer, values: []string{"ALL", "AUTO", "NONE"}},
		{name: "QUERY_CAPTURE_POLICY =", on: settingSQLServer, since: gosmo.SQLServer2019, inside: []setOption{
			{name: "EXECUTION_COUNT =", on: settingSQLServer},
			{name: "STALE_CAPTURE_POLICY_THRESHOLD =", on: settingSQLServer, values: []string{"# DAYS", "# HOURS"}},
			{name: "TOTAL_COMPILE_CPU_TIME_MS =", on: settingSQLServer},
			{name: "TOTAL_EXECUTION_CPU_TIME_MS =", on: settingSQLServer},
		}},
		{name: "SIZE_BASED_CLEANUP_MODE =", on: settingSQLServer, values: []string{"AUTO", "OFF"}},
		{name: "WAIT_STATS_CAPTURE_MODE =", on: settingSQLServer, since: gosmo.SQLServer2017, values: settingOnOff},
	}
)

// The options several lists share.
var (
	optAllowPageLocks   = setOption{name: "ALLOW_PAGE_LOCKS =", on: settingSQLServer, values: settingOnOff}
	optAllowRowLocks    = setOption{name: "ALLOW_ROW_LOCKS =", on: settingSQLServer, values: settingOnOff}
	optBucketCount      = setOption{name: "BUCKET_COUNT =", on: settingSQLServer}
	optCompressionDelay = setOption{name: "COMPRESSION_DELAY =", on: settingSQLServer, values: []string{"# MINUTES"}}
	optDropExisting     = setOption{name: "DROP_EXISTING =", on: settingSQLServer, values: settingOnOff}
	optFillFactor       = setOption{name: "FILLFACTOR =", on: settingSQLServer}
	optIgnoreDupKey     = setOption{name: "IGNORE_DUP_KEY =", on: settingSQLServer, values: settingOnOff}
	optMaxDOP           = setOption{name: "MAXDOP =", on: settingSQLServer}
	optMemoryOptimized  = setOption{name: "MEMORY_OPTIMIZED =", on: settingSQLServer, values: []string{"ON"}}
	optOnline           = setOption{name: "ONLINE =", on: settingSQLServer, values: settingOnOff}
	optPadIndex         = setOption{name: "PAD_INDEX =", on: settingSQLServer, values: settingOnOff}
	optSequentialKey    = setOption{name: "OPTIMIZE_FOR_SEQUENTIAL_KEY =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff}
	optSortInTempdb     = setOption{name: "SORT_IN_TEMPDB =", on: settingSQLServer, values: settingOnOff}
	optStatsIncremental = setOption{name: "STATISTICS_INCREMENTAL =", on: settingSQLServer, values: settingOnOff}
	optStatsNoRecompute = setOption{name: "STATISTICS_NORECOMPUTE =", on: settingSQLServer, values: settingOnOff}
	optLowPriority      = setOption{name: "WAIT_AT_LOW_PRIORITY", on: settingSQLServer, bare: true, inside: []setOption{
		{name: "ABORT_AFTER_WAIT =", on: settingSQLServer, values: []string{"NONE", "SELF", "BLOCKERS"}},
		optMaxDuration(0),
	}}
	// The wait of an online rebuild; CREATE INDEX has it since 2022.
	optOnlineWait = setOption{name: "ONLINE =", on: settingSQLServer, values: settingOnOff, inside: []setOption{optLowPriority}}
	optCreateWait = setOption{name: "ONLINE =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff,
		inside: []setOption{optLowPriority}}

	rowCompression    = []string{"NONE", "ROW", "PAGE"}
	columnCompression = []string{"COLUMNSTORE", "COLUMNSTORE_ARCHIVE"}
	anyCompression    = slices.Concat(rowCompression, columnCompression)
	onPartitions      = []string{"ON PARTITIONS"}
	gridDensities     = []string{"LOW", "MEDIUM", "HIGH"}
)

// The options indexOptionsAt drops where the rest of the statement rules them out.
const (
	boundingBox  = "BOUNDING_BOX ="
	spatialGrids = "GRIDS ="
	noPopulation = "NO POPULATION"
)

// optOffOnly is an option whose ON the server refuses.
func optOffOnly(name string) setOption {
	return setOption{name: name, on: settingSQLServer, values: []string{"OFF"}}
}

// since2025 is options, none of them on an earlier SQL Server.
func since2025(options ...setOption) []setOption {
	for i := range options {
		options[i].since = gosmo.SQLServer2025
	}
	return options
}

func optMaxDuration(since gosmo.ServerVersion) setOption {
	return setOption{name: "MAX_DURATION =", on: settingSQLServer, since: since, values: []string{"# MINUTES"}}
}

func optResumable(since gosmo.ServerVersion) setOption {
	return setOption{name: "RESUMABLE =", on: settingSQLServer, since: since, values: settingOnOff}
}

func optCompression(values, then []string) setOption {
	return setOption{name: "DATA_COMPRESSION =", on: settingSQLServer, values: values, then: then}
}

func optXMLCompression(then []string) setOption {
	return setOption{name: "XML_COMPRESSION =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff, then: then}
}

func optSystemVersioning(values ...string) setOption {
	return setOption{name: "SYSTEM_VERSIONING =", on: settingSQLServer, values: values, inside: []setOption{
		{name: "DATA_CONSISTENCY_CHECK =", on: settingSQLServer, values: settingOnOff},
		{name: "HISTORY_RETENTION_PERIOD =", on: settingSQLServer, since: gosmo.SQLServer2017,
			values: []string{"INFINITE", "# DAYS", "# WEEKS", "# MONTHS", "# YEARS"}},
		{name: "HISTORY_TABLE =", on: settingSQLServer},
	}}
}

// optionLists are the options of each list but a database's, which has them in
// databaseOptions.
var optionLists = [sqlparse.OptionOwners][]setOption{
	sqlparse.OptionsIndex: {optAllowPageLocks, optAllowRowLocks, optCompression(rowCompression, onPartitions), optDropExisting,
		optFillFactor, optIgnoreDupKey, optMaxDuration(gosmo.SQLServer2019), optMaxDOP, optCreateWait, optOnline, optSequentialKey,
		optPadIndex, optResumable(gosmo.SQLServer2019), optSortInTempdb, optStatsIncremental, optStatsNoRecompute, optXMLCompression(onPartitions)},
	sqlparse.OptionsColumnstore: {optCompressionDelay, optCompression(columnCompression, onPartitions), optDropExisting, optMaxDOP,
		optCreateWait, {name: "ONLINE =", on: settingSQLServer, since: gosmo.SQLServer2017, values: settingOnOff}},
	// Of ONLINE and IGNORE_DUP_KEY an XML and a spatial index take OFF alone. An
	// XML one also takes COMPRESSION_DELAY, which no document has: left out.
	sqlparse.OptionsXMLIndex: {optAllowPageLocks, optAllowRowLocks, optDropExisting, optFillFactor, optOffOnly("IGNORE_DUP_KEY ="),
		optMaxDOP, optOffOnly("ONLINE ="), optPadIndex, optSortInTempdb, optStatsNoRecompute, optXMLCompression(onPartitions)},
	sqlparse.OptionsSpatialIndex: {optAllowPageLocks, optAllowRowLocks,
		{name: boundingBox, on: settingSQLServer, inside: []setOption{
			{name: "XMAX =", on: settingSQLServer},
			{name: "XMIN =", on: settingSQLServer},
			{name: "YMAX =", on: settingSQLServer},
			{name: "YMIN =", on: settingSQLServer},
		}},
		{name: "CELLS_PER_OBJECT =", on: settingSQLServer},
		optCompression(rowCompression, nil), optDropExisting, optFillFactor,
		{name: spatialGrids, on: settingSQLServer, inside: []setOption{
			{name: "LEVEL_1 =", on: settingSQLServer, values: gridDensities},
			{name: "LEVEL_2 =", on: settingSQLServer, values: gridDensities},
			{name: "LEVEL_3 =", on: settingSQLServer, values: gridDensities},
			{name: "LEVEL_4 =", on: settingSQLServer, values: gridDensities},
		}},
		optOffOnly("IGNORE_DUP_KEY ="), optMaxDOP, optOffOnly("ONLINE ="), optPadIndex, optSortInTempdb, optStatsNoRecompute},
	sqlparse.OptionsJSONIndex: since2025(optAllowPageLocks, optAllowRowLocks, optCompression(rowCompression, onPartitions),
		optDropExisting, optFillFactor, optMaxDOP,
		setOption{name: "OPTIMIZE_FOR_ARRAY_SEARCH =", on: settingSQLServer, values: settingOnOff}, optPadIndex),
	// METRIC and TYPE take strings, which are not offered.
	sqlparse.OptionsVectorIndex: since2025(optMaxDOP, setOption{name: "METRIC =", on: settingSQLServer},
		setOption{name: "TYPE =", on: settingSQLServer}),
	sqlparse.OptionsFullTextIndex: {
		{name: "CHANGE_TRACKING =", on: settingSQLServer, values: []string{"AUTO", "MANUAL", "OFF"}},
		{name: noPopulation, on: settingSQLServer, bare: true},
		{name: "SEARCH PROPERTY LIST =", on: settingSQLServer, values: []string{"OFF"}},
		{name: "STOPLIST =", on: settingSQLServer, values: []string{"OFF", "SYSTEM"}},
	},
	sqlparse.OptionsRebuild: {optAllowPageLocks, optAllowRowLocks, optCompression(anyCompression, onPartitions), optFillFactor,
		optIgnoreDupKey, optMaxDuration(gosmo.SQLServer2017), optMaxDOP, optOnlineWait, optPadIndex, optResumable(gosmo.SQLServer2017),
		optSortInTempdb, optStatsIncremental, optStatsNoRecompute, optXMLCompression(onPartitions)},
	sqlparse.OptionsRebuildPartition: {optCompression(anyCompression, nil), optMaxDuration(gosmo.SQLServer2017), optMaxDOP,
		optOnlineWait, optResumable(gosmo.SQLServer2017), optSortInTempdb, optXMLCompression(nil)},
	sqlparse.OptionsReorganize: {
		{name: "COMPRESS_ALL_ROW_GROUPS =", on: settingSQLServer, values: settingOnOff},
		{name: "LOB_COMPACTION =", on: settingSQLServer, values: settingOnOff},
	},
	sqlparse.OptionsResume: {optMaxDuration(gosmo.SQLServer2017), optMaxDOP, optLowPriority},
	sqlparse.OptionsIndexSet: {optAllowPageLocks, optAllowRowLocks, optCompressionDelay, optIgnoreDupKey, optSequentialKey,
		optStatsNoRecompute},
	sqlparse.OptionsDropIndex: {optMaxDOP, {name: "MOVE TO", on: settingSQLServer}, optOnline},
	sqlparse.OptionsAddConstraint: {optAllowPageLocks, optAllowRowLocks, optCompression(rowCompression, onPartitions), optFillFactor,
		optIgnoreDupKey, optMaxDuration(gosmo.SQLServer2022), optMaxDOP, optOnline, optSequentialKey, optPadIndex,
		optResumable(gosmo.SQLServer2022), optSortInTempdb, optStatsIncremental, optStatsNoRecompute, optXMLCompression(onPartitions)},
	sqlparse.OptionsInline: {optAllowPageLocks, optAllowRowLocks, optCompression(rowCompression, onPartitions), optFillFactor,
		optIgnoreDupKey, optSequentialKey, optPadIndex, optStatsIncremental, optStatsNoRecompute, optXMLCompression(onPartitions)},
	sqlparse.OptionsInlineColumnstore: {optCompressionDelay, optCompression(columnCompression, onPartitions)},
	sqlparse.OptionsTypeKey:           {optIgnoreDupKey},
	sqlparse.OptionsHash:              {optBucketCount},
	sqlparse.OptionsTable: {
		optCompression(rowCompression, onPartitions),
		{name: "DURABILITY =", on: settingSQLServer, values: []string{"SCHEMA_AND_DATA", "SCHEMA_ONLY"}},
		{name: "LEDGER =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff, inside: []setOption{
			{name: "APPEND_ONLY =", on: settingSQLServer, values: settingOnOff},
			{name: "LEDGER_VIEW =", on: settingSQLServer, inside: []setOption{
				{name: "OPERATION_TYPE_COLUMN_NAME =", on: settingSQLServer},
				{name: "OPERATION_TYPE_DESC_COLUMN_NAME =", on: settingSQLServer},
				{name: "SEQUENCE_NUMBER_COLUMN_NAME =", on: settingSQLServer},
				{name: "TRANSACTION_ID_COLUMN_NAME =", on: settingSQLServer},
			}},
		}},
		optMemoryOptimized, optSystemVersioning("ON"), optXMLCompression(onPartitions),
	},
	sqlparse.OptionsTableType: {optMemoryOptimized},
	sqlparse.OptionsTableSet: {
		{name: "FILESTREAM_ON =", on: settingBoxed},
		{name: "LOCK_ESCALATION =", on: settingSQLServer, values: []string{"AUTO", "TABLE", "DISABLE"}},
		optSystemVersioning("ON", "OFF"),
	},
	sqlparse.OptionsTableRebuild: {optAllowPageLocks, optAllowRowLocks, optCompression(anyCompression, onPartitions), optFillFactor,
		optIgnoreDupKey, optMaxDOP, optOnlineWait, optPadIndex, optSortInTempdb, optStatsIncremental, optStatsNoRecompute,
		optXMLCompression(onPartitions)},
	sqlparse.OptionsTableRebuildPartition: {optCompression(anyCompression, nil), optMaxDOP, optOnlineWait, optSortInTempdb,
		optXMLCompression(nil)},
	sqlparse.OptionsAlterColumn:    {optOnline},
	sqlparse.OptionsSwitch:         {optLowPriority},
	sqlparse.OptionsChangeTracking: {{name: "TRACK_COLUMNS_UPDATED =", on: settingSQLServer, values: settingOnOff}},
	// FORMAT_TYPE's values by platform, the first that applies: DELTA since 2022
	// and on Azure SQL Database; ORC and RCFILE (Hadoop) only before 2022.
	sqlparse.OptionsExternalFileFormat: {
		{name: "FORMAT_TYPE =", on: settingBoxed, since: gosmo.SQLServer2022, values: []string{"DELIMITEDTEXT", "PARQUET", "DELTA"}},
		{name: "FORMAT_TYPE =", on: settingBoxed, values: []string{"DELIMITEDTEXT", "PARQUET", "ORC", "RCFILE"}},
		{name: "FORMAT_TYPE =", on: settingAzureDB, values: []string{"DELIMITEDTEXT", "PARQUET", "DELTA"}},
		{name: "FORMAT_TYPE =", on: settingManagedInstance | settingWarehouse, values: []string{"DELIMITEDTEXT", "PARQUET"}},
	},
	// A Warehouse takes FULLSCAN or SAMPLE n PERCENT alone.
	sqlparse.OptionsStatistics: {
		{name: "AUTO_DROP =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
		{name: "FULLSCAN", on: settingAll, bare: true},
		incrementalOptions[0],
		optMaxDOP,
		{name: "NORECOMPUTE", on: settingSQLServer, bare: true},
		{name: "PERSIST_SAMPLE_PERCENT =", on: settingSQLServer, values: settingOnOff},
		{name: "SAMPLE", on: settingSQLServer, values: []string{"# PERCENT", "# ROWS"}},
		{name: "SAMPLE", on: settingWarehouse, values: []string{"# PERCENT"}},
	},
	// Module headers, as SQL Server 2022 takes them and the Warehouse's
	// CREATE VIEW, PROCEDURE and FUNCTION reference documents them.
	// SCHEMABINDING of a procedure or trigger is NATIVE_COMPILATION's.
	sqlparse.OptionsView: {optEncryption(settingSQLServer), optSchemaBinding(settingAll),
		{name: "VIEW_METADATA", on: settingSQLServer, bare: true}},
	sqlparse.OptionsProcedure: {optEncryption(settingAll), optExecuteAs, optNativeCompilation,
		{name: "RECOMPILE", on: settingAll, bare: true}, optSchemaBinding(settingSQLServer)},
	sqlparse.OptionsScalarFunction: {optCalledOnNull, optEncryption(settingSQLServer), optExecuteAs,
		{name: "INLINE =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
		{name: "INLINE =", on: settingWarehouse, values: []string{"AUTO"}},
		optNativeCompilation, optReturnsNull, optSchemaBinding(settingAll)},
	sqlparse.OptionsInlineFunction: {optEncryption(settingSQLServer), optSchemaBinding(settingAll)},
	sqlparse.OptionsTableFunction:  {optEncryption(settingSQLServer), optExecuteAs, optSchemaBinding(settingSQLServer)},
	sqlparse.OptionsTrigger:        {optEncryption(settingSQLServer), optExecuteAs, optNativeCompilation, optSchemaBinding(settingSQLServer)},
	sqlparse.OptionsDDLTrigger: {optEncryption(settingSQLServer),
		{name: "EXECUTE AS", on: settingSQLServer, values: []string{"CALLER", "SELF"}}},
	// completion_table_hints.go
	sqlparse.OptionsHintSource: hintOptions(sourceHints),
	sqlparse.OptionsHintInsert: hintOptions(insertHints),
	sqlparse.OptionsHintUpdate: hintOptions(updateHints),
	sqlparse.OptionsHintMerge:  hintOptions(mergeHints),
	// completion_call_options.go
	sqlparse.OptionsExec:       {optRecompile, optResultSets},
	sqlparse.OptionsInsertExec: {optRecompile},
	sqlparse.OptionsExecString: {optResultSets},
}

var (
	optExecuteAs         = setOption{name: "EXECUTE AS", on: settingSQLServer, values: []string{"CALLER", "SELF", "OWNER"}}
	optNativeCompilation = setOption{name: "NATIVE_COMPILATION", on: settingSQLServer, bare: true}
	optCalledOnNull      = setOption{name: "CALLED ON NULL INPUT", on: settingAll, bare: true}
	optReturnsNull       = setOption{name: "RETURNS NULL ON NULL INPUT", on: settingAll, bare: true}

	// moduleBodyWords follow a module header's complete WITH options.
	moduleBodyWords = map[sqlparse.OptionOwner][]string{
		sqlparse.OptionsView:           {"AS"},
		sqlparse.OptionsProcedure:      {"AS", "FOR REPLICATION"},
		sqlparse.OptionsScalarFunction: {"AS"},
		sqlparse.OptionsInlineFunction: {"AS"},
		sqlparse.OptionsTableFunction:  {"AS"},
		sqlparse.OptionsTrigger:        {"FOR", "AFTER", "INSTEAD OF"},
		sqlparse.OptionsDDLTrigger:     {"FOR", "AFTER"},
	}
)

func optEncryption(on settingPlatform) setOption {
	return setOption{name: "ENCRYPTION", on: on, bare: true}
}

func optSchemaBinding(on settingPlatform) setOption {
	return setOption{name: "SCHEMABINDING", on: on, bare: true}
}

// moduleOptionCandidates answers in a view's, routine's or trigger's WITH
// options, before routineSignatureCandidates reads the header as a signature:
// the options this kind of module takes on this server, then what follows
// them.
func (p *QueryPanel) moduleOptionCandidates(pos *completionPosition) ([]editor.CompletionItem, bool) {
	if sqlparse.HasSigil(pos.prefix) || len(pos.tokens) == 0 {
		return nil, false
	}
	l, ok := sqlparse.ModuleOptionsAt(pos.buf, optionStatementStart(pos), pos.at)
	if !ok {
		return nil, false
	}
	for _, item := range l.Items {
		if len(item) > 0 && item[0] == "EXEC" {
			item[0] = "EXECUTE" // EXEC AS is EXECUTE AS
		}
	}
	last := l.Items[len(l.Items)-1]
	if len(last) > 0 && last[0] == "FOR" {
		words, whole := phraseRests(last, []string{"FOR REPLICATION"})
		if whole {
			words = []string{"AS"}
		}
		return securityKeywordItems(pos, words), true
	}
	if len(last) >= 3 && last[0] == "EXECUTE" && strings.HasPrefix(last[len(last)-1], "'") &&
		(len(last) == 3 || len(last) == 4 && last[2] == "N") {
		l.Items[len(l.Items)-1] = []string{"EXECUTE", "AS", "CALLER"} // a user's name ends it as CALLER does
	}
	options := p.serverOptions(optionLists[l.Owner])
	if slices.ContainsFunc(l.Items[:len(l.Items)-1], func(item []string) bool {
		return len(item) > 0 && (item[0] == "RETURNS" || item[0] == "CALLED")
	}) {
		// One of them: both is Msg 1052.
		options = slices.DeleteFunc(options, func(o setOption) bool { return o.name == optCalledOnNull.name || o.name == optReturnsNull.name })
	}
	words, complete := optionWords(options, l.Items, false)
	if complete {
		for _, w := range moduleBodyWords[l.Owner] {
			if w != "FOR REPLICATION" || !p.conn.IsFabricDW() {
				words = append(words, w)
			}
		}
	}
	return securityKeywordItems(pos, words), true
}

// optionsCutShort reports the statement cut at a WITH whose next word is the
// one being typed: "WITH R" reads as a CTE until R grows into RECOMPILE
// (sqlparse's withOptionWords).
func optionsCutShort(pos *completionPosition) bool {
	return len(pos.tokens) > 0 && len(pos.tokens) <= 2 && keywordIs(pos.tokens[0], "WITH")
}

// optionStatementStart is where the statement whose options the cursor is in
// starts, looked for from the batch's start when the WITH was cut short.
func optionStatementStart(pos *completionPosition) int {
	from := pos.tokens[0].Start
	if optionsCutShort(pos) {
		from = pos.pre.BatchStart
	}
	return keywordStatementStart(pos.buf, from, pos.at)
}

// optionListCandidates answers inside the parentheses of an option list, or
// after the WITH of CREATE STATISTICS or CREATE FULLTEXT INDEX: the options it takes on this server, the
// values of the one typed.
func (p *QueryPanel) optionListCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if sqlparse.HasSigil(pos.prefix) || !optionsCutShort(pos) && !slices.ContainsFunc(pos.tokens, func(tok sqlparse.Token) bool {
		return tok.Start < pos.at && tok.Kind == sqlparse.TokenParenOpen
	}) {
		return nil, false
	}
	start := optionStatementStart(pos)
	for i, tok := range pos.tokens[:len(pos.tokens)-1] {
		// The first statement of a routine: CREATE PROCEDURE p AS ALTER INDEX.
		if next := pos.tokens[i+1]; tok.Start >= start && next.Start < pos.at && keywordIs(tok, "AS") &&
			(keywordIs(next, "ALTER") || keywordIs(next, "CREATE") || keywordIs(next, "DROP") || keywordIs(next, "DECLARE")) {
			start = next.Start
		}
	}
	l, ok := sqlparse.OptionListAt(pos.buf, start, pos.at)
	if !ok {
		return nil, false
	}
	table := optionLists[l.Owner]
	if l.Owner == sqlparse.OptionsDatabase {
		table = databaseOptions
	}
	options := p.serverOptions(table)
	for _, item := range l.Path {
		options = p.serverOptions(insideOption(options, item))
	}
	if l.Owner == sqlparse.OptionsStatistics && slices.ContainsFunc(l.Items[:len(l.Items)-1], func(item []string) bool {
		return len(item) > 0 && (item[0] == "FULLSCAN" || item[0] == "SAMPLE")
	}) {
		// One of FULLSCAN and SAMPLE, and on a Warehouse nothing else.
		options = slices.DeleteFunc(options, func(o setOption) bool {
			return o.name == "FULLSCAN" || o.name == "SAMPLE" || p.conn.IsFabricDW()
		})
	}
	if len(l.Path) == 0 {
		options = indexOptionsAt(l, options)
	}
	words, _ := optionWords(options, l.Items, false)
	items := securityKeywordItems(pos, words)
	items = append(items, p.optionNameItems(pos, post, l.Items[len(l.Items)-1], options)...)
	if l.Bare && len(items) == 0 && pos.prefix != "" && len(l.Items[len(l.Items)-1]) > 0 {
		return nil, false // a word past a whole option begins the next statement
	}
	return items, true
}

// indexOptionsAt is options without those the server refuses for what else l's
// statement has: a geography index has no BOUNDING_BOX, an AUTO_GRID no GRIDS,
// and NO POPULATION only follows CHANGE_TRACKING = OFF.
func indexOptionsAt(l sqlparse.OptionList, options []setOption) []setOption {
	return slices.DeleteFunc(options, func(o setOption) bool {
		switch o.name {
		case boundingBox:
			return strings.HasPrefix(l.Tessellation, "GEOGRAPHY")
		case spatialGrids:
			return strings.HasSuffix(l.Tessellation, "_AUTO_GRID")
		case noPopulation:
			if len(l.Items) < 2 {
				return true
			}
			last := l.Items[len(l.Items)-2]
			return len(last) < 2 || last[0] != "CHANGE_TRACKING" || last[len(last)-1] != "OFF"
		}
		return false
	})
}

// insideOption is the options of the group after item, one of options with what
// is typed of its value. OFF takes none.
func insideOption(options []setOption, item []string) []setOption {
	if len(item) == 0 || item[len(item)-1] == "OFF" {
		return nil
	}
	for _, o := range options {
		// "CHANGE_TRACKING (" is its "CHANGE_TRACKING =" too.
		if name := strings.Fields(strings.TrimSuffix(o.name, " =")); len(item) >= len(name) && slices.Equal(item[:len(name)], name) {
			return o.inside
		}
	}
	return nil
}
