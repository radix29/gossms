FROM queryinsights.sql_pool_insights
SELECT TOP (100) *
ORDER BY timestamp DESC;
