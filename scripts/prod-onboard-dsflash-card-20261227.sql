-- 2026-12-27：DeepSeek-Flash（渠道 1 MiniMax-M3，type=35）上模型广场的展示卡片。
-- 前置：必须先发版到 69f7636fb（含 isAllowedPricingModel 白名单）。
-- 只补展示卡片，不改任何价格（ModelRatio=0.136986 / CompletionRatio=4 /
-- CacheRatio=0.1 均保持不变）。
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...

\set ON_ERROR_STOP on

BEGIN;

CREATE TABLE IF NOT EXISTS _bak_20261227_dsflash_models AS
  SELECT * FROM models WHERE model_name = 'DeepSeek-Flash';

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule, sort_weight)
SELECT 'DeepSeek-Flash',
       'DeepSeek-Flash 文本生成与推理模型（经 MiniMax-M3 渠道提供）。按 Token 计费：输入 ¥2/百万 Token、输出 ¥8/百万 Token、缓存命中 ¥0.2/百万 Token。',
       '', '', 8, '', 1, 0,
       EXTRACT(EPOCH FROM NOW())::bigint, EXTRACT(EPOCH FROM NOW())::bigint, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'DeepSeek-Flash');

COMMIT;

-- 验收：
-- SELECT model_name, status, vendor_id, left(description, 60) FROM models WHERE model_name='DeepSeek-Flash';
-- curl -s http://127.0.0.1:3000/api/pricing | jq '.data[]|select(.model_name=="DeepSeek-Flash")'
