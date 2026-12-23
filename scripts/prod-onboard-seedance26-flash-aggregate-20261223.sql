-- seedance-2.6-flash：聚合商品（2026-12-23 用户口径）
--   一个对客名字、两条执行链路：
--     优先（便宜） seedance-2.6-flash-m1：上游 480p 0.09 / 720p 0.15 / 1080p 0.40 元每秒
--     兜底（贵）   seedance-2.6-m3（上游真名 seedance-2.6-flash-m3）
--   失败兜底只对「确定未受理」的错误生效；480p 不兜底（m3 无 480p 档）。
--   对客定价按贵的 m3：720p 0.21（带参考 0.37）、1080p 0.45（带参考 0.83）；
--   480p 只有 m1 能跑，沿用 0.14。
--   ModelPrice 只存 480p 基准 0.14 → 0.019178082191780821。
--
-- 前置：必须**先发版**（旧二进制不认识这个商品名：渠道会 404，
-- 也不会把它映射到 m1、更不会做 480p 兜底闸）。
--
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：bak_20261223_flash_agg_*，回滚语句在文件末尾。

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261223_flash_agg_channels;
CREATE TABLE bak_20261223_flash_agg_channels AS
  SELECT * FROM channels WHERE id = 33;

DROP TABLE IF EXISTS bak_20261223_flash_agg_abilities;
CREATE TABLE bak_20261223_flash_agg_abilities AS
  SELECT * FROM abilities WHERE channel_id = 33 AND model = 'seedance-2.6-flash';

DROP TABLE IF EXISTS bak_20261223_flash_agg_models;
CREATE TABLE bak_20261223_flash_agg_models AS
  SELECT * FROM models WHERE model_name = 'seedance-2.6-flash';

DROP TABLE IF EXISTS bak_20261223_flash_agg_modelprice;
CREATE TABLE bak_20261223_flash_agg_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ── 1. 渠道 33 模型清单（幂等追加）──
-- ⚠️ 判据必须按「逗号分隔的完整 token」比对：模糊写 LIKE '%seedance-2.6-flash%'
-- 会被已经存在的 `seedance-2.6-flash-m1` 命中，导致这条语句静默什么也不做
-- （2026-12-23 首次执行就踩到，渠道清单里没加上聚合名）。
UPDATE channels
SET models = models || ',seedance-2.6-flash'
WHERE id = 33
  AND (',' || models || ',') NOT LIKE '%,seedance-2.6-flash,%';

-- ── 2. abilities：default 组 + ch33 ──
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'seedance-2.6-flash', 33, true, 0, 0, ''
WHERE NOT EXISTS (
  SELECT 1 FROM abilities WHERE "group" = 'default' AND model = 'seedance-2.6-flash' AND channel_id = 33
);

-- ── 3. 模型卡片 ──
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule, sort_weight)
SELECT 'seedance-2.6-flash',
       'Seedance 2.6 Flash 视频生成。时长 4–30 秒（整数秒），分辨率 480p / 720p / 1080p（不指定按 480p 计费），画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，最多 10 张参考图、5 段参考视频、5 段参考音频；按秒计费 ¥0.14/秒（480p）、¥0.21/秒（720p）、¥0.45/秒（1080p），带参考视频时 720p ¥0.37/秒、1080p ¥0.83/秒，并按「生成时长 + 参考视频总时长」计费。系统优先使用低成本的备用线路，提交失败时自动再试一次，账单不变。',
       '', 'video', 6,
       '["openai-video"]', 1, 0,
       floor(extract(epoch from now())), floor(extract(epoch from now())), 0, 4
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'seedance-2.6-flash');

-- ── 4. 价表：480p 基准 0.14 ──
UPDATE options
SET value = (
  value::jsonb || '{"seedance-2.6-flash": 0.019178082191780821}'::jsonb
)::text
WHERE key = 'ModelPrice';

COMMIT;

-- ── 验收 ────────────────────────────────────────────────────────────────
--   SELECT models FROM channels WHERE id = 33;
--   SELECT "group", model, channel_id, enabled FROM abilities WHERE model = 'seedance-2.6-flash';
--   SELECT model_name, status, left(description, 60) FROM models WHERE model_name = 'seedance-2.6-flash';
--   SELECT value::jsonb -> 'seedance-2.6-flash' FROM options WHERE key = 'ModelPrice';
--   curl -s https://api.heibaidao.cn/api/pricing | jq '.data[] | select(.model_name=="seedance-2.6-flash")'

-- ── 回滚 ────────────────────────────────────────────────────────────────
-- DELETE FROM models WHERE model_name = 'seedance-2.6-flash';
-- DELETE FROM abilities WHERE model = 'seedance-2.6-flash' AND channel_id = 33;
-- UPDATE channels SET models = replace(models, ',seedance-2.6-flash', '') WHERE id = 33;
-- UPDATE options SET value = (
--   SELECT (value::jsonb - 'seedance-2.6-flash')::text FROM options WHERE key = 'ModelPrice'
-- ) WHERE key = 'ModelPrice';
