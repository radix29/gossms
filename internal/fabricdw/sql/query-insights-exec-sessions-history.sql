FROM queryinsights.exec_sessions_history
SELECT TOP (100) *
WHERE total_query_elapsed_time_ms > 0 OR status IN (N'Failed', N'Killed')
ORDER BY session_start_time DESC;
