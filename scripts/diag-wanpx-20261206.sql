\echo == wan3.0-video-px 各台登记 ==
SELECT row_to_json(m) FROM models m WHERE model_name='wan3.0-video-px';
\echo == abilities ==
SELECT a.channel_id, c.name, c.type, c.status, a."group", a.enabled, c.priority, c.weight
FROM abilities a JOIN channels c ON c.id=a.channel_id WHERE a.model='wan3.0-video-px';
\echo == 渠道定义（mapping/override/setting） ==
SELECT id, name, type, status, base_url, models, COALESCE(model_mapping,'') AS mapping,
       COALESCE(param_override,'') AS param_override, COALESCE(setting,'') AS setting
FROM channels WHERE id IN (SELECT channel_id FROM abilities WHERE model='wan3.0-video-px');
\echo == 价格现状 ==
SELECT key, value::json->>'wan3.0-video-px' AS px_price, value::json->>'aliyun:wan-3.0' AS aliyun_wan FROM options WHERE key IN ('ModelPrice','ModelRatio');
SELECT value::json->>'wan3.0-video-px' AS px_ratio FROM options WHERE key='ModelRatio';
\echo == wan 系模型登记对照 ==
SELECT model_name, status, left(coalesce(description,''),150) AS descr, tags, endpoints FROM models WHERE model_name ILIKE '%wan%' ORDER BY model_name;
