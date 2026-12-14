FROM queryinsights.exec_requests_history
SELECT TOP (100) *
WHERE total_elapsed_time_ms > 0 OR status IN (N'Failed', N'Canceled')
ORDER BY submit_time DESC;
