package tui

import (
	"slices"
	"strings"

	"github.com/radix29/gosmo"
	"github.com/radix29/gossms/internal/tui/sqlparse"
	"github.com/radix29/tuikit/controls/editor"
)

// completion_settings.go is the options SET, ALTER DATABASE ... SET and ALTER
// DATABASE SCOPED CONFIGURATION ... SET take, and their values where those are a
// fixed few. sqlparse.SettingAt reads the statement; the options inside
// parentheses are completion_option_lists.go's. No catalog lists them, so the tables here do: SQL Server's names,
// values and versions checked by running each on 2016, 2017 and 2025, the other
// platforms' from Microsoft's documentation.

// settingPlatform is a set of the engines that differ in what they take.
type settingPlatform uint8

const (
	settingBoxed settingPlatform = 1 << iota
	settingAzureDB
	settingManagedInstance
	settingWarehouse

	settingAzure     = settingAzureDB | settingManagedInstance
	settingSQLServer = settingBoxed | settingAzure // all but a Fabric Warehouse
	settingAll       = settingSQLServer | settingWarehouse
)

// setOption is one option. name and each of values are phrases, words as
// sqlparse.Setting has them; a value with a number or a group is offered from
// the word after it. No values means they are the user's own (a language, a
// count), or that there are none when bare. then are the phrases that may follow
// a value. alone reports that the server takes no WITH <termination> after it.
// inside are the options of its own parenthesised group.
type setOption struct {
	name   string
	on     settingPlatform
	since  gosmo.ServerVersion
	values []string
	then   []string
	bare   bool
	alone  bool
	inside []setOption
}

var settingOnOff = []string{"ON", "OFF"}

// onOff reports an option SET takes several of at once: SET A, B ON.
func (o setOption) onOff() bool { return slices.Equal(o.values, settingOnOff) }

// sessionOptions are SET's, IDENTITY_INSERT's table aside.
var sessionOptions = []setOption{
	{name: "ANSI_DEFAULTS", on: settingAll, values: settingOnOff},
	{name: "ANSI_NULL_DFLT_OFF", on: settingAll, values: settingOnOff},
	{name: "ANSI_NULL_DFLT_ON", on: settingAll, values: settingOnOff},
	{name: "ANSI_NULLS", on: settingSQLServer, values: settingOnOff},
	{name: "ANSI_PADDING", on: settingAll, values: settingOnOff},
	{name: "ANSI_WARNINGS", on: settingAll, values: settingOnOff},
	{name: "ARITHABORT", on: settingAll, values: settingOnOff},
	{name: "ARITHIGNORE", on: settingAll, values: settingOnOff},
	{name: "CONCAT_NULL_YIELDS_NULL", on: settingAll, values: settingOnOff},
	{name: "CONTEXT_INFO", on: settingSQLServer},
	{name: "CURSOR_CLOSE_ON_COMMIT", on: settingSQLServer, values: settingOnOff},
	{name: "DATEFIRST", on: settingSQLServer},
	{name: "DATEFORMAT", on: settingAll, values: []string{"MDY", "DMY", "YMD", "YDM", "MYD", "DYM"}},
	{name: "DEADLOCK_PRIORITY", on: settingSQLServer, values: []string{"LOW", "NORMAL", "HIGH"}},
	{name: "FMTONLY", on: settingAll, values: settingOnOff},
	{name: "FORCEPLAN", on: settingSQLServer, values: settingOnOff},
	{name: identityInsert, on: settingSQLServer, values: settingOnOff},
	{name: "IMPLICIT_TRANSACTIONS", on: settingAll, values: settingOnOff},
	{name: "LANGUAGE", on: settingAll},
	{name: "LOCK_TIMEOUT", on: settingSQLServer},
	{name: "NOCOUNT", on: settingAll, values: settingOnOff},
	{name: "NOEXEC", on: settingSQLServer, values: settingOnOff},
	{name: "NUMERIC_ROUNDABORT", on: settingAll, values: settingOnOff},
	{name: "PARSEONLY", on: settingAll, values: settingOnOff},
	{name: "QUERY_GOVERNOR_COST_LIMIT", on: settingSQLServer},
	{name: "QUOTED_IDENTIFIER", on: settingAll, values: settingOnOff},
	{name: "REMOTE_PROC_TRANSACTIONS", on: settingBoxed, values: settingOnOff},
	{name: "ROWCOUNT", on: settingSQLServer},
	{name: "SHOWPLAN_ALL", on: settingSQLServer, values: settingOnOff},
	{name: "SHOWPLAN_TEXT", on: settingSQLServer, values: settingOnOff},
	{name: "SHOWPLAN_XML", on: settingAll, values: settingOnOff},
	{name: "STATISTICS IO", on: settingSQLServer, values: settingOnOff},
	{name: "STATISTICS PROFILE", on: settingSQLServer, values: settingOnOff},
	{name: "STATISTICS TIME", on: settingSQLServer, values: settingOnOff},
	{name: "STATISTICS XML", on: settingSQLServer, values: settingOnOff},
	{name: "TEXTSIZE", on: settingSQLServer},
	{name: "TRANSACTION ISOLATION LEVEL", on: settingSQLServer,
		values: []string{"READ UNCOMMITTED", "READ COMMITTED", "REPEATABLE READ", "SNAPSHOT", "SERIALIZABLE"}},
	{name: "XACT_ABORT", on: settingSQLServer, values: settingOnOff},
}

// identityInsert names a table ahead of its value.
const identityInsert = "IDENTITY_INSERT"

// databaseOptions are ALTER DATABASE ... SET's. An "=" is part of the name
// where the server refuses the option without one.
var databaseOptions = []setOption{
	{name: "ACCELERATED_DATABASE_RECOVERY =", on: settingBoxed, since: gosmo.SQLServer2019, values: settingOnOff, inside: versionStoreOptions},
	{name: "ALLOW_SNAPSHOT_ISOLATION", on: settingSQLServer, values: settingOnOff, alone: true},
	{name: "ANSI_NULL_DEFAULT", on: settingSQLServer, values: settingOnOff},
	{name: "ANSI_NULLS", on: settingSQLServer, values: settingOnOff},
	{name: "ANSI_PADDING", on: settingSQLServer, values: settingOnOff},
	{name: "ANSI_WARNINGS", on: settingSQLServer, values: settingOnOff},
	{name: "ARITHABORT", on: settingSQLServer, values: settingOnOff},
	{name: "AUTO_CLOSE", on: settingBoxed, values: settingOnOff},
	{name: "AUTO_CREATE_STATISTICS", on: settingSQLServer, values: settingOnOff, inside: incrementalOptions},
	{name: "AUTO_SHRINK", on: settingSQLServer, values: settingOnOff},
	{name: "AUTO_UPDATE_STATISTICS", on: settingSQLServer, values: settingOnOff},
	{name: "AUTO_UPDATE_STATISTICS_ASYNC", on: settingSQLServer, values: settingOnOff},
	{name: "AUTOMATIC_TUNING", on: settingBoxed | settingManagedInstance, since: gosmo.SQLServer2017, inside: tuningOptions},
	{name: "AUTOMATIC_TUNING", on: settingAzureDB, values: []string{"= AUTO", "= INHERIT", "= CUSTOM"}, inside: tuningOptions},
	{name: "CHANGE_TRACKING =", on: settingSQLServer, values: settingOnOff, inside: changeTrackingOptions},
	{name: "COMPATIBILITY_LEVEL =", on: settingSQLServer}, // values: compatibilityLevels
	{name: "CONCAT_NULL_YIELDS_NULL", on: settingSQLServer, values: settingOnOff},
	{name: "CONTAINMENT =", on: settingBoxed, values: []string{"NONE", "PARTIAL"}},
	{name: "CURSOR_CLOSE_ON_COMMIT", on: settingSQLServer, values: settingOnOff},
	{name: "CURSOR_DEFAULT", on: settingBoxed, values: []string{"LOCAL", "GLOBAL"}},
	{name: "DATA_LAKE_LOG_PUBLISHING =", on: settingWarehouse, values: []string{"PAUSED", "AUTO"}},
	{name: "DATE_CORRELATION_OPTIMIZATION", on: settingBoxed, values: settingOnOff},
	{name: "DB_CHAINING", on: settingBoxed, values: settingOnOff},
	{name: "DEFAULT_FULLTEXT_LANGUAGE =", on: settingBoxed},
	{name: "DEFAULT_LANGUAGE =", on: settingBoxed},
	{name: "DELAYED_DURABILITY =", on: settingSQLServer, values: []string{"DISABLED", "ALLOWED", "FORCED"}},
	{name: "DISABLE_BROKER", on: settingBoxed, bare: true},
	{name: "EMERGENCY", on: settingBoxed, bare: true},
	{name: "ENABLE_BROKER", on: settingBoxed, bare: true},
	{name: "ENCRYPTION", on: settingBoxed, since: gosmo.SQLServer2019, values: []string{"ON", "OFF", "SUSPEND", "RESUME"}},
	{name: "ENCRYPTION", on: settingAzureDB, values: []string{"ON", "OFF", "SUSPEND", "RESUME"}},
	{name: "ENCRYPTION", on: settingBoxed | settingManagedInstance, values: settingOnOff},
	{name: "ERROR_BROKER_CONVERSATIONS", on: settingBoxed, bare: true},
	{name: "FILESTREAM", on: settingBoxed, inside: filestreamOptions},
	{name: "HADR", on: settingBoxed, values: []string{"AVAILABILITY GROUP =", "OFF", "RESUME", "SUSPEND"}},
	{name: "HONOR_BROKER_PRIORITY", on: settingBoxed, values: settingOnOff},
	{name: "MEMORY_OPTIMIZED_ELEVATE_TO_SNAPSHOT", on: settingSQLServer, values: settingOnOff},
	{name: "MIXED_PAGE_ALLOCATION", on: settingBoxed, values: settingOnOff},
	{name: "MULTI_USER", on: settingBoxed | settingAzureDB, bare: true},
	{name: "NESTED_TRIGGERS =", on: settingBoxed, values: settingOnOff},
	{name: "NEW_BROKER", on: settingBoxed, bare: true},
	{name: "NUMERIC_ROUNDABORT", on: settingSQLServer, values: settingOnOff},
	{name: "OFFLINE", on: settingBoxed, bare: true},
	{name: "ONLINE", on: settingBoxed, bare: true},
	{name: "OPTIMIZED_LOCKING =", on: settingBoxed, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "PAGE_VERIFY", on: settingBoxed, values: []string{"CHECKSUM", "TORN_PAGE_DETECTION", "NONE"}},
	{name: "PARAMETERIZATION", on: settingSQLServer, values: []string{"SIMPLE", "FORCED"}},
	{name: "PARTNER", on: settingBoxed,
		values: []string{"FAILOVER", "FORCE_SERVICE_ALLOW_DATA_LOSS", "OFF", "RESUME", "SAFETY FULL", "SAFETY OFF", "SUSPEND"}},
	{name: "PERSISTENT_LOG_BUFFER =", on: settingBoxed, since: gosmo.SQLServer2017, values: settingOnOff, alone: true, inside: logBufferOptions},
	{name: "PROACTIVE_STATISTICS_REFRESH =", on: settingWarehouse, values: settingOnOff},
	{name: "QUERY_STORE", on: settingSQLServer, values: []string{"= ON", "= OFF", "CLEAR", "CLEAR ALL"}, inside: queryStoreOptions},
	{name: "QUOTED_IDENTIFIER", on: settingSQLServer, values: settingOnOff},
	{name: "READ_COMMITTED_SNAPSHOT", on: settingSQLServer, values: settingOnOff},
	{name: "READ_ONLY", on: settingBoxed | settingAzureDB, bare: true},
	{name: "READ_WRITE", on: settingBoxed | settingAzureDB, bare: true},
	{name: "RECOVERY", on: settingBoxed, values: []string{"FULL", "BULK_LOGGED", "SIMPLE"}},
	{name: "RECURSIVE_TRIGGERS", on: settingSQLServer, values: settingOnOff},
	{name: "RESTRICTED_USER", on: settingBoxed | settingAzureDB, bare: true},
	{name: "RESULT_SET_CACHING", on: settingWarehouse, values: settingOnOff},
	{name: "SINGLE_USER", on: settingBoxed, bare: true},
	{name: "TARGET_RECOVERY_TIME =", on: settingBoxed, values: []string{"# SECONDS", "# MINUTES"}},
	{name: "TEMPORAL_HISTORY_RETENTION", on: settingSQLServer, since: gosmo.SQLServer2017, values: settingOnOff},
	{name: "TIME_TRAVEL_RETENTION_PERIOD =", on: settingWarehouse, values: []string{"# DAYS"}},
	{name: "TIMESTAMP =", on: settingWarehouse, values: []string{"CURRENT_TIMESTAMP"}},
	{name: "TRANSFORM_NOISE_WORDS =", on: settingBoxed, values: settingOnOff},
	{name: "TRUSTWORTHY", on: settingBoxed, values: settingOnOff},
	{name: "TWO_DIGIT_YEAR_CUTOFF =", on: settingBoxed},
	{name: "VORDER =", on: settingWarehouse, values: []string{"OFF"}},
	{name: "WITNESS", on: settingBoxed, values: []string{"OFF"}},
}

// scopedOptions are ALTER DATABASE SCOPED CONFIGURATION's, one to a statement.
var scopedOptions = []setOption{
	{name: "ACCELERATED_PLAN_FORCING =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "ALLOW_BUILTIN_TVF_IN_ALL_COMPAT_LEVELS =", on: settingAzureDB, values: settingOnOff},
	{name: "ALLOW_STALE_VECTOR_INDEX =", on: settingAzureDB, values: settingOnOff},
	{name: "ASYNC_STATS_UPDATE_WAIT_AT_LOW_PRIORITY =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "BATCH_MODE_ADAPTIVE_JOINS =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "BATCH_MODE_MEMORY_GRANT_FEEDBACK =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "BATCH_MODE_ON_ROWSTORE =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "CE_FEEDBACK =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "CE_FEEDBACK_FOR_EXPRESSIONS =", on: settingBoxed, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "DEFERRED_COMPILATION_TV =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "DOP_FEEDBACK =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "ELEVATE_ONLINE =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingElevate},
	{name: "ELEVATE_RESUMABLE =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingElevate},
	{name: "EXEC_QUERY_STATS_FOR_SCALAR_FUNCTIONS =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "FORCE_SHOWPLAN_RUNTIME_PARAMETER_COLLECTION =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "FULLTEXT_INDEX_VERSION =", on: settingSQLServer, since: gosmo.SQLServer2025},
	{name: "GLOBAL_TEMPORARY_TABLE_AUTO_DROP =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "IDENTITY_CACHE =", on: settingSQLServer, since: gosmo.SQLServer2017, values: settingOnOff},
	{name: "INTERLEAVED_EXECUTION_TVF =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "ISOLATE_SECURITY_POLICY_CARDINALITY =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "LAST_QUERY_PLAN_STATS =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "LEDGER_DIGEST_STORAGE_ENDPOINT =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2022, values: []string{"OFF"}},
	{name: "LEGACY_CARDINALITY_ESTIMATION =", on: settingSQLServer, values: settingOnOff},
	{name: "LIGHTWEIGHT_QUERY_PROFILING =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: scopedMaxDOP, on: settingSQLServer},
	{name: "MEMORY_GRANT_FEEDBACK_PERCENTILE_GRANT =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "MEMORY_GRANT_FEEDBACK_PERSISTENCE =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "OPTIMIZE_FOR_AD_HOC_WORKLOADS =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "OPTIMIZED_PLAN_FORCING =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "OPTIMIZED_SP_EXECUTESQL =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "OPTIONAL_PARAMETER_OPTIMIZATION =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "PARAMETER_SENSITIVE_PLAN_OPTIMIZATION =", on: settingSQLServer, since: gosmo.SQLServer2022, values: settingOnOff},
	{name: "PARAMETER_SNIFFING =", on: settingSQLServer, values: settingOnOff},
	{name: "PAUSED_RESUMABLE_INDEX_ABORT_DURATION_MINUTES =", on: settingSQLServer, since: gosmo.SQLServer2022},
	{name: "PREVIEW_FEATURES =", on: settingBoxed | settingAzureDB, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "QUERY_OPTIMIZER_HOTFIXES =", on: settingSQLServer, values: settingOnOff},
	{name: "READABLE_SECONDARY_TEMPORARY_STATS_AUTO_CREATE =", on: settingSQLServer, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "READABLE_SECONDARY_TEMPORARY_STATS_AUTO_UPDATE =", on: settingSQLServer, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "ROW_MODE_MEMORY_GRANT_FEEDBACK =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "TIME_ZONE =", on: settingAzure, values: []string{"LOCAL"}},
	{name: "TSQL_SCALAR_UDF_INLINING =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "VERBOSE_TRUNCATION_WARNINGS =", on: settingSQLServer, since: gosmo.SQLServer2019, values: settingOnOff},
	{name: "XTP_PROCEDURE_EXECUTION_STATISTICS =", on: settingAzure, values: settingOnOff},
	{name: "XTP_PROCEDURE_EXECUTION_STATISTICS =", on: settingBoxed, since: gosmo.SQLServer2025, values: settingOnOff},
	{name: "XTP_QUERY_EXECUTION_STATISTICS =", on: settingAzure, values: settingOnOff},
	{name: "XTP_QUERY_EXECUTION_STATISTICS =", on: settingBoxed, since: gosmo.SQLServer2025, values: settingOnOff},
}

const scopedMaxDOP = "MAXDOP ="

var settingElevate = []string{"OFF", "WHEN_SUPPORTED", "FAIL_UNSUPPORTED"}

// scopedPrimaryOnly are the scoped options the server refuses FOR SECONDARY.
var scopedPrimaryOnly = []string{"ELEVATE_ONLINE =", "ELEVATE_RESUMABLE =", "GLOBAL_TEMPORARY_TABLE_AUTO_DROP =",
	"IDENTITY_CACHE =", "PAUSED_RESUMABLE_INDEX_ABORT_DURATION_MINUTES =", "PREVIEW_FEATURES ="}

// secondaryOptions is options as FOR SECONDARY takes them: a switch or MAXDOP
// may also follow the primary's.
func secondaryOptions(options []setOption) []setOption {
	options = slices.DeleteFunc(options, func(o setOption) bool { return slices.Contains(scopedPrimaryOnly, o.name) })
	for i, o := range options {
		if o.onOff() || o.name == scopedMaxDOP {
			options[i].values = append(slices.Clone(o.values), "PRIMARY")
		}
	}
	return options
}

// settingTerminations end an ALTER DATABASE ... SET.
var settingTerminations = []string{"WITH NO_WAIT", "WITH ROLLBACK AFTER # SECONDS", "WITH ROLLBACK IMMEDIATE"}

// compatibilityLevels are the values of COMPATIBILITY_LEVEL and the version
// that brought each past the oldest supported server's.
var compatibilityLevels = []struct {
	level string
	since gosmo.ServerVersion
}{
	{"170", gosmo.SQLServer2025}, {"160", gosmo.SQLServer2022}, {"150", gosmo.SQLServer2019},
	{"140", gosmo.SQLServer2017}, {"130", 0}, {"120", 0}, {"110", 0}, {"100", 0},
}

// settingOptions are the options s's statement takes on the connected server.
func (p *QueryPanel) settingOptions(s sqlparse.Setting) []setOption {
	switch {
	case s.Secondary:
		return secondaryOptions(p.serverOptions(scopedOptions))
	case s.Scoped:
		return p.serverOptions(scopedOptions)
	case s.Database:
		return p.serverOptions(databaseOptions)
	}
	return p.serverOptions(sessionOptions)
}

// serverOptions are the options of table the connected server has, the first of
// a name.
func (p *QueryPanel) serverOptions(table []setOption) []setOption {
	platform, info := settingBoxed, (*gosmo.ServerInfo)(nil)
	if p.conn.Server != nil {
		info = p.conn.Server.Info()
	}
	switch {
	case p.conn.IsFabricDW():
		platform = settingWarehouse
	case info.IsManagedInstance():
		platform = settingManagedInstance
	case info.IsAzure():
		platform = settingAzureDB
	}
	has := func(since gosmo.ServerVersion) bool { return since == 0 || info == nil || info.AtLeast(since) }
	var options []setOption
	for _, o := range table {
		if o.on&platform == 0 || !has(o.since) ||
			slices.ContainsFunc(options, func(had setOption) bool { return had.name == o.name }) {
			continue
		}
		if o.name == "COMPATIBILITY_LEVEL =" {
			for _, l := range compatibilityLevels {
				if has(l.since) {
					o.values = append(o.values, l.level)
				}
			}
		}
		options = append(options, o)
	}
	return options
}

// phraseRests is what is left of each phrase that starts with typed, those next
// needing a number or a group left out. whole reports that typed is one of
// them.
func phraseRests(typed, phrases []string) (rests []string, whole bool) {
	for _, phrase := range phrases {
		words := strings.Fields(phrase)
		if len(words) < len(typed) || !slices.EqualFunc(typed, words[:len(typed)], settingWordIs) {
			continue
		}
		switch words = words[len(typed):]; {
		case len(words) == 0:
			whole = true
		case words[0] != sqlparse.SettingNumber:
			rest, _, _ := strings.Cut(strings.Join(words, " "), " "+sqlparse.SettingNumber)
			if !slices.Contains(rests, rest) {
				rests = append(rests, rest)
			}
		}
	}
	return rests, whole
}

// settingWordIs reports whether typed is the phrase's word. A compatibility
// level is a number the phrase spells out.
func settingWordIs(typed, word string) bool {
	return typed == word || typed == sqlparse.SettingNumber && word[0] >= '0' && word[0] <= '9'
}

// settingCandidates answers inside a SET, or an ALTER DATABASE past its SET:
// the options the server has, the values of the one typed, and past them how
// the statement ends or what starts the next.
func (p *QueryPanel) settingCandidates(pos *completionPosition, post *completionPost) ([]editor.CompletionItem, bool) {
	if sqlparse.HasSigil(pos.prefix) || !slices.ContainsFunc(pos.tokens, func(tok sqlparse.Token) bool {
		return tok.Start < pos.at && keywordIs(tok, "SET")
	}) {
		return nil, false
	}
	// "IF … SET NOCOUNT ON ELSE |": the IF's other branch, a statement.
	before := len(pos.tokens)
	if i := slices.IndexFunc(pos.tokens, func(tok sqlparse.Token) bool { return tok.Start >= pos.at }); i >= 0 {
		before = i
	}
	if before > 0 && keywordIs(pos.tokens[before-1], "ELSE") {
		return nil, false
	}
	s, ok := sqlparse.SettingAt(pos.buf, keywordStatementStart(pos.buf, pos.tokens[0].Start, pos.at), pos.at)
	if !ok || s.Open {
		return nil, ok // optionListCandidates has what it knows of a group
	}
	words, table, complete := p.settingWordsAt(s)
	if table {
		inv, waiting := p.ddlInventory(post)
		if inv == nil {
			return waiting, true
		}
		items, wait := p.ddlObjectCandidates(pos, inv, sqlparse.DDL{Kinds: sqlparse.DDLTable})
		if wait {
			items = []editor.CompletionItem{loadingCompletionItem}
		}
		return items, true
	}
	last := pos.at
	for _, tok := range pos.tokens {
		if tok.Start < pos.at {
			last = tok.Start
		}
	}
	if complete && (pos.prefix != "" || slices.Contains(pos.buf[last:pos.at], '\n')) {
		for _, w := range append(statementKeywordChoices(p.conn.IsFabricDW()), "DECLARE", "SET") {
			if !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	items := securityKeywordItems(pos, words)
	for i := range items {
		// A fully typed ON or OFF ends the option: Enter breaks the line.
		if statementFinalWords[items[i].Label] && strings.EqualFold(pos.prefix, items[i].Label) {
			items[i].Soft = true
		}
	}
	return items, true
}

// settingWordsAt is the words that may be typed at s. table reports that a
// table's name goes there instead, complete that the statement may end there.
func (p *QueryPanel) settingWordsAt(s sqlparse.Setting) (words []string, table, complete bool) {
	options, items := p.settingOptions(s), s.Items
	if s.Scoped && len(items) > 1 {
		return nil, false, false // it sets one
	}
	// "SET STATISTICS IO, TIME ON" has the first word once.
	if !s.Database && len(items) > 1 {
		statistics := len(items[0]) > 0 && items[0][0] == "STATISTICS"
		if statistics {
			items = slices.Clone(items)
			for i := 1; i < len(items); i++ {
				items[i] = append([]string{"STATISTICS"}, items[i]...)
			}
		}
		options = slices.DeleteFunc(options, func(o setOption) bool {
			return !o.onOff() || o.name == identityInsert || strings.HasPrefix(o.name, "STATISTICS ") != statistics
		})
		if !slices.ContainsFunc(options, func(o setOption) bool { return settingNames(items[0], o) }) {
			return nil, false, false
		}
	}
	item := items[len(items)-1]
	if len(item) > 0 && item[0] == identityInsert && !s.Database && !s.Scoped {
		if len(item) == 1 {
			return nil, true, false
		}
		name := 1
		for i, w := range item {
			if w == "." {
				name = i + 1
			}
		}
		items = [][]string{append([]string{identityInsert}, item[min(name+1, len(item)):]...)}
	}
	words, complete = optionWords(options, items, s.Database && !p.conn.IsFabricDW())
	return words, false, complete
}

// optionWords is the words that may be typed at the end of the last of items,
// each one of options. terminated reports that WITH <termination> may follow,
// complete that the last item may end there.
func optionWords(options []setOption, items [][]string, terminated bool) (words []string, complete bool) {
	item := items[len(items)-1]
	var names []string
	for _, o := range options {
		if settingNames(item, o) {
			return o.valueWords(item[len(strings.Fields(o.name)):], terminated && !o.alone)
		}
		if !slices.ContainsFunc(items[:len(items)-1], func(listed []string) bool { return settingNames(listed, o) }) {
			names = append(names, o.name)
		}
	}
	words, _ = phraseRests(item, names)
	// An option the table does not have: what follows it is not known.
	return words, len(item) > 1 && len(words) == 0
}

// settingNames reports whether item starts with o's name.
func settingNames(item []string, o setOption) bool {
	name := strings.Fields(o.name)
	return len(item) >= len(name) && slices.Equal(item[:len(name)], name)
}

// valueWords is optionWords after the name of o, args being what is typed since.
func (o setOption) valueWords(args []string, terminated bool) (words []string, complete bool) {
	if with := slices.Index(args, "WITH"); terminated && with >= 0 {
		words, complete = phraseRests(args[with:], settingTerminations)
		// SECONDS may be left out.
		return words, complete || args[len(args)-1] == sqlparse.SettingNumber
	}
	if len(args) > 0 && args[len(args)-1] == sqlparse.SettingGroup {
		complete = true // QUERY_STORE = ON (...)
	} else {
		words, complete = phraseRests(args, o.values)
		complete = complete || o.bare || len(o.values) == 0 && len(args) > 0
		if len(o.then) > 0 && len(args) > 0 {
			rest := args[1:] // the values with a then are one word
			if len(rest) > 0 || complete {
				more, _ := phraseRests(rest, o.then)
				words = append(words, more...)
			}
		}
	}
	if complete && terminated {
		ends, _ := phraseRests(nil, settingTerminations)
		words = append(words, ends...)
	}
	return words, complete
}
