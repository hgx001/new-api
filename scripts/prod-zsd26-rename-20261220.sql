-- z-seedance-2.6-flash 改名 z-seedance-2.6（对外名去掉 flash；上游真实 ID 仍是 z-seedance-2.6-flash）
--
-- 2026-12-20 用户口径：模型名去掉 flash；报错、描述、日志里的 flash 一并过滤。
-- 只在老机库（api.heibaidao.cn / new-api）执行；api2 库（newapi_hh）是独立产品线、无此模型。
--
-- 改完等 60s 让 SyncChannelCache / SyncOptions 重建路由与价格缓存，再回读 /api/pricing。

BEGIN;

CREATE TABLE IF NOT EXISTS bak_20261220_zsd26_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 17;

CREATE TABLE IF NOT EXISTS bak_20261220_zsd26_abilities AS
  SELECT * FROM abilities WHERE model IN ('z-seedance-2.6-flash', 'z-seedance-2.6');

CREATE TABLE IF NOT EXISTS bak_20261220_zsd26_models AS
  SELECT * FROM models WHERE model_name IN ('z-seedance-2.6-flash', 'z-seedance-2.6');

CREATE TABLE IF NOT EXISTS bak_20261220_zsd26_options AS
  SELECT key, value FROM options
  WHERE key IN ('ModelPrice', 'ModelRatio', 'CompletionRatio', 'CacheRatio', 'YouzanWan3Pricing');

-- 1) 渠道 17：models 列表换公开名；model_mapping 配「公开名 → 上游真名」。
UPDATE channels
SET models = replace(models, 'z-seedance-2.6-flash', 'z-seedance-2.6'),
    model_mapping = '{"z-seedance-2.6":"z-seedance-2.6-flash"}'
WHERE id = 17;

-- 2) 能力行：公开名替换（渠道 17 / default 组）。
UPDATE abilities
SET model = 'z-seedance-2.6'
WHERE model = 'z-seedance-2.6-flash';

-- 3) 广场模型行：改名 + 描述去掉 Flash。
UPDATE models
SET model_name = 'z-seedance-2.6',
    description = replace(description, 'Seedance 2.6 Flash', 'Seedance 2.6')
WHERE model_name = 'z-seedance-2.6-flash';

-- 4) 价格 options：ModelPrice 里的键改名（其它表若也出现同键一并改名）。
UPDATE options
SET value = ((value::jsonb - 'z-seedance-2.6-flash')
             || jsonb_build_object('z-seedance-2.6', value::jsonb -> 'z-seedance-2.6-flash'))::text
WHERE key IN ('ModelPrice', 'ModelRatio', 'CompletionRatio', 'CacheRatio')
  AND value::jsonb ? 'z-seedance-2.6-flash';

COMMIT;
