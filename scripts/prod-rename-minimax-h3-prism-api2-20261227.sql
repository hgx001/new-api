-- 2026-12-27：api2（newapi_hh，hh 版独立产品线）对外模型名
--   minimax_h3_prism → minimax_h3
--
-- 上游 ComfyUI 工作流 ID 仍是 minimax_h3_prism，定价不变
-- （480P ¥0.10/秒、720P ¥0.15/秒，按秒 tiered_expr）。
-- 本文件同时迁移插件 heibaidao v1.0.8 的 source 与 source_hash ——
-- api2 插件热加载靠 SourceHash 判断变更，漏改哈希就不会重载。
--
-- 执行：sudo docker exec -i postgres psql -U root -d newapi_hh -f /tmp/...
-- 备份：_bak_20261227_rename_h3_api2_*，回滚在文件末尾。

\set ON_ERROR_STOP on

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_api2_options AS
  SELECT key, value FROM options
   WHERE key IN ('billing_setting.billing_expr', 'billing_setting.billing_mode');
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_api2_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 104;
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_api2_abilities AS
  SELECT * FROM abilities WHERE model = 'minimax_h3_prism';
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_api2_models AS
  SELECT * FROM models WHERE model_name = 'minimax_h3_prism';
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_api2_plugins AS
  SELECT id, source, source_hash, remark FROM task_plugins WHERE id = 15;

-- ── 1. 渠道 104：models 完整 token 替换 ──
UPDATE channels
   SET models = replace(models, 'minimax_h3_prism', 'minimax_h3')
 WHERE id = 104
   AND (',' || models || ',') LIKE '%,minimax_h3_prism,%';

-- ── 2. abilities：改名 + 去重 ──
UPDATE abilities SET model = 'minimax_h3' WHERE model = 'minimax_h3_prism'
  AND NOT EXISTS (SELECT 1 FROM abilities a2
                  WHERE a2.model = 'minimax_h3' AND a2.channel_id = abilities.channel_id
                    AND a2."group" = abilities."group");
DELETE FROM abilities WHERE model = 'minimax_h3_prism';

-- ── 3. 模型卡片 ──
UPDATE models SET model_name = 'minimax_h3',
                  updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'minimax_h3_prism'
   AND NOT EXISTS (SELECT 1 FROM models m2 WHERE m2.model_name = 'minimax_h3');

-- ── 4. 分层计费表达式与模式：按 JSON key 迁移 ──
UPDATE options
   SET value = ((value::jsonb - 'minimax_h3_prism')
                || jsonb_build_object('minimax_h3', value::jsonb -> 'minimax_h3_prism'))::text
 WHERE key = 'billing_setting.billing_expr'
   AND value::jsonb ? 'minimax_h3_prism'
   AND NOT (value::jsonb ? 'minimax_h3');
UPDATE options
   SET value = (value::jsonb - 'minimax_h3_prism')::text
 WHERE key = 'billing_setting.billing_expr' AND value::jsonb ? 'minimax_h3_prism';

UPDATE options
   SET value = ((value::jsonb - 'minimax_h3_prism')
                || jsonb_build_object('minimax_h3', value::jsonb -> 'minimax_h3_prism'))::text
 WHERE key = 'billing_setting.billing_mode'
   AND value::jsonb ? 'minimax_h3_prism'
   AND NOT (value::jsonb ? 'minimax_h3');
UPDATE options
   SET value = (value::jsonb - 'minimax_h3_prism')::text
 WHERE key = 'billing_setting.billing_mode' AND value::jsonb ? 'minimax_h3_prism';

-- ── 5. 插件 heibaidao v1.0.8：source 换名 + 重算 sha256 触发热加载 ──
UPDATE task_plugins
   SET source = replace(source, 'minimax_h3_prism', 'minimax_h3'),
       source_hash = encode(
         sha256(convert_to(replace(source, 'minimax_h3_prism', 'minimax_h3'), 'UTF8')), 'hex'),
       remark = replace(coalesce(remark, ''), 'minimax_h3_prism', 'minimax_h3')
 WHERE id = 15
   AND source LIKE '%minimax_h3_prism%';

COMMIT;

-- ── 验收 ────────────────────────────────────────────────────────────────
-- SELECT models FROM channels WHERE id = 104;
-- SELECT "group", model, channel_id, enabled FROM abilities WHERE model IN ('minimax_h3','minimax_h3_prism');
-- SELECT model_name, status FROM models WHERE model_name IN ('minimax_h3','minimax_h3_prism');
-- SELECT key, value::jsonb->'minimax_h3' FROM options WHERE key IN ('billing_setting.billing_expr','billing_setting.billing_mode');
-- SELECT id, version, active, source_hash, (source like '%minimax_h3_prism%') as legacy FROM task_plugins WHERE id = 15;
-- 等插件热加载 30s + 路由缓存 60s 后查 /api/pricing。

-- ── 回滚 ────────────────────────────────────────────────────────────────
-- UPDATE channels SET models = replace(models, 'minimax_h3', 'minimax_h3_prism')
--   WHERE id = 104 AND (',' || models || ',') LIKE '%,minimax_h3,%';
-- DELETE FROM abilities WHERE model = 'minimax_h3';
-- INSERT INTO abilities SELECT * FROM _bak_20261227_rename_h3_api2_abilities ON CONFLICT DO NOTHING;
-- DELETE FROM models WHERE model_name = 'minimax_h3';
-- INSERT INTO models SELECT * FROM _bak_20261227_rename_h3_api2_models ON CONFLICT DO NOTHING;
-- UPDATE options o SET value = b.value FROM _bak_20261227_rename_h3_api2_options b WHERE o.key = b.key;
-- UPDATE task_plugins p SET source = b.source, source_hash = b.source_hash, remark = b.remark
--   FROM _bak_20261227_rename_h3_api2_plugins b WHERE p.id = b.id;
