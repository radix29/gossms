package fabricdw

import (
	_ "embed"
	"strings"

	"github.com/radix29/gosmo"
)

//go:embed sql/query-insights-exec-requests-history.sql
var queryInsightsExecRequestsSQL string

//go:embed sql/query-insights-exec-sessions-history.sql
var queryInsightsExecSessionsSQL string

//go:embed sql/query-insights-long-running-queries.sql
var queryInsightsLongRunningSQL string

//go:embed sql/query-insights-frequently-run-queries.sql
var queryInsightsFrequentlyRunSQL string

//go:embed sql/query-insights-sql-pool-insights.sql
var queryInsightsPoolSQL string

//go:embed sql/query-insights-external-api-call-stats.sql
var queryInsightsExternalAPISQL string

//go:embed sql/query-insights-default.sql
var queryInsightsDefaultSQL string

// QueryInsightsPreviewSQL builds a view's default preview from sql/query-insights-*.sql.
// Only the generic fallback substitutes a quoted schema and view name.
func QueryInsightsPreviewSQL(schema, name string) string {
	var query string
	switch name {
	case "exec_requests_history":
		// Zero-duration failures and cancellations are still useful diagnostics.
		query = queryInsightsExecRequestsSQL
	case "exec_sessions_history":
		query = queryInsightsExecSessionsSQL
	case "long_running_queries":
		query = queryInsightsLongRunningSQL
	case "frequently_run_queries":
		// The rounded average can be zero even when some executions took time.
		// Avoid the canceled/cancelled counter spelling that differs from the docs.
		query = queryInsightsFrequentlyRunSQL
	case "sql_pool_insights":
		query = queryInsightsPoolSQL
	case "external_api_call_stats":
		query = queryInsightsExternalAPISQL
	default:
		query = strings.ReplaceAll(queryInsightsDefaultSQL, "{{view}}", gosmo.QualifiedName(schema, name))
	}
	query = strings.ReplaceAll(query, "\r\n", "\n")
	return strings.TrimSpace(query)
}
