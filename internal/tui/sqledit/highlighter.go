package sqledit

import (
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/radix29/gossms/internal/sqltext"
	"github.com/radix29/tuikit/controls/editor"
	"github.com/radix29/tuikit/theme"
)

// sqlKeywords is the T-SQL keyword set highlighted as a keyword: reserved
// words, data types, constants and control flow, grouped by category below.
// init adds sqlSystemFunctions, which colour as keywords unless the palette
// gives EditorSystemFunction a colour of its own.
var sqlKeywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "INSERT": true, "UPDATE": true,
	"DELETE": true, "CREATE": true, "DROP": true, "ALTER": true, "TABLE": true,
	"INDEX": true, "VIEW": true, "PROCEDURE": true, "FUNCTION": true, "TRIGGER": true,
	"DATABASE": true, "SCHEMA": true, "AND": true, "OR": true, "NOT": true,
	"IN": true, "IS": true, "NULL": true, "LIKE": true, "BETWEEN": true,
	"JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true, "FULL": true,
	"OUTER": true, "ON": true, "AS": true, "ORDER": true, "BY": true,
	"GROUP": true, "HAVING": true, "QUALIFY": true, "DISTINCT": true, "TOP": true, "LIMIT": true,
	"OFFSET": true, "UNION": true, "ALL": true, "EXISTS": true, "CASE": true,
	"WHEN": true, "THEN": true, "ELSE": true, "END": true, "IF": true,
	"BEGIN": true, "COMMIT": true, "ROLLBACK": true, "TRANSACTION": true,
	"EXEC": true, "EXECUTE": true, "SET": true, "USE": true, "GO": true,
	"WITH": true, "DECLARE": true, "PRINT": true, "RETURN": true,
	"COPY": true, "ENABLE": true, "DISABLE": true,
	"PATH": true, "AUTO": true, "WITHOUT_ARRAY_WRAPPER": true, "INCLUDE_NULL_VALUES": true,
	"INT": true, "BIGINT": true, "VARCHAR": true, "NVARCHAR": true, "CHAR": true,
	"NCHAR": true, "TEXT": true, "NTEXT": true, "DATETIME": true, "DATE": true,
	"TIME": true, "BIT": true, "FLOAT": true, "DECIMAL": true, "NUMERIC": true,
	"MONEY": true, "UNIQUEIDENTIFIER": true, "VARBINARY": true,
	"PRIMARY": true, "KEY": true, "FOREIGN": true, "REFERENCES": true,
	"CONSTRAINT": true, "DEFAULT": true, "IDENTITY": true, "UNIQUE": true,
	"CHECK": true, "CASCADE": true,

	// Reserved keywords (todo/keywords.md) not already covered above.
	"ADD": true, "ANY": true, "ASC": true, "AUTHORIZATION": true, "BACKUP": true,
	"BREAK": true, "BROWSE": true, "BULK": true, "CHECKPOINT": true, "CLOSE": true,
	"CLUSTERED": true, "COALESCE": true, "COLLATE": true, "COLUMN": true,
	"COMPUTE": true, "CONTAINS": true, "CONTAINSTABLE": true, "CONTINUE": true,
	"CONVERT": true, "CROSS": true, "CURRENT": true, "CURRENT_DATE": true,
	"CURRENT_TIME": true, "CURRENT_TIMESTAMP": true, "CURRENT_USER": true,
	"CURSOR": true, "DBCC": true, "DEALLOCATE": true, "DENY": true, "DESC": true,
	"DISK": true, "DISTRIBUTED": true, "DOUBLE": true, "DUMP": true, "ERRLVL": true,
	"ESCAPE": true, "EXCEPT": true, "EXIT": true, "EXTERNAL": true, "FETCH": true,
	"FILE": true, "FILLFACTOR": true, "FOR": true, "FREETEXT": true,
	"FREETEXTTABLE": true, "GOTO": true, "GRANT": true, "HOLDLOCK": true,
	"IDENTITY_INSERT": true, "IDENTITYCOL": true, "INTERSECT": true, "INTO": true,
	"KILL": true, "LINENO": true, "LOAD": true, "MERGE": true, "NATIONAL": true,
	"NOCHECK": true, "NONCLUSTERED": true, "NULLIF": true, "OF": true, "OFF": true,
	"OFFSETS": true, "OPEN": true, "OPENDATASOURCE": true, "OPENQUERY": true,
	"OPENROWSET": true, "OPENXML": true, "OPTION": true, "OVER": true,
	"PERCENT": true, "PIVOT": true, "PLAN": true, "PRECISION": true, "PROC": true,
	"PUBLIC": true, "RAISERROR": true, "READ": true, "READTEXT": true,
	"RECONFIGURE": true, "REPLICATION": true, "RESTORE": true, "RESTRICT": true,
	"REVERT": true, "REVOKE": true, "ROWCOUNT": true, "ROWGUIDCOL": true,
	"RULE": true, "SAVE": true, "SECURITYAUDIT": true,
	"SEMANTICKEYPHRASETABLE": true, "SEMANTICSIMILARITYDETAILSTABLE": true,
	"SEMANTICSIMILARITYTABLE": true, "SESSION_USER": true, "SETUSER": true,
	"SHUTDOWN": true, "SOME": true, "STATISTICS": true, "SYSTEM_USER": true,
	"TABLESAMPLE": true, "TEXTSIZE": true, "TO": true, "TRAN": true,
	"TRUNCATE": true, "TRY_CONVERT": true, "TSEQUAL": true, "UNPIVOT": true,
	"UPDATETEXT": true, "USER": true, "VALUES": true, "VARYING": true,
	"WAITFOR": true, "DELAY": true, "WHILE": true, "WITHIN": true, "WRITETEXT": true,

	// Unreserved words completion offers as keywords that rarely name a
	// column: object kinds, clause options and permissions. TYPE, VALUE,
	// ROLE, SERVER, MESSAGE, OBJECT and the like are left plain on purpose.
	"SEQUENCE": true, "SYNONYM": true, "LOGIN": true, "CERTIFICATE": true,
	"CREDENTIAL": true, "ASSEMBLY": true, "ENDPOINT": true, "QUEUE": true,
	"CONTRACT": true, "ROUTE": true, "CATALOG": true, "FULLTEXT": true,
	"STOPLIST": true, "SYMMETRIC": true, "ASYMMETRIC": true, "AVAILABILITY": true,
	"SCOPED": true, "USING": true, "OUT": true, "RECOMPILE": true,
	"SCHEMABINDING": true, "ENCRYPTION": true, "TIES": true, "NULLS": true,
	"IGNORE": true, "RESPECT": true, "SYSTEM_TIME": true, "READONLY": true,
	"EXPLICIT": true, "RAW": true, "ABSENT": true, "RECEIVE": true, "SEND": true,
	"CONTROL": true, "CONNECT": true, "IMPERSONATE": true,

	// Data types (todo/keywords.md) not already covered above.
	"BINARY": true, "DATETIME2": true, "DATETIMEOFFSET": true, "DEC": true,
	"GEOGRAPHY": true, "GEOMETRY": true, "HIERARCHYID": true, "IMAGE": true,
	"JSON": true, "REAL": true, "ROWVERSION": true, "SMALLDATETIME": true,
	"SMALLINT": true, "SMALLMONEY": true, "SQL_VARIANT": true, "TIMESTAMP": true,
	"TINYINT": true, "VECTOR": true, "XML": true,

	// Constants, system variables, and control-flow words (todo/keywords.md)
	// not already covered above.
	"TRUE": true, "FALSE": true,
	"TRY": true, "CATCH": true, "THROW": true,

	// Non-reserved clause keywords: APPLY, OUTPUT, window frames, grouping
	// sets, sequences, MERGE, AT TIME ZONE, index INCLUDE.
	"APPLY": true, "OUTPUT": true, "PARTITION": true, "ROWS": true, "RANGE": true,
	"PRECEDING": true, "FOLLOWING": true, "UNBOUNDED": true, "WINDOW": true,
	"ROLLUP": true, "CUBE": true, "SETS": true, "RETURNS": true, "NEXT": true,
	"ONLY": true, "NOCOUNT": true, "XACT_ABORT": true, "MATCHED": true,
	"INCLUDE": true, "AT": true, "ZONE": true, "SYSNAME": true,
	// OPTION (LABEL = '...'): reserved in Synapse, accepted by Fabric Warehouse.
	"LABEL": true,
}

// sqlSystemFunctions are the built-in functions and @@ system functions SSMS
// colours as system functions (magenta). Reserved words that are also
// functions (CONVERT, COALESCE, NULLIF, LEFT, RIGHT, CHAR, ...) stay in
// sqlKeywords alone.
var sqlSystemFunctions = map[string]bool{
	"@@IDENTITY": true, "@@ROWCOUNT": true,
	"@@ERROR": true, "@@TRANCOUNT": true, "@@VERSION": true,

	// Built-in functions, by category. Entries already listed above as
	// reserved words or data types (CHAR, LEFT, RIGHT, NCHAR, CONVERT,
	// TRY_CONVERT, COALESCE, NULLIF, FOR, XML, OPENXML, GEOGRAPHY,
	// GEOMETRY) aren't repeated here.
	"AVG": true, "CHECKSUM_AGG": true, "COUNT": true, "COUNT_BIG": true,
	"GROUPING": true, "GROUPING_ID": true, "MAX": true, "MIN": true,
	"STDEV": true, "STDEVP": true, "STRING_AGG": true, "SUM": true, "VAR": true,
	"VARP":   true,
	"MEDIAN": true, "QUANTILE": true, "APPROX_MEDIAN": true, "APPROX_QUANTILE": true,

	"ASCII": true, "CHARINDEX": true, "CONCAT": true, "CONCAT_WS": true,
	"DIFFERENCE": true, "FORMAT": true, "LEN": true, "LOWER": true, "LTRIM": true,
	"PATINDEX": true, "QUOTENAME": true, "REPLACE": true, "REPLICATE": true,
	"REVERSE": true, "RTRIM": true, "SOUNDEX": true, "SPACE": true,
	"STRING_ESCAPE": true, "STRING_SPLIT": true, "STUFF": true, "SUBSTRING": true,
	"TRANSLATE": true, "TRIM": true, "UNICODE": true, "UPPER": true,

	"DATEADD": true, "DATEDIFF": true, "DATEDIFF_BIG": true,
	"DATEFROMPARTS": true, "DATENAME": true, "DATEPART": true,
	"DATETIME2FROMPARTS": true, "DATETIMEFROMPARTS": true, "DAY": true,
	"EOMONTH": true, "GETDATE": true, "GETUTCDATE": true, "MONTH": true,
	"SMALLDATETIMEFROMPARTS": true, "SYSDATETIME": true,
	"SYSDATETIMEOFFSET": true, "SYSUTCDATETIME": true, "TIMEFROMPARTS": true,
	"YEAR": true,

	"ABS": true, "ACOS": true, "ASIN": true, "ATAN": true, "ATN2": true,
	"CEILING": true, "COS": true, "COT": true, "DEGREES": true, "EXP": true,
	"FLOOR": true, "LOG": true, "LOG10": true, "PI": true, "POWER": true,
	"RADIANS": true, "RAND": true, "ROUND": true, "SIGN": true, "SIN": true,
	"SQRT": true, "SQUARE": true, "TAN": true,

	"CAST": true, "PARSE": true, "TRY_CAST": true, "TRY_PARSE": true,

	"CHOOSE": true, "IIF": true, "ISNULL": true,

	"ISJSON": true, "JSON_ARRAY": true, "JSON_MODIFY": true, "JSON_OBJECT": true,
	"JSON_PATH_EXISTS": true, "JSON_QUERY": true, "JSON_VALUE": true,
	"OPENJSON": true,

	"APP_NAME": true, "DB_ID": true, "DB_NAME": true, "HOST_NAME": true,
	"NEWID": true, "NEWSEQUENTIALID": true, "OBJECT_ID": true,
	"OBJECT_NAME": true, "SCOPE_IDENTITY": true, "SESSION_CONTEXT": true,
	"SUSER_ID": true, "SUSER_NAME": true, "SUSER_SNAME": true, "USER_ID": true,
	"USER_NAME": true,

	"CHECKSUM": true, "BINARY_CHECKSUM": true, "HASHBYTES": true,

	"CUME_DIST": true, "DENSE_RANK": true, "FIRST_VALUE": true, "LAG": true,
	"LAST_VALUE": true, "LEAD": true, "NTILE": true, "PERCENT_RANK": true,
	"PERCENTILE_CONT": true, "PERCENTILE_DISC": true, "RANK": true,
	"ROW_NUMBER": true,

	"STGEOMFROMTEXT": true,

	// Built-ins completion offers (builtinDefinitions); kept in step by
	// TestEveryCompletionBuiltinIsHighlighted in package tui.
	"APPROX_COUNT_DISTINCT": true, "APPROX_PERCENTILE_CONT": true, "APPROX_PERCENTILE_DISC": true,
	"JSON_ARRAYAGG": true, "JSON_OBJECTAGG": true, "ANY_VALUE": true, "PRODUCT": true,
	"UNISTR": true, "JSON_CONTAINS": true, "DATE_BUCKET": true, "DATETRUNC": true,
	"HOST_ID": true, "ORIGINAL_LOGIN": true, "CURRENT_TIMEZONE": true, "CURRENT_TIMEZONE_ID": true,
	"IS_SRVROLEMEMBER": true, "GREATEST": true, "LEAST": true,
	"BIT_COUNT": true, "GET_BIT": true, "SET_BIT": true, "LEFT_SHIFT": true, "RIGHT_SHIFT": true,
	"REGEXP_COUNT": true, "REGEXP_INSTR": true, "REGEXP_LIKE": true, "REGEXP_REPLACE": true,
	"REGEXP_SUBSTR": true, "REGEXP_MATCHES": true, "REGEXP_SPLIT_TO_TABLE": true,
	"EDIT_DISTANCE": true, "EDIT_DISTANCE_SIMILARITY": true,
	"JARO_WINKLER_DISTANCE": true, "JARO_WINKLER_SIMILARITY": true,
	"BASE64_ENCODE": true, "BASE64_DECODE": true,
	"VECTOR_DISTANCE": true, "VECTOR_NORM": true, "VECTOR_NORMALIZE": true,
	"VECTORPROPERTY": true, "VECTOR_SEARCH": true,
	"AI_ANALYZE_SENTIMENT": true, "AI_CLASSIFY": true, "AI_EXTRACT": true, "AI_FIX_GRAMMAR": true,
	"AI_GENERATE_RESPONSE": true, "AI_SUMMARIZE": true, "AI_TRANSLATE": true,
	"AI_GENERATE_EMBEDDINGS": true, "AI_GENERATE_CHUNKS": true,
	"ERROR_LINE": true, "ERROR_MESSAGE": true, "ERROR_NUMBER": true, "ERROR_PROCEDURE": true,
	"ERROR_SEVERITY": true, "ERROR_STATE": true, "XACT_STATE": true,
	"CONTEXT_INFO": true, "CURRENT_TRANSACTION_ID": true, "ROWCOUNT_BIG": true,
	"GENERATE_SERIES": true, "DATALENGTH": true, "STR": true, "DATETIMEOFFSETFROMPARTS": true,
	"ISDATE": true, "ISNUMERIC": true, "SWITCHOFFSET": true, "TODATETIMEOFFSET": true,
	"SCHEMA_ID": true, "SCHEMA_NAME": true, "OBJECT_SCHEMA_NAME": true, "OBJECT_DEFINITION": true,
	"OBJECTPROPERTY": true, "OBJECTPROPERTYEX": true, "COLUMNPROPERTY": true,
	"COL_LENGTH": true, "COL_NAME": true, "TYPE_ID": true, "TYPE_NAME": true, "TYPEPROPERTY": true,
	"DATABASEPROPERTYEX": true, "SERVERPROPERTY": true, "CONNECTIONPROPERTY": true,
	"SUSER_SID": true, "IS_MEMBER": true, "IS_ROLEMEMBER": true, "HAS_PERMS_BY_NAME": true,
	"COLLATIONPROPERTY": true, "PARSENAME": true, "STATS_DATE": true, "INDEX_COL": true,
	"INDEXKEY_PROPERTY": true, "INDEXPROPERTY": true, "COMPRESS": true, "DECOMPRESS": true,
	"IDENT_CURRENT": true, "IDENT_INCR": true, "IDENT_SEED": true, "SQL_VARIANT_PROPERTY": true,
	"FORMATMESSAGE": true, "DATABASE_PRINCIPAL_ID": true, "SESSIONPROPERTY": true,
	"LOGINPROPERTY": true, "CRYPT_GEN_RANDOM": true,

	// Further documented built-ins (learn.microsoft.com, Transact-SQL
	// functions). Synapse-only SESSION_ID is left out: session_id is a
	// column in nearly every DMV query.
	"APPLOCK_MODE": true, "APPLOCK_TEST": true, "ASSEMBLYPROPERTY": true,
	"ASYMKEY_ID": true, "ASYMKEYPROPERTY": true, "CERT_ID": true, "CERTENCODED": true,
	"CERTPRIVATEKEY": true, "CERTPROPERTY": true, "COLUMNS_UPDATED": true,
	"CURRENT_REQUEST_ID": true, "CURSOR_STATUS": true,
	"DECRYPTBYASYMKEY": true, "DECRYPTBYCERT": true, "DECRYPTBYKEY": true,
	"DECRYPTBYKEYAUTOASYMKEY": true, "DECRYPTBYKEYAUTOCERT": true, "DECRYPTBYPASSPHRASE": true,
	"ENCRYPTBYASYMKEY": true, "ENCRYPTBYCERT": true, "ENCRYPTBYKEY": true, "ENCRYPTBYPASSPHRASE": true,
	"EDGE_ID_FROM_PARTS": true, "GRAPH_ID_FROM_EDGE_ID": true, "GRAPH_ID_FROM_NODE_ID": true,
	"NODE_ID_FROM_PARTS": true, "OBJECT_ID_FROM_EDGE_ID": true, "OBJECT_ID_FROM_NODE_ID": true,
	"EVENTDATA": true, "FILE_ID": true, "FILE_IDEX": true, "FILE_NAME": true,
	"FILEGROUP_ID": true, "FILEGROUP_NAME": true, "FILEGROUPPROPERTY": true,
	"FILEPROPERTY": true, "FILEPROPERTYEX": true,
	"FULLTEXTCATALOGPROPERTY": true, "FULLTEXTSERVICEPROPERTY": true,
	"GET_FILESTREAM_TRANSACTION_CONTEXT": true, "GETANSINULL": true, "HAS_DBACCESS": true,
	"IS_OBJECTSIGNED": true, "KEY_GUID": true, "KEY_ID": true, "KEY_NAME": true,
	"MIN_ACTIVE_ROWVERSION": true, "ORIGINAL_DB_NAME": true, "PERMISSIONS": true,
	"PWDCOMPARE": true, "PWDENCRYPT": true, "SIGNBYASYMKEY": true, "SIGNBYCERT": true,
	"SYMKEYPROPERTY": true, "TERTIARY_WEIGHTS": true, "TEXTPTR": true, "TEXTVALID": true,
	"TRIGGER_NESTLEVEL": true, "VERIFYSIGNEDBYASYMKEY": true, "VERIFYSIGNEDBYCERT": true,

	// Documented @@ configuration and statistical functions.
	"@@CONNECTIONS": true, "@@CPU_BUSY": true, "@@CURSOR_ROWS": true, "@@DATEFIRST": true,
	"@@DBTS": true, "@@FETCH_STATUS": true, "@@IDLE": true, "@@IO_BUSY": true,
	"@@LANGID": true, "@@LANGUAGE": true, "@@LOCK_TIMEOUT": true, "@@MAX_CONNECTIONS": true,
	"@@MAX_PRECISION": true, "@@NESTLEVEL": true, "@@OPTIONS": true, "@@PACK_RECEIVED": true,
	"@@PACK_SENT": true, "@@PACKET_ERRORS": true, "@@PROCID": true, "@@REMSERVER": true,
	"@@SERVERNAME": true, "@@SERVICENAME": true, "@@SPID": true, "@@TEXTSIZE": true,
	"@@TIMETICKS": true, "@@TOTAL_ERRORS": true, "@@TOTAL_READ": true, "@@TOTAL_WRITE": true,
}

func init() {
	for w := range sqlSystemFunctions {
		sqlKeywords[w] = true
	}
}

// systemSchemas are the schemas whose objects SSMS colours as system objects:
// "sys.objects", "INFORMATION_SCHEMA.TABLES".
var systemSchemas = map[string]bool{"SYS": true, "INFORMATION_SCHEMA": true}

// systemProcs are the system stored procedures SSMS colours maroon. User
// procedures stay plain text, also after EXEC.
var systemProcs = map[string]bool{
	"SP_ADDEXTENDEDPROPERTY": true, "SP_ADDLINKEDSERVER": true,
	"SP_ADDLINKEDSRVLOGIN": true, "SP_ADDLOGIN": true, "SP_ADDMESSAGE": true,
	"SP_ADDROLE": true, "SP_ADDROLEMEMBER": true, "SP_ADDSRVROLEMEMBER": true,
	"SP_ADDUSER": true, "SP_ADD_JOB": true, "SP_ADD_JOBSCHEDULE": true,
	"SP_ADD_JOBSERVER": true, "SP_ADD_JOBSTEP": true, "SP_ALTERMESSAGE": true,
	"SP_ATTACH_DB": true, "SP_AUTOSTATS": true, "SP_BINDRULE": true,
	"SP_CHANGEDBOWNER": true, "SP_CHANGEOBJECTOWNER": true, "SP_CHANGE_USERS_LOGIN": true,
	"SP_CONFIGURE": true, "SP_CREATESTATS": true, "SP_CREATE_PLAN_GUIDE": true,
	"SP_CURSOR": true, "SP_CURSORCLOSE": true, "SP_CURSORFETCH": true,
	"SP_CURSOROPEN": true, "SP_CYCLE_ERRORLOG": true, "SP_DATABASES": true,
	"SP_DATATYPE_INFO": true, "SP_DBCMPTLEVEL": true, "SP_DBMMONITORRESULTS": true,
	"SP_DB_VARDECIMAL_STORAGE_FORMAT": true, "SP_DEFAULTDB": true,
	"SP_DEFAULTLANGUAGE": true, "SP_DELETE_JOB": true, "SP_DEPENDS": true,
	"SP_DESCRIBE_FIRST_RESULT_SET": true, "SP_DESCRIBE_UNDECLARED_PARAMETERS": true,
	"SP_DETACH_DB": true, "SP_DROPEXTENDEDPROPERTY": true, "SP_DROPLINKEDSRVLOGIN": true,
	"SP_DROPLOGIN": true, "SP_DROPMESSAGE": true, "SP_DROPROLE": true,
	"SP_DROPROLEMEMBER": true, "SP_DROPSERVER": true, "SP_DROPSRVROLEMEMBER": true,
	"SP_DROPUSER": true, "SP_DROP_TRUSTED_ASSEMBLY": true,
	"SP_ESTIMATE_DATA_COMPRESSION_SAVINGS": true, "SP_EXECUTE": true,
	"SP_EXECUTESQL": true, "SP_EXECUTE_EXTERNAL_SCRIPT": true, "SP_FKEYS": true,
	"SP_GETAPPLOCK": true, "SP_GET_QUERY_TEMPLATE": true, "SP_GRANTDBACCESS": true,
	"SP_GRANTLOGIN": true, "SP_HELP": true, "SP_HELPCONSTRAINT": true, "SP_HELPDB": true,
	"SP_HELPFILE": true, "SP_HELPFILEGROUP": true, "SP_HELPINDEX": true,
	"SP_HELPLINKEDSRVLOGIN": true, "SP_HELPLOGINS": true, "SP_HELPROLE": true,
	"SP_HELPROLEMEMBER": true, "SP_HELPROTECT": true, "SP_HELPSERVER": true,
	"SP_HELPSRVROLE": true, "SP_HELPSRVROLEMEMBER": true, "SP_HELPSTATS": true,
	"SP_HELPTEXT": true, "SP_HELPTRIGGER": true, "SP_HELPUSER": true, "SP_HELP_JOB": true,
	"SP_INDEXOPTION": true, "SP_LOCK": true, "SP_MONITOR": true, "SP_MSFOREACHDB": true,
	"SP_MSFOREACHTABLE": true, "SP_PKEYS": true, "SP_PREPARE": true, "SP_PREPEXEC": true,
	"SP_PROCOPTION": true, "SP_QUERY_STORE_FLUSH_DB": true,
	"SP_QUERY_STORE_FORCE_PLAN": true, "SP_QUERY_STORE_REMOVE_PLAN": true,
	"SP_QUERY_STORE_REMOVE_QUERY": true, "SP_QUERY_STORE_RESET_EXEC_STATS": true,
	"SP_QUERY_STORE_UNFORCE_PLAN": true, "SP_RECOMPILE": true,
	"SP_REFRESHSQLMODULE": true, "SP_REFRESHVIEW": true, "SP_RELEASEAPPLOCK": true,
	"SP_RENAME": true, "SP_RENAMEDB": true, "SP_RESET_CONNECTION": true,
	"SP_REVOKEDBACCESS": true, "SP_REVOKELOGIN": true, "SP_SEND_DBMAIL": true,
	"SP_SERVEROPTION": true, "SP_SERVER_INFO": true, "SP_SETAPPROLE": true,
	"SP_SETTRIGGERORDER": true, "SP_SET_SESSION_CONTEXT": true, "SP_SPACEUSED": true,
	"SP_SPROC_COLUMNS": true, "SP_START_JOB": true, "SP_STATISTICS": true,
	"SP_STOP_JOB": true, "SP_STORED_PROCEDURES": true, "SP_TABLES": true,
	"SP_TABLE_PRIVILEGES": true, "SP_TRACE_CREATE": true, "SP_TRACE_SETEVENT": true,
	"SP_TRACE_SETFILTER": true, "SP_TRACE_SETSTATUS": true, "SP_UNPREPARE": true,
	"SP_UNSETAPPROLE": true, "SP_UPDATEEXTENDEDPROPERTY": true, "SP_UPDATESTATS": true,
	"SP_UPDATE_JOB": true, "SP_VALIDNAME": true, "SP_WHO": true, "SP_WHO2": true,
	"SP_XML_PREPAREDOCUMENT": true, "SP_XML_REMOVEDOCUMENT": true, "XP_CMDSHELL": true,
	"XP_DIRTREE": true, "XP_FILEEXIST": true, "XP_FIXEDDRIVES": true,
	"XP_INSTANCE_REGREAD": true, "XP_LOGINCONFIG": true, "XP_LOGININFO": true,
	"XP_MSVER": true, "XP_READERRORLOG": true, "XP_REGREAD": true, "XP_SPRINTF": true,
	"XP_SQLMAINT": true,
}

// sqlOperatorWords are the keywords SSMS colours as operators (grey) rather
// than as keywords: logical operators and join qualifiers. Each is also in
// sqlKeywords, which colours them under palettes without EditorOperatorWordsAsOperators.
var sqlOperatorWords = map[string]bool{
	"ALL": true, "AND": true, "ANY": true, "BETWEEN": true, "CROSS": true,
	"EXISTS": true, "FULL": true, "IN": true, "INNER": true, "IS": true,
	"JOIN": true, "LEFT": true, "LIKE": true, "NOT": true, "NULL": true,
	"OR": true, "OUTER": true, "RIGHT": true, "SOME": true,
}

// dbccCommands are the documented DBCC command names, which SSMS colours as
// built-ins (teal) in the word after DBCC.
var dbccCommands = map[string]bool{
	"CHECKALLOC": true, "CHECKCATALOG": true, "CHECKCONSTRAINTS": true,
	"CHECKDB": true, "CHECKFILEGROUP": true, "CHECKIDENT": true, "CHECKTABLE": true,
	"CLEANTABLE": true, "CLONEDATABASE": true, "DBREINDEX": true,
	"DROPCLEANBUFFERS": true, "FREEPROCCACHE": true, "FREESESSIONCACHE": true,
	"FREESYSTEMCACHE": true, "HELP": true, "INDEXDEFRAG": true, "INPUTBUFFER": true,
	"OPENTRAN": true, "OUTPUTBUFFER": true, "PDW_SHOWSPACEUSED": true,
	"PROCCACHE": true, "SHOW_STATISTICS": true, "SHOWCONTIG": true,
	"SHRINKDATABASE": true, "SHRINKFILE": true, "SQLPERF": true, "TRACEOFF": true,
	"TRACEON": true, "TRACESTATUS": true, "UPDATEUSAGE": true, "USEROPTIONS": true,
}

// Highlighter is the T-SQL syntax highlighter for a editor.Editor.
//
// It colours what sqltext.Next lexes — the lexer the executor splits batches by
// and Ctrl+Enter selects statements by — so a keyword inside a [bracketed] or
// "quoted" identifier is not coloured, and a "/*" inside one opens no comment. A
// literal, identifier or comment left open at the end of a line carries onto the
// next, as it does for the server.
//
// The state each line begins in comes from LineState, the Document's cache (see
// editor.LineStateAt): replaying every prior line per row would be O(H*N) per
// Draw, and Draw runs on every event. The cache lives on the Document, not in
// this closure, so LineState reads the same states instead of lexing the script
// a second time, and the returned Highlighter holds no state.
func Highlighter(p *theme.Palette) editor.Highlighter {
	return func(doc *editor.Document, idx int) []editor.ColorRun {
		// Built per call, not once: p is the live palette, so a theme switch
		// recolours an open editor.
		kwStyle := theme.On(p.EditorBg, p.EditorKeyword).Bold(!p.EditorKeywordPlain)
		fnStyle := theme.On(p.EditorBg, orColor(p.EditorSystemFunction, p.EditorKeyword)).Bold(!p.EditorKeywordPlain)
		strStyle := theme.On(p.EditorBg, p.EditorString)
		cmtStyle := theme.On(p.EditorBg, p.EditorComment)
		numStyle := theme.On(p.EditorBg, p.EditorNumber)
		// Operators and DBCC command names are plain text unless the palette
		// gives them a colour of their own; a run in plain text would change
		// nothing on screen, so none is emitted.
		opColor, builtinColor := orColor(p.EditorOperator, p.Text), orColor(p.EditorBuiltin, p.Text)
		sysColor, procColor := orColor(p.EditorSystemObject, p.Text), orColor(p.EditorStoredProc, p.Text)
		colorOps, colorBuiltins, colorSys := opColor != p.Text, builtinColor != p.Text, sysColor != p.Text
		colorProcs := procColor != p.Text
		procStyle := theme.On(p.EditorBg, procColor)
		opStyle := theme.On(p.EditorBg, opColor)
		builtinStyle := theme.On(p.EditorBg, builtinColor)
		sysStyle := theme.On(p.EditorBg, sysColor)
		line := doc.Line(idx)
		runs := make([]editor.ColorRun, 0, 8)
		st := lineStart(doc, idx)
		for i := 0; ; {
			was := st
			var t sqltext.Token
			t, st = st.next(line, i)
			if t.Kind == sqltext.KindEnd {
				return runs
			}
			i = t.End
			switch t.Kind {
			case sqltext.KindComment:
				runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: cmtStyle})
			case sqltext.KindString:
				runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: strStyle})
			case sqltext.KindNumber:
				runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: numStyle})
			case sqltext.KindPunct:
				if colorSys && was.sysPart == 1 {
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: 1, Style: sysStyle})
				} else if colorOps {
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: opStyle})
				}
			case sqltext.KindWord:
				word := line[t.Start:t.End]
				switch {
				case colorProcs && foldedIn(word, systemProcs):
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: procStyle})
				case colorSys && was.sysPart == 2:
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: sysStyle})
				case colorSys && st.sysPart == 1:
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: sysStyle})
				case was.afterDBCC && colorBuiltins && foldedIn(word, dbccCommands):
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: builtinStyle})
				case p.EditorOperatorWordsAsOperators && foldedIn(word, sqlOperatorWords):
					if colorOps {
						runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: opStyle})
					}
				case foldedIn(word, sqlSystemFunctions):
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: fnStyle})
				case isSQLKeyword(word):
					runs = append(runs, editor.ColorRun{Start: t.Start, Len: t.End - t.Start, Style: kwStyle})
				}
			}
		}
	}
}

// lineStatesKey owns the Document's T-SQL line-state cache (editor.LineStateAt).
type lineStatesKey struct{}

// LineState returns the T-SQL lexer state line row of doc begins in — inside a
// string, comment or quoted identifier carried over from the lines above, or
// sqltext.ModeNormal — as Highlighter colours it. A line-oriented rewrite of
// SQL checks it before treating the line as code. It reads the cache
// Highlighter fills, so after a Draw it costs nothing, and an edit costs only
// the lines whose state changed.
func LineState(doc *editor.Document, row int) sqltext.State {
	return lineStart(doc, row).lex
}

// scanState is what Highlighter carries from one token to the next, over line
// breaks too: the lexer's state, and the two words whose colour depends on
// what stands before them.
type scanState struct {
	lex sqltext.State
	// afterDBCC: the next word is a DBCC command name.
	afterDBCC bool
	// sysPart walks "sys" "." "objects": 1 after a system schema directly
	// followed by '.', 2 after that dot.
	sysPart uint8
}

// lineStart is the state line row of doc begins in, from the Document's cache.
func lineStart(doc *editor.Document, row int) scanState {
	return editor.LineStateAt(doc, lineStatesKey{}, row, scanState{}, func(line []rune, st scanState) scanState {
		for i := 0; ; {
			var t sqltext.Token
			t, st = st.next(line, i)
			if t.Kind == sqltext.KindEnd {
				st.lex = st.lex.NextLine()
				return st
			}
			i = t.End
		}
	})
}

// next lexes the token of line at or after i, and the state after it.
func (s scanState) next(line []rune, i int) (sqltext.Token, scanState) {
	t, lex := sqltext.Next(line, i, len(line), s.lex)
	after := scanState{lex: lex}
	switch t.Kind {
	case sqltext.KindEnd:
		after.afterDBCC, after.sysPart = s.afterDBCC, s.sysPart
	case sqltext.KindComment:
		after.afterDBCC = s.afterDBCC
	case sqltext.KindPunct:
		if s.sysPart == 1 {
			after.sysPart = 2 // the '.' seen after the schema
		}
	case sqltext.KindWord:
		word := line[t.Start:t.End]
		switch {
		case s.sysPart == 2: // an object's name, whatever it spells
		case t.End < len(line) && line[t.End] == '.' && foldedIn(word, systemSchemas):
			after.sysPart = 1
		default:
			after.afterDBCC = isDBCC(word)
		}
	}
	return t, after
}

// maxSQLKeywordLen bounds isSQLKeyword's stack buffer, so it must be a
// constant. TestSQLKeywordsFitTheFoldBuffer fails if a keyword outgrows it.
const maxSQLKeywordLen = 40

// isSQLKeyword reports whether word is in sqlKeywords, ignoring case, without
// allocating: it runs per word per visible line on every Draw.
func isSQLKeyword(word []rune) bool {
	return foldedIn(word, sqlKeywords)
}

// foldedIn reports whether word is in set, whose keys are upper case, ignoring
// case and without allocating. The word is ASCII-uppercased into a stack array,
// and Go compiles a map index on string(byteSlice) without copying. A word
// longer than any keyword, or with a non-ASCII rune, cannot be one.
func foldedIn(word []rune, set map[string]bool) bool {
	if len(word) > maxSQLKeywordLen {
		return false
	}
	var scratch [maxSQLKeywordLen]byte
	for i, c := range word {
		if c >= utf8.RuneSelf {
			return false
		}
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		scratch[i] = byte(c)
	}
	return set[string(scratch[:len(word)])]
}

// isDBCC reports whether word is DBCC, in any case: the word after it is a
// DBCC command name (dbccCommands).
func isDBCC(word []rune) bool {
	if len(word) != 4 {
		return false
	}
	for i, c := range word {
		if c|0x20 != rune("dbcc"[i]) {
			return false
		}
	}
	return true
}

// orColor is c, or fallback when the palette leaves c unset.
func orColor(c, fallback tcell.Color) tcell.Color {
	if c == tcell.ColorDefault {
		return fallback
	}
	return c
}
