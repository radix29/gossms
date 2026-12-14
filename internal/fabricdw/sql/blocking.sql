FROM sys.dm_exec_sessions AS s
    LEFT JOIN sys.dm_exec_requests AS r ON r.session_id = s.session_id
        OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) AS txt
SELECT s.session_id,
       COALESCE(NULLIF(r.blocking_session_id, s.session_id), 0),
       s.status, s.open_transaction_count, ISNULL(s.host_name, N''),
       ISNULL(r.command, N''), ISNULL(r.wait_type, N''),
       ISNULL(r.wait_time, 0), ISNULL(r.wait_resource, N''),
       ISNULL(txt.text, N'')
WHERE s.is_user_process = 1 AND s.session_id <> @@SPID
AND s.database_id = DB_ID();
