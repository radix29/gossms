FROM queryinsights.frequently_run_queries
SELECT TOP (100) *
WHERE max_run_total_elapsed_time_ms > 0 OR number_of_runs > number_of_successful_runs
ORDER BY number_of_runs DESC;
