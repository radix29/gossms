FROM queryinsights.long_running_queries
SELECT TOP (100) *
WHERE median_total_elapsed_time_ms > 0 OR last_run_total_elapsed_time_ms > 0
ORDER BY median_total_elapsed_time_ms DESC;
