FROM sys.dm_exec_connections AS c
    JOIN sys.dm_exec_sessions AS s ON s.session_id = c.session_id
        OUTER APPLY sys.dm_exec_sql_text(c.most_recent_sql_handle) AS txt
SELECT c.session_id, txt.text
WHERE s.is_user_process = 1 AND s.open_transaction_count > 0
ORDER BY c.last_read DESC;
