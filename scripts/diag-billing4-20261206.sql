\echo == ch1 的模型映射与倍数 ==
SELECT id, name, models, COALESCE(model_mapping,'') AS mapping, COALESCE(model_ratio,'') AS ch_ratio FROM channels WHERE id=1;
\echo == M3 与 M3.1 的登记 ==
SELECT model_name, status, left(coalesce(description,''),200) AS descr, tags, endpoints, updated_time FROM models WHERE model_name IN ('MiniMax-M3','MiniMax-M3.1');
\echo == 用户 31 非消费类额度变动（type<>2 且 quota<>0） ==
SELECT id, created_at, type, model_name, quota, left(coalesce(content,''),80) FROM logs WHERE user_id=31 AND type<>2 AND quota<>0 ORDER BY id DESC LIMIT 10;
\echo == 用户 31 按 type 汇总 ==
SELECT type, count(*), sum(quota) FROM logs WHERE user_id=31 GROUP BY type ORDER BY type;
