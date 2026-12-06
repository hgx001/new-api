\echo == channels 列 ==
SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name='channels';
\echo == ch1 映射 ==
SELECT id, name, models, model_mapping FROM channels WHERE id IN (1,26);
\echo == M3 / M3.1 登记 ==
SELECT model_name, status, tags, endpoints, updated_time, left(coalesce(description,''),160) AS descr FROM models WHERE model_name IN ('MiniMax-M3','MiniMax-M3.1');
