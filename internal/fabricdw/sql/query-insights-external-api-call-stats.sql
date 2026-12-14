FROM queryinsights.external_api_call_stats api
      JOIN queryinsights.exec_requests_history q ON api.distributed_statement_id = q.distributed_statement_id
SELECT  TOP (100) 
        q.distributed_statement_id, function_name, function_type, execution_mode,
        batch_call_count, row_call_count,
        data_received_bytes, data_sent_bytes,
        external_service_wait_time_ms,
        rows_service_error, rows_text_too_long, rows_throttled,
        rows_content_filtered, rows_failed
WHERE api.external_service_wait_time_ms > 5000
AND   q.is_using_external_api = 1;