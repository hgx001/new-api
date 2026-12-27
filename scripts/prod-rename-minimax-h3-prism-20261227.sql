-- 2026-12-27：对外模型名 minimax_h3_prism → minimax_h3（**只改对外名**）
--
-- 上游 ComfyUI 工作流 ID 仍是 minimax_h3_prism（seeta.workflowPrism），
-- 不动上游、不动定价（480P ¥0.10/秒、768p ¥0.15/秒，1–15 秒、10/5/5 素材）。
-- 上游报错里的 minimax_h3_prism 由 model/upstream_redact.go 全局摘成「上游」。
--
-- 前置：**必须先发版**（旧二进制不认识 minimax_h3，改完库里会无路由/无价）。
-- 老机 api.heibaidao.cn（库 new-api）；api2 用 scripts/prod-rename-minimax-h3-prism-api2-20261227.sql。
--
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：_bak_20261227_rename_h3_*；回滚在文件末尾。

\set ON_ERROR_STOP on

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_options AS
  SELECT key, value FROM options
   WHERE key IN ('ModelPrice', 'billing_setting.billing_expr', 'billing_setting.billing_mode');
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 28;
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_abilities AS
  SELECT * FROM abilities WHERE model = 'minimax_h3_prism';
CREATE TABLE IF NOT EXISTS _bak_20261227_rename_h3_models AS
  SELECT * FROM models WHERE model_name = 'minimax_h3_prism';

-- ── 1. 渠道 28（SeetaCloud）：models 完整 token 替换 ──
UPDATE channels
   SET models = replace(models, 'minimax_h3_prism', 'minimax_h3')
 WHERE id = 28
   AND (',' || models || ',') LIKE '%,minimax_h3_prism,%';

-- ── 2. abilities：改名 + 去重（若已存在 minimax_h3 行则不重复插）──
UPDATE abilities SET model = 'minimax_h3' WHERE model = 'minimax_h3_prism'
  AND NOT EXISTS (SELECT 1 FROM abilities a2
                  WHERE a2.model = 'minimax_h3' AND a2.channel_id = abilities.channel_id
                    AND a2."group" = abilities."group");
DELETE FROM abilities WHERE model = 'minimax_h3_prism';

-- ── 3. 模型广场卡片：改名（描述/价格/能力不变）──
UPDATE models SET model_name = 'minimax_h3',
                  updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'minimax_h3_prism'
   AND NOT EXISTS (SELECT 1 FROM models m2 WHERE m2.model_name = 'minimax_h3');

-- ── 4. 价表与分层计费表达式：按 JSON key 迁移（绝不整字段覆盖）──
UPDATE options
   SET value = ((value::jsonb - 'minimax_h3_prism')
                || jsonb_build_object('minimax_h3', value::jsonb -> 'minimax_h3_prism'))::text
 WHERE key = 'ModelPrice'
   AND value::jsonb ? 'minimax_h3_prism'
   AND NOT (value::jsonb ? 'minimax_h3');

UPDATE options
   SET value = (value::jsonb - 'minimax_h3_prism')::text
 WHERE key = 'ModelPrice' AND value::jsonb ? 'minimax_h3_prism';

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

COMMIT;

-- ── 验收 ────────────────────────────────────────────────────────────────
-- SELECT models FROM channels WHERE id = 28;
-- SELECT "group", model, channel_id, enabled FROM abilities WHERE model IN ('minimax_h3','minimax_h3_prism','minimax_h3_omni');
-- SELECT model_name, status, tags, vendor_id FROM models WHERE model_name IN ('minimax_h3','minimax_h3_prism');
-- SELECT key, value::jsonb->'minimax_h3' FROM options
--  WHERE key IN ('ModelPrice','billing_setting.billing_expr','billing_setting.billing_mode');
-- 等 ~60s SyncChannelCache 后：curl -s https://api.heibaidao.cn/api/pricing | jq '.data[]|select(.model_name=="minimax_h3")'

-- ── 回滚（先回滚二进制，再跑这段）───────────────────────────────────────
-- UPDATE channels SET models = replace(models, 'minimax_h3', 'minimax_h3_prism')
--   WHERE id = 28 AND (',' || models || ',') LIKE '%,minimax_h3,%';
-- DELETE FROM abilities WHERE model = 'minimax_h3';
-- INSERT INTO abilities SELECT * FROM _bak_20261227_rename_h3_abilities
--   ON CONFLICT DO NOTHING;
-- DELETE FROM models WHERE model_name = 'minimax_h3';
-- INSERT INTO models SELECT * FROM _bak_20261227_rename_h3_models
--   ON CONFLICT DO NOTHING;
-- UPDATE options o SET value = b.value FROM _bak_20261227_rename_h3_options b
--   WHERE o.key = b.key;
