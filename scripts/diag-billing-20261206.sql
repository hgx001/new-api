\echo == models 两行 ==
SELECT row_to_json(m) FROM models m WHERE model_name IN ('asr-1.0','MiniMax-M3.1');
\echo == options 计费项 ==
SELECT key, left(value, 600) FROM options WHERE key IN ('ModelRatio','ModelPrice','CompletionRatio','GroupRatio','QuotaPerUnit','ModelRequestRateLimitEnabled','ModelFixedPrice');
\echo == 日志明细（含 channel 与计费字段） ==
SELECT id, created_at, model_name, prompt_tokens, completion_tokens, quota, use_time, is_stream, channel_id, token_name, left(content, 120) AS content
FROM logs
WHERE type = 2 AND model_name IN ('asr-1.0','MiniMax-M3.1') AND created_at > 1796500000
ORDER BY id DESC LIMIT 8;
\echo == 该用户最近扣费前后余额 ==
SELECT id, quota, used_quota, request_count, updated_at FROM users WHERE id = 31;
