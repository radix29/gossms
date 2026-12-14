FROM queryinsights.sql_pool_insights
SELECT TOP (100)
    timestamp, sql_pool_name,
    vnodes_used, max_vnodes_available,
    CAST(100.0 * vnodes_used / NULLIF(max_vnodes_available, 0) AS decimal(5,1)) AS vnodes_utilization_pct,
    is_pool_under_pressure
WHERE timestamp >= DATEADD(day, -1, SYSUTCDATETIME())
AND vnodes_used > 0
ORDER BY timestamp DESC;
