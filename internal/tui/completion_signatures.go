package tui

import (
	"strings"

	"github.com/radix29/gossms/internal/tui/sqlparse"
)

// builtinSignature is a builtin call's help: the skeleton a fresh call gets and
// the hover hint. It is a helper, not a grammar: one common form, with the
// version-dependent parts left to the note for the user to judge.
type builtinSignature struct {
	insert  string // the arguments after the name, | the caret; "" keeps NAME(|)
	syntax  string
	summary string
	params  []string // "name: what it is"
	note    string
}

// builtinSignatures is an index over builtinDefinitions' names, not another
// inventory (TestBuiltinSignaturesAreBuiltins).
var builtinSignatures = map[string]builtinSignature{
	"IIF": {"(|, , )", "IIF(condition, true_value, false_value)", "Returns one of two values, depending on a condition.",
		[]string{"condition: a boolean expression", "true_value: returned when the condition is true", "false_value: returned when it is false or unknown"}, ""},
	"CHOOSE": {"(|, , )", "CHOOSE(index, value_1, value_2 [, ...])", "Returns the value at a 1-based index.",
		[]string{"index: an integer, 1 picks value_1", "value_n: the candidates; NULL when index is out of range"}, ""},
	"COALESCE": {"(|, )", "COALESCE(expression, expression [, ...])", "Returns the first argument that is not NULL.",
		[]string{"expression: any number of values of compatible types"}, ""},
	"NULLIF": {"(|, )", "NULLIF(expression, expression)", "Returns NULL when both arguments are equal, otherwise the first.",
		[]string{"expression: the value returned when they differ", "expression: the value it is compared with"}, ""},
	"ISNULL": {"(|, )", "ISNULL(check_expression, replacement_value)", "Replaces NULL with a value.",
		[]string{"check_expression: the value tested for NULL", "replacement_value: returned when it is NULL, converted to its type"}, ""},
	"CAST": {"", "CAST(expression AS data_type [(length)])", "Converts a value to another data type.",
		[]string{"expression: the value to convert", "data_type: the target type"}, "TRY_CAST returns NULL instead of an error."},
	"TRY_CAST": {"", "TRY_CAST(expression AS data_type [(length)])", "Converts a value, returning NULL when it cannot.",
		[]string{"expression: the value to convert", "data_type: the target type"}, ""},
	"CONVERT": {"", "CONVERT(data_type [(length)], expression [, style])", "Converts a value to another data type.",
		[]string{"data_type: the target type", "expression: the value to convert", "style: an optional format code, e.g. 23 for yyyy-mm-dd, 126 for ISO 8601"}, "TRY_CONVERT returns NULL instead of an error."},
	"TRY_CONVERT": {"", "TRY_CONVERT(data_type [(length)], expression [, style])", "Converts a value, returning NULL when it cannot.",
		[]string{"data_type: the target type", "expression: the value to convert", "style: an optional format code"}, ""},
	"TRIM": {"(| FROM )", "TRIM([LEADING | TRAILING | BOTH] [characters FROM] string)", "Removes characters (spaces by default) from both ends of a string.",
		[]string{"characters: the characters to remove; optional", "string: the string to trim"}, "TRIM is SQL Server 2017+; LEADING, TRAILING and BOTH are SQL Server 2022+. TRIM(string) alone removes spaces."},
	"SUBSTRING": {"(|, , )", "SUBSTRING(expression, start, length)", "Returns part of a string.",
		[]string{"expression: the string", "start: the 1-based position of the first character", "length: how many characters"}, "length is optional in SQL Server 2025+."},
	"CHARINDEX": {"(|, )", "CHARINDEX(search, expression [, start])", "Returns the 1-based position of a string in another, 0 if absent.",
		[]string{"search: the string to find", "expression: the string searched", "start: where to start; optional"}, ""},
	"PATINDEX": {"(|, )", "PATINDEX('%pattern%', expression)", "Returns the 1-based position of a LIKE pattern, 0 if absent.",
		[]string{"pattern: a LIKE pattern, usually between % wildcards", "expression: the string searched"}, ""},
	"REPLACE": {"(|, , )", "REPLACE(string, pattern, replacement)", "Replaces every occurrence of a string.",
		[]string{"string: the string searched", "pattern: the substring to replace", "replacement: what replaces it"}, ""},
	"STUFF": {"(|, , , )", "STUFF(string, start, length, replacement)", "Deletes characters at a position and inserts a string there.",
		[]string{"string: the original string", "start: the 1-based position", "length: how many characters to delete", "replacement: the string inserted"}, ""},
	"LEFT": {"(|, )", "LEFT(string, count)", "Returns the first characters of a string.",
		[]string{"string: the string", "count: how many characters"}, ""},
	"RIGHT": {"(|, )", "RIGHT(string, count)", "Returns the last characters of a string.",
		[]string{"string: the string", "count: how many characters"}, ""},
	"REPLICATE": {"(|, )", "REPLICATE(string, count)", "Repeats a string.",
		[]string{"string: the string", "count: how many times"}, ""},
	"TRANSLATE": {"(|, , )", "TRANSLATE(string, characters, translations)", "Replaces each character with the one at the same position in translations.",
		[]string{"string: the string", "characters: the characters to replace", "translations: their replacements, of the same length"}, "SQL Server 2017+."},
	"CONCAT": {"(|, )", "CONCAT(value, value [, ...])", "Joins values into one string; NULL counts as empty.",
		[]string{"value: any number of values"}, ""},
	"CONCAT_WS": {"(|, , )", "CONCAT_WS(separator, value, value [, ...])", "Joins values with a separator, skipping NULLs.",
		[]string{"separator: put between the values", "value: any number of values"}, "SQL Server 2017+."},
	"STRING_SPLIT": {"(|, )", "STRING_SPLIT(string, separator [, enable_ordinal])", "Splits a string into a table of rows in column value.",
		[]string{"string: the string to split", "separator: a single character", "enable_ordinal: the constant 1 adds an ordinal column; optional"}, "enable_ordinal is SQL Server 2022+."},
	"STRING_AGG": {"(|, )", "STRING_AGG(expression, separator) [WITHIN GROUP (ORDER BY ...)]", "Aggregates the group's strings into one, with a separator.",
		[]string{"expression: the values joined", "separator: put between them; a constant expression or variable, not a column"}, "SQL Server 2017+."},
	"FORMAT": {"(|, )", "FORMAT(value, format [, culture])", "Formats a value with a .NET format string.",
		[]string{"value: a number or date", "format: e.g. 'yyyy-MM-dd', 'N2', 'C'", "culture: e.g. 'en-US'; optional"}, "Slow on large sets."},
	"ROUND": {"(|, )", "ROUND(number, length [, function])", "Rounds a number to a number of decimal places.",
		[]string{"number: the value", "length: decimal places; negative rounds left of the point", "function: nonzero truncates instead; optional"}, ""},
	"DATEADD": {"(|, , )", "DATEADD(datepart, number, date)", "Adds an interval to a date.",
		[]string{"datepart: year, quarter, month, day, week, hour, minute, second, ...", "number: how many, negative to subtract", "date: the date"}, ""},
	"DATEDIFF": {"(|, , )", "DATEDIFF(datepart, startdate, enddate)", "Counts datepart boundaries crossed between two dates.",
		[]string{"datepart: year, month, day, hour, ...", "startdate: the start", "enddate: the end"}, "Overflows int for small parts over long spans: use DATEDIFF_BIG."},
	"DATEDIFF_BIG": {"(|, , )", "DATEDIFF_BIG(datepart, startdate, enddate)", "DATEDIFF returning bigint.",
		[]string{"datepart: year, month, day, hour, ...", "startdate: the start", "enddate: the end"}, ""},
	"DATEPART": {"(|, )", "DATEPART(datepart, date)", "Returns a part of a date as an integer.",
		[]string{"datepart: year, month, day, weekday, hour, ...", "date: the date"}, ""},
	"DATENAME": {"(|, )", "DATENAME(datepart, date)", "Returns a part of a date as a string, e.g. the month's name.",
		[]string{"datepart: year, month, day, weekday, ...", "date: the date"}, ""},
	"DATETRUNC": {"(|, )", "DATETRUNC(datepart, date)", "Truncates a date to the start of a datepart.",
		[]string{"datepart: year, quarter, month, week, day, hour, ...", "date: the date"}, "SQL Server 2022+."},
	"DATEFROMPARTS": {"(|, , )", "DATEFROMPARTS(year, month, day)", "Builds a date from its parts.",
		[]string{"year: an integer", "month: 1 to 12", "day: 1 to 31"}, ""},
	"EOMONTH": {"", "EOMONTH(date [, month_offset])", "Returns the last day of the month.",
		[]string{"date: the date", "month_offset: months to add first; optional"}, ""},
	"JSON_VALUE": {"(|, )", "JSON_VALUE(json, path)", "Extracts a scalar value from JSON.",
		[]string{"json: the JSON text", "path: e.g. '$.customer.name'; 'strict $...' errors when absent"}, ""},
	"JSON_QUERY": {"(|, )", "JSON_QUERY(json [, path])", "Extracts an object or array from JSON.",
		[]string{"json: the JSON text", "path: e.g. '$.items'"}, ""},
	"JSON_MODIFY": {"(|, , )", "JSON_MODIFY(json, path, new_value)", "Returns the JSON with a property updated.",
		[]string{"json: the JSON text", "path: e.g. '$.name'; 'append $.list' appends", "new_value: NULL deletes the property in lax mode"}, ""},
	"OPENJSON": {"", "OPENJSON(json [, path]) [WITH (column type 'path', ...)]", "Reads JSON as rows.",
		[]string{"json: the JSON text", "path: the array or object to read; optional"}, "Without WITH it returns key, value and type columns."},
	"ISJSON": {"", "ISJSON(expression [, json_type_constraint])", "Returns 1 when the string is valid JSON.",
		[]string{"expression: the string tested", "json_type_constraint: VALUE, ARRAY, OBJECT or SCALAR; optional"}, "json_type_constraint is SQL Server 2022+."},

	"ABS":     {"", "ABS(number)", "Returns the absolute value.", []string{"number: a numeric expression"}, ""},
	"CEILING": {"", "CEILING(number)", "Returns the smallest integer greater than or equal to the number.", []string{"number: a numeric expression"}, ""},
	"FLOOR":   {"", "FLOOR(number)", "Returns the largest integer less than or equal to the number.", []string{"number: a numeric expression"}, ""},
	"POWER": {"(|, )", "POWER(number, exponent)", "Raises a number to a power.",
		[]string{"number: the base; its type is the result's", "exponent: the power"}, ""},
	"SQRT": {"", "SQRT(number)", "Returns the square root.", []string{"number: a float expression"}, ""},
	"SIGN": {"", "SIGN(number)", "Returns -1, 0 or 1 for a negative, zero or positive number.", []string{"number: a numeric expression"}, ""},
	"RAND": {"", "RAND([seed])", "Returns a random float from 0 to 1.", []string{"seed: an integer; optional"}, "Evaluated once per query, not per row: use NEWID() or CHECKSUM(NEWID()) per row."},
	"GREATEST": {"(|, )", "GREATEST(expression, expression [, ...])", "Returns the largest of the values.",
		[]string{"expression: values of comparable types; NULLs are ignored"}, "SQL Server 2022+."},
	"LEAST": {"(|, )", "LEAST(expression, expression [, ...])", "Returns the smallest of the values.",
		[]string{"expression: values of comparable types; NULLs are ignored"}, "SQL Server 2022+."},

	"UPPER":      {"", "UPPER(string)", "Converts a string to upper case.", []string{"string: the string"}, ""},
	"LOWER":      {"", "LOWER(string)", "Converts a string to lower case.", []string{"string: the string"}, ""},
	"LEN":        {"", "LEN(string)", "Returns the number of characters, without trailing spaces.", []string{"string: the string"}, "DATALENGTH counts bytes and keeps trailing spaces."},
	"DATALENGTH": {"", "DATALENGTH(expression)", "Returns the number of bytes a value takes.", []string{"expression: any value"}, "nvarchar takes 2 bytes per character."},
	"LTRIM": {"", "LTRIM(string [, characters])", "Removes leading spaces, or the given characters.",
		[]string{"string: the string", "characters: the characters to remove; optional"}, "characters is SQL Server 2022+."},
	"RTRIM": {"", "RTRIM(string [, characters])", "Removes trailing spaces, or the given characters.",
		[]string{"string: the string", "characters: the characters to remove; optional"}, "characters is SQL Server 2022+."},
	"REVERSE": {"", "REVERSE(string)", "Returns the string reversed.", []string{"string: the string"}, ""},
	"QUOTENAME": {"", "QUOTENAME(string [, quote_char])", "Delimits a name so it is a valid identifier, e.g. [My Table].",
		[]string{"string: up to 128 characters", "quote_char: [ (default), ' or \"; optional"}, ""},

	"GETDATE":     {"", "GETDATE()", "Returns the current date and time as datetime.", nil, "SYSDATETIME() is datetime2, more precise."},
	"SYSDATETIME": {"", "SYSDATETIME()", "Returns the current date and time as datetime2(7).", nil, ""},
	"GETUTCDATE":  {"", "GETUTCDATE()", "Returns the current UTC date and time as datetime.", nil, ""},
	"YEAR":        {"", "YEAR(date)", "Returns the year as an integer.", []string{"date: the date"}, ""},
	"MONTH":       {"", "MONTH(date)", "Returns the month, 1 to 12.", []string{"date: the date"}, ""},
	"DAY":         {"", "DAY(date)", "Returns the day of the month, 1 to 31.", []string{"date: the date"}, ""},
	"ISNUMERIC": {"", "ISNUMERIC(expression)", "Returns 1 when the value converts to some numeric type.",
		[]string{"expression: the value tested"}, "Accepts '$', '.', '1e5' and more: TRY_CAST to the target type is stricter."},
	"NEWID": {"", "NEWID()", "Returns a new random uniqueidentifier.", nil, "ORDER BY NEWID() shuffles rows."},

	"COUNT": {"", "COUNT({* | [ALL | DISTINCT] expression})", "Counts rows, or non-NULL values.",
		[]string{"*: every row", "expression: counts its non-NULL values; DISTINCT counts each once"}, "Returns int; COUNT_BIG returns bigint."},
	"SUM":        {"", "SUM([ALL | DISTINCT] expression)", "Adds the group's non-NULL values.", []string{"expression: a numeric expression"}, "NULL for an empty group."},
	"AVG":        {"", "AVG([ALL | DISTINCT] expression)", "Averages the group's non-NULL values.", []string{"expression: a numeric expression"}, "An int's average is an int: AVG(x * 1.0) for decimals."},
	"MIN":        {"", "MIN(expression)", "Returns the group's smallest non-NULL value.", []string{"expression: any comparable value"}, ""},
	"MAX":        {"", "MAX(expression)", "Returns the group's largest non-NULL value.", []string{"expression: any comparable value"}, ""},
	"ROW_NUMBER": {"", "ROW_NUMBER() OVER ([PARTITION BY ...] ORDER BY ...)", "Numbers rows 1, 2, 3 … within each partition.", nil, "Ties get different numbers; RANK and DENSE_RANK share them."},
	"RANK":       {"", "RANK() OVER ([PARTITION BY ...] ORDER BY ...)", "Ranks rows; ties share a rank and leave gaps (1, 1, 3).", nil, ""},
	"DENSE_RANK": {"", "DENSE_RANK() OVER ([PARTITION BY ...] ORDER BY ...)", "Ranks rows; ties share a rank, with no gaps (1, 1, 2).", nil, ""},
	"NTILE":      {"", "NTILE(groups) OVER ([PARTITION BY ...] ORDER BY ...)", "Splits the rows into numbered groups of equal size.", []string{"groups: how many groups; a constant or variable"}, ""},
	"LAG": {"", "LAG(expression [, offset [, default]]) OVER ([PARTITION BY ...] ORDER BY ...)", "Returns a value from a previous row.",
		[]string{"expression: the value read", "offset: how many rows back, 1 by default", "default: returned when there is no such row"}, "IGNORE NULLS is SQL Server 2022+."},
	"LEAD": {"", "LEAD(expression [, offset [, default]]) OVER ([PARTITION BY ...] ORDER BY ...)", "Returns a value from a following row.",
		[]string{"expression: the value read", "offset: how many rows ahead, 1 by default", "default: returned when there is no such row"}, "IGNORE NULLS is SQL Server 2022+."},
	"FIRST_VALUE": {"", "FIRST_VALUE(expression) OVER ([PARTITION BY ...] ORDER BY ... [frame])", "Returns the value in the window frame's first row.", []string{"expression: the value read"}, ""},
	"LAST_VALUE": {"", "LAST_VALUE(expression) OVER ([PARTITION BY ...] ORDER BY ... [frame])", "Returns the value in the window frame's last row.",
		[]string{"expression: the value read"}, "The default frame ends at the current row: add ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING."},

	"OBJECT_ID": {"", "OBJECT_ID('[database.][schema.]object' [, 'type'])", "Returns an object's id, NULL if absent.",
		[]string{"object: the name", "type: e.g. 'U' table, 'V' view, 'P' procedure; optional"}, "OBJECT_ID('tempdb..#t') for a temp table."},
	"SCOPE_IDENTITY": {"", "SCOPE_IDENTITY()", "Returns the last identity value inserted in this scope.", nil, "@@IDENTITY also sees triggers' inserts."},
	"ERROR_MESSAGE":  {"", "ERROR_MESSAGE()", "Returns the error's message inside a CATCH block.", nil, "NULL outside CATCH."},
	"ERROR_NUMBER":   {"", "ERROR_NUMBER()", "Returns the error's number inside a CATCH block.", nil, "NULL outside CATCH."},

	"PERCENTILE_CONT": {"", "PERCENTILE_CONT(fraction) WITHIN GROUP (ORDER BY expression) [OVER (PARTITION BY ...)]", "Returns the interpolated value at a percentile.",
		[]string{"fraction: 0 to 1, 0.5 is the median", "expression: the sorted values"}, "Fabric Warehouse also takes it without OVER, as a group aggregate."},
	"PERCENTILE_DISC": {"", "PERCENTILE_DISC(fraction) WITHIN GROUP (ORDER BY expression) [OVER (PARTITION BY ...)]", "Returns the first actual value at or above a percentile.",
		[]string{"fraction: 0 to 1", "expression: the sorted values"}, "Fabric Warehouse also takes it without OVER, as a group aggregate."},

	// Fabric Warehouse aggregates: undocumented, described from name and shape.
	"ANY_VALUE": {"", "ANY_VALUE(expression) [OVER (...)]", "Returns some value of the group, with no guarantee which.",
		[]string{"expression: the value read"}, "Fabric Warehouse only. Saves a GROUP BY column whose value is the same in the group."},
	"PRODUCT": {"", "PRODUCT(expression) [OVER (...)]", "Multiplies the group's non-NULL values.",
		[]string{"expression: a numeric expression"}, "Fabric Warehouse only."},
	"MEDIAN": {"", "MEDIAN(expression) [OVER (PARTITION BY ...)]", "Returns the group's middle value.",
		[]string{"expression: a numeric or date expression"}, "Fabric Warehouse only. Like PERCENTILE_CONT(0.5)."},
	"QUANTILE": {"(|, )", "QUANTILE(fraction, expression) [OVER (PARTITION BY ...)]", "Returns the interpolated value at a fraction of the sorted group.",
		[]string{"fraction: 0 to 1, 0.5 is the median; a constant or variable, not a column", "expression: the values"}, "Fabric Warehouse only."},
	"APPROX_MEDIAN": {"", "APPROX_MEDIAN(expression) [OVER (PARTITION BY ...)]", "Returns an approximate median, faster on large data.",
		[]string{"expression: a numeric expression"}, "Fabric Warehouse only."},
	"APPROX_QUANTILE": {"(|, )", "APPROX_QUANTILE(fraction, expression) [OVER (PARTITION BY ...)]", "Returns an approximate quantile, faster on large data.",
		[]string{"fraction: 0 to 1; a constant or variable, not a column", "expression: the values"}, "Fabric Warehouse only."},
	"CORR": {"(|, )", "CORR(y, x) [OVER (PARTITION BY ...)]", "Returns the correlation coefficient of two series, -1 to 1.",
		[]string{"y: a numeric expression", "x: a numeric expression"}, "Fabric Warehouse only."},
	"COVAR": {"(|, )", "COVAR(y, x) [OVER (PARTITION BY ...)]", "Returns the sample covariance of two series.",
		[]string{"y: a numeric expression", "x: a numeric expression"}, "Fabric Warehouse only. COVARP is the population covariance."},
	"COVARP": {"(|, )", "COVARP(y, x) [OVER (PARTITION BY ...)]", "Returns the population covariance of two series.",
		[]string{"y: a numeric expression", "x: a numeric expression"}, "Fabric Warehouse only. COVAR is the sample covariance."},
	"KURTOSIS": {"", "KURTOSIS(expression) [OVER (PARTITION BY ...)]", "Returns the kurtosis: how heavy the distribution's tails are.",
		[]string{"expression: a numeric expression"}, "Fabric Warehouse only."},
	"SKEWNESS": {"", "SKEWNESS(expression) [OVER (PARTITION BY ...)]", "Returns the skewness: how asymmetric the distribution is; positive leans right.",
		[]string{"expression: a numeric expression"}, "Fabric Warehouse only."},
	"MIN_BY": {"(|, )", "MIN_BY(value, key) [OVER (PARTITION BY ...)]", "Returns value from the row where key is smallest.",
		[]string{"value: what is returned", "key: what is minimized"}, "Fabric Warehouse only. E.g. MIN_BY(Name, Price): the cheapest's name."},
	"MAX_BY": {"(|, )", "MAX_BY(value, key) [OVER (PARTITION BY ...)]", "Returns value from the row where key is largest.",
		[]string{"value: what is returned", "key: what is maximized"}, "Fabric Warehouse only. E.g. MAX_BY(Name, Price): the dearest's name."},

	// Fabric Warehouse AI functions; each takes an optional NULL | ERROR | DEFAULT value ON ERROR last.
	"AI_ANALYZE_SENTIMENT": {"", "AI_ANALYZE_SENTIMENT(text [NULL | ERROR | DEFAULT value ON ERROR])", "Classifies the text's sentiment: positive, negative, mixed or neutral.",
		[]string{"text: the text analyzed"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_CLASSIFY": {"(|, , )", "AI_CLASSIFY(text, label, label [, ...] [NULL | ERROR | DEFAULT value ON ERROR])", "Returns the label that fits the text best.",
		[]string{"text: the text classified", "label: the candidate categories, as strings"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_EXTRACT": {"(|, )", "AI_EXTRACT(text, label [, ...] [NULL | ERROR | DEFAULT value ON ERROR])", "Extracts the values named by the labels from the text, as JSON.",
		[]string{"text: the text read", "label: what to extract, e.g. 'name', 'city'"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_FIX_GRAMMAR": {"", "AI_FIX_GRAMMAR(text [NULL | ERROR | DEFAULT value ON ERROR])", "Returns the text with spelling and grammar corrected.",
		[]string{"text: the text corrected"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_GENERATE_RESPONSE": {"", "AI_GENERATE_RESPONSE(prompt [, text] [NULL | ERROR | DEFAULT value ON ERROR])", "Returns an AI model's answer to a prompt.",
		[]string{"prompt: the instruction", "text: the row's text the prompt is about; optional"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_SUMMARIZE": {"", "AI_SUMMARIZE(text [NULL | ERROR | DEFAULT value ON ERROR])", "Returns a summary of the text.",
		[]string{"text: the text summarized"}, "Fabric Warehouse only; calls an AI model per row."},
	"AI_TRANSLATE": {"(|, )", "AI_TRANSLATE(text, language [NULL | ERROR | DEFAULT value ON ERROR])", "Translates the text.",
		[]string{"text: the text translated", "language: de, en, fr, it, es, el, pl, sv, fi or cs"}, "Fabric Warehouse only; calls an AI model per row."},
}

// builtinArgKinds narrows the dropdown at a call's empty argument: one code
// per argument in order, the last repeated. 'n' a number (no empty string
// literal), 's' a string literal or variable, 'i' a number constant or
// variable, '_' as any expression. A typed word at 's' or 'i' gets functions
// but no columns, for a constant expression (CHAR(10), ABS(@n)). TOP's "(n)"
// is keyed too (TestBuiltinArgKindsAreBuiltins).
var builtinArgKinds = map[string]string{
	"STRING_AGG": "_s",
	"NTILE":      "i", "TOP": "i", "QUANTILE": "i_", "APPROX_QUANTILE": "i_",
	"DATEADD": "_n_", "ROUND": "_nn", "SUBSTRING": "_nn", "LEFT": "_n", "RIGHT": "_n", "REPLICATE": "_n",
	"CHARINDEX": "__n", "CHOOSE": "n_", "DATEFROMPARTS": "nnn", "STUFF": "_nn_", "EOMONTH": "_n",
	"POWER": "nn", "LAG": "_n_", "LEAD": "_n_", "CONVERT": "__n", "TRY_CONVERT": "__n",
}

// builtinArgKind is builtinArgKinds' code for the call argument buf[start:from]
// ends in, tokens the call's tokens before from; 0 past a typed value.
func builtinArgKind(name string, tokens []sqlparse.Token, buf []rune, start, from int) byte {
	kinds := builtinArgKinds[name]
	if kinds == "" {
		return 0
	}
	arg := 0
	for _, tok := range tokens {
		if tok.Kind == sqlparse.TokenComma {
			arg, start = arg+1, tok.Start+1
		}
	}
	if strings.TrimSpace(string(buf[start:from])) != "" {
		return 0
	}
	if k := kinds[min(arg, len(kinds)-1)]; k != '_' {
		return k
	}
	return 0
}

// builtinHover is the hover hint for builtin function name, "" for none.
func builtinHover(name string) string {
	sig, ok := builtinSignatures[strings.ToUpper(name)]
	if !ok {
		return ""
	}
	var b strings.Builder
	b.WriteString(sig.syntax + "\n" + sig.summary)
	for _, p := range sig.params {
		b.WriteString("\n• " + p)
	}
	if sig.note != "" {
		b.WriteString("\n" + sig.note)
	}
	return b.String()
}
