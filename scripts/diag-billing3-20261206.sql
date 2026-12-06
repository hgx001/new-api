\echo == 用户 31 累计扣费 vs 日志合计 ==
SELECT used_quota, (SELECT COALESCE(SUM(quota),0) FROM logs WHERE user_id=31 AND type=2) AS log_sum FROM users WHERE id=31;
\echo == 这几条请求是否重复（同 request_id 多行） ==
SELECT request_id, count(*) AS n, string_agg(id::text, ',') FROM logs WHERE id BETWEEN 36752 AND 36763 AND type=2 GROUP BY request_id HAVING count(*) > 1;
\echo == asr 四条的 request/upstream 号 ==
SELECT id, model_name, quota, request_id, upstream_request_id FROM logs WHERE id IN (36752,36753,36754,36755,36758,36760,36763);
\echo == M3.1 完整 other ==
SELECT other FROM logs WHERE id=36752;
\echo == M3.1 的 ModelRatio 值 ==
SELECT value::json->>'MiniMax-M3.1' AS ratio_m31, value::json->>'MiniMax-M3' AS ratio_m3 FROM options WHERE key='ModelRatio';
