\echo == users 列 ==
SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name='users';
\echo == logs 列 ==
SELECT string_agg(column_name, ',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_name='logs';
\echo == 用户 31 余额 ==
SELECT id, username, quota, used_quota, request_count FROM users WHERE id = 31;
\echo == 8 条日志的额度与 other ==
SELECT id, model_name, quota, left(coalesce(other,''), 300) AS other FROM logs WHERE id BETWEEN 36752 AND 36763 ORDER BY id;
\echo == tokens 144 之外的该用户令牌 ==
SELECT id, user_id, name, remain_quota, used_quota, unlimited_quota FROM tokens WHERE user_id = 31 ORDER BY id;
\echo == channel 1/26 定义 ==
SELECT id, name, type, status, base_url, models FROM channels WHERE id IN (1,26);
