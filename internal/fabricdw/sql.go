package fabricdw

// Bounds are UTC strings converted explicitly to datetime2(6), rather than
// relying on the driver's default time.Time -> datetimeoffset representation.
const fabricBoundsSQL = `
DECLARE @FromUtc datetime2(6) = CAST(@from_bound AS datetime2(6));
DECLARE @ToUtc datetime2(6) = CAST(@to_bound AS datetime2(6));
DECLARE @IntervalMinutes int = CAST(@interval_bound AS int);
`

const fabricCapacitySQL = `
SELECT TOP (1) current_workspace_capacity
FROM queryinsights.sql_pool_insights
ORDER BY [timestamp] DESC;
`

const fabricPoolSQL = fabricBoundsSQL + `
;WITH observations AS (
 SELECT DISTINCT sql_pool_name, [timestamp], max_resource_percentage,
        is_optimized_for_reads, current_workspace_capacity,
        is_pool_under_pressure, vnodes_used, max_vnodes_available, includes_cache_vnodes
 FROM queryinsights.sql_pool_insights
 WHERE [timestamp] >= @FromUtc AND [timestamp] < @ToUtc
), bucketed AS (
 SELECT *, DATE_BUCKET(MINUTE, @IntervalMinutes, [timestamp], @FromUtc) AS bucket_start,
        CASE WHEN vnodes_used >= 0 AND max_vnodes_available > 0 THEN 1 ELSE 0 END AS valid_sample
 FROM observations
), totals AS (
 SELECT NULLIF(sql_pool_name, '') AS sql_pool_name, bucket_start, COUNT_BIG(*) AS sample_count,
        SUM(CAST(valid_sample AS bigint)) AS valid_sample_count,
        SUM(CASE WHEN valid_sample = 1 THEN CAST(vnodes_used AS bigint) END) AS used_vnode_sum,
        SUM(CASE WHEN valid_sample = 1 THEN CAST(max_vnodes_available AS bigint) END) AS available_vnode_sum,
        MAX(CASE WHEN valid_sample = 1 THEN CAST(includes_cache_vnodes AS int) END) AS includes_cache_vnodes
 FROM bucketed GROUP BY NULLIF(sql_pool_name, ''), bucket_start
)
SELECT sql_pool_name, bucket_start, sample_count, valid_sample_count,
       used_vnode_sum, available_vnode_sum, includes_cache_vnodes
FROM totals ORDER BY bucket_start, sql_pool_name;
`

const fabricRequestSQL = fabricBoundsSQL + `
;WITH requests AS (
 SELECT database_name, NULLIF(sql_pool_name, '') AS sql_pool_name, start_time, end_time,
        CAST(allocated_cpu_time_ms AS float) AS allocated_cpu_ms,
        CAST(data_scanned_remote_storage_mb AS float) AS remote_mb,
        CAST(data_scanned_disk_mb AS float) AS disk_mb,
        CAST(data_scanned_memory_mb AS float) AS memory_mb
 FROM queryinsights.exec_requests_history
 WHERE end_time >= @FromUtc
   AND (end_time < @ToUtc OR start_time < @ToUtc)
   AND database_name = @database_bound
), completed AS (
 SELECT *, DATE_BUCKET(MINUTE, @IntervalMinutes, end_time, @FromUtc) AS bucket_start
 FROM requests
 WHERE end_time < @ToUtc
), overlapping_requests AS (
 SELECT *, DATE_BUCKET(MINUTE, @IntervalMinutes,
              CASE WHEN start_time < @FromUtc THEN @FromUtc ELSE start_time END, @FromUtc) AS first_bucket,
        CASE WHEN end_time > @ToUtc THEN @ToUtc ELSE end_time END AS clipped_end,
        CASE WHEN remote_mb >= 0 AND disk_mb >= 0 AND memory_mb >= 0 THEN 1 ELSE 0 END AS valid_cache_sample
 FROM requests
 WHERE end_time > start_time
   AND end_time > @FromUtc AND start_time < @ToUtc
), slices AS (
 SELECT r.database_name, r.sql_pool_name, b.bucket_start,
        CASE WHEN r.allocated_cpu_ms >= 0 THEN r.allocated_cpu_ms * p.share END AS allocated_cpu_time_ms,
        CASE WHEN r.remote_mb >= 0 THEN r.remote_mb * p.share END AS remote_read_mb,
        CASE WHEN r.disk_mb >= 0 THEN r.disk_mb * p.share END AS disk_read_mb,
        CASE WHEN r.memory_mb >= 0 THEN r.memory_mb * p.share END AS memory_read_mb,
        CASE WHEN r.valid_cache_sample = 1 THEN r.memory_mb * p.share END AS cache_memory_mb,
        CASE WHEN r.valid_cache_sample = 1 THEN (r.remote_mb + r.disk_mb + r.memory_mb) * p.share END AS cache_total_mb
 FROM overlapping_requests AS r
 CROSS APPLY GENERATE_SERIES(0, DATEDIFF(MINUTE, r.first_bucket, r.clipped_end) / @IntervalMinutes, 1) AS bucket_steps
 CROSS APPLY (
   SELECT DATEADD(MINUTE, bucket_steps.value * @IntervalMinutes, r.first_bucket) AS bucket_start
 ) AS b
 CROSS APPLY (
   SELECT CAST(DATEDIFF_BIG(MICROSECOND,
            CASE WHEN r.start_time > b.bucket_start THEN r.start_time ELSE b.bucket_start END,
            CASE WHEN r.end_time < DATEADD(MINUTE, @IntervalMinutes, b.bucket_start)
                 THEN r.end_time ELSE DATEADD(MINUTE, @IntervalMinutes, b.bucket_start) END) AS float)
          / NULLIF(CAST(DATEDIFF_BIG(MICROSECOND, r.start_time, r.end_time) AS float), 0) AS share
 ) AS p
 WHERE b.bucket_start < r.clipped_end
), contributions AS (
 SELECT database_name, sql_pool_name, bucket_start, COUNT_BIG(*) AS request_count,
        CAST(0 AS bigint) AS remote_sample_count,
        CAST(0 AS bigint) AS disk_sample_count,
        CAST(0 AS bigint) AS memory_sample_count,
        CAST(0 AS bigint) AS cpu_sample_count,
        CAST(0 AS bigint) AS cache_sample_count,
        CAST(NULL AS float) AS allocated_cpu_time_ms,
        CAST(NULL AS float) AS remote_read_mb,
        CAST(NULL AS float) AS disk_read_mb,
        CAST(NULL AS float) AS memory_read_mb,
        CAST(NULL AS float) AS cache_memory_mb,
        CAST(NULL AS float) AS cache_total_mb
 FROM completed GROUP BY database_name, sql_pool_name, bucket_start
 UNION ALL
 SELECT database_name, sql_pool_name, bucket_start, 0,
        COUNT_BIG(remote_read_mb), COUNT_BIG(disk_read_mb), COUNT_BIG(memory_read_mb),
        COUNT_BIG(allocated_cpu_time_ms), COUNT_BIG(cache_total_mb), SUM(allocated_cpu_time_ms),
        SUM(remote_read_mb), SUM(disk_read_mb), SUM(memory_read_mb), SUM(cache_memory_mb), SUM(cache_total_mb)
 FROM slices GROUP BY database_name, sql_pool_name, bucket_start
)
SELECT database_name, sql_pool_name, bucket_start, SUM(request_count) AS request_count,
       SUM(remote_sample_count) AS remote_sample_count, SUM(disk_sample_count) AS disk_sample_count,
       SUM(memory_sample_count) AS memory_sample_count, SUM(cpu_sample_count) AS cpu_sample_count,
       SUM(cache_sample_count) AS cache_sample_count, SUM(allocated_cpu_time_ms) AS allocated_cpu_time_ms,
       SUM(remote_read_mb) AS remote_read_mb, SUM(disk_read_mb) AS disk_read_mb,
       SUM(memory_read_mb) AS memory_read_mb, SUM(cache_memory_mb) AS cache_memory_mb, SUM(cache_total_mb) AS cache_total_mb
FROM contributions GROUP BY database_name, sql_pool_name, bucket_start
ORDER BY bucket_start, database_name, sql_pool_name;
`
