-- 2026-12-23 MegaAI 价目同步：
--   ① seedance-2.6-m3 随上游改价（720p 0.10/0.19 → 0.16/0.32，1080p 未变）
--      对外各档改成 **+¥0.05/秒**（旧 +¥0.10 作废）：
--        720p  无参考 0.21 / 带参考 0.37
--        1080p 无参考 0.45 / 带参考 0.83
--      ModelPrice 只存 720p 基准秒价 0.21 → 0.21/7.3 = 0.028767123287671233
--   ② 新接入 seedance-2.6-flash-m1（对外名保留 flash = 上游名，渠道无需 mapping）
--      上游 480p 0.09 / 720p 0.15 / 1080p 0.40，对外各档 +¥0.05：
--        480p 0.14 / 720p 0.20 / 1080p 0.45
--      ModelPrice 只存 480p 基准秒价 0.14 → 0.14/7.3 = 0.019178082191780821
--
-- 前置：**必须先发版**。旧二进制不认识 seedance-2.6-flash-m1（渠道会 404），
-- 且 m3 的 1080p/带参考倍率还按旧价算（改价会按错档收钱）。
--
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：bak_20261223_m3_* / bak_20261223_m1_*，回滚语句在文件末尾。

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261223_m3_channels;
CREATE TABLE bak_20261223_m3_channels AS
  SELECT * FROM channels WHERE id = 33;

DROP TABLE IF EXISTS bak_20261223_m3_abilities;
CREATE TABLE bak_20261223_m3_abilities AS
  SELECT * FROM abilities WHERE channel_id = 33 AND model = 'seedance-2.6-m3';

DROP TABLE IF EXISTS bak_20261223_m1_models;
CREATE TABLE bak_20261223_m1_models AS
  SELECT * FROM models WHERE model_name IN ('seedance-2.6-m3', 'seedance-2.6-flash-m1');

DROP TABLE IF EXISTS bak_20261223_m1_modelprice;
CREATE TABLE bak_20261223_m1_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ── 1. 渠道 33 模型清单：追加 seedance-2.6-flash-m1（幂等）──
UPDATE channels
SET models = CASE
    WHEN models LIKE '%seedance-2.6-flash-m1%' THEN models
    WHEN models LIKE '%seedance-2.6-m3%' THEN models || ',seedance-2.6-flash-m1'
    ELSE models || ',seedance-2.6-m3,seedance-2.6-flash-m1'
  END
WHERE id = 33;

-- ── 2. abilities：default 组 + ch33 必须有一条（否则路由查不到该模型）──
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'seedance-2.6-flash-m1', 33, true, 0, 0, ''
WHERE NOT EXISTS (
  SELECT 1 FROM abilities WHERE "group" = 'default' AND model = 'seedance-2.6-flash-m1' AND channel_id = 33
);

-- ── 3. 模型卡片 ──
-- 3.1 新模型卡片（status=1 才上广场）
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule, sort_weight)
SELECT 'seedance-2.6-flash-m1',
       'Seedance 2.6 m1 视频生成。时长 4–30 秒（整数秒），分辨率 480p / 720p / 1080p（不指定按 480p 计费），画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，最多 10 张参考图、5 段参考视频、5 段参考音频；按秒计费 ¥0.14/秒（480p）、¥0.20/秒（720p）、¥0.45/秒（1080p），带参考视频时按「生成时长 + 参考视频总时长」计费。',
       '', 'video', 6,
       '["openai-video"]', 1, 0,   -- prod 库 sync_official / name_rule 都是 bigint（0 = false / 默认）
       floor(extract(epoch from now())), floor(extract(epoch from now())), 0, 4
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'seedance-2.6-flash-m1');

-- 3.2 m3 卡片描述随新价目更新
UPDATE models
SET description = 'Seedance 2.6 m3 视频生成。时长 4–30 秒（整数秒），分辨率 720p / 1080p，画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，最多 10 张参考图、5 段参考视频、5 段参考音频；按秒计费 720p ¥0.21/秒（带参考视频 ¥0.37/秒）、1080p ¥0.45/秒（带参考视频 ¥0.83/秒），参考视频只影响单价、不叠加时长。',
    updated_time = floor(extract(epoch from now()))
WHERE model_name = 'seedance-2.6-m3';

-- ── 4. 价表：m3 基准改 0.21、新增 flash-m1 基准 0.14 ──
UPDATE options
SET value = (
  value::jsonb
  || '{"seedance-2.6-m3": 0.028767123287671233}'::jsonb
  || '{"seedance-2.6-flash-m1": 0.019178082191780821}'::jsonb
)::text
WHERE key = 'ModelPrice';

COMMIT;

-- ── 验收 ────────────────────────────────────────────────────────────────
-- 渠道：
--   SELECT models FROM channels WHERE id = 33;
-- abilities：
--   SELECT "group", model, channel_id, enabled FROM abilities
--    WHERE model IN ('seedance-2.6-m3','seedance-2.6-flash-m1') ORDER BY model;
-- 卡片：
--   SELECT model_name, status, left(description, 70) FROM models
--    WHERE model_name IN ('seedance-2.6-m3','seedance-2.6-flash-m1');
-- 价表：
--   SELECT value::jsonb -> 'seedance-2.6-m3', value::jsonb -> 'seedance-2.6-flash-m1'
--     FROM options WHERE key = 'ModelPrice';
-- 广场（等 ~1 分钟缓存）：
--   curl -s https://api.heibaidao.cn/api/pricing | jq '.data[] | select(.model_name|startswith("seedance-2.6"))'

-- ── 回滚（先回滚镜像，再跑这段数据回滚）──────────────────────────────
-- UPDATE options SET value = (
--   value::jsonb || '{"seedance-2.6-m3": 0.0273972602739726}'::jsonb
-- )::text WHERE key = 'ModelPrice';
-- DELETE FROM options WHERE key = 'ModelPrice' AND value::jsonb ? 'seedance-2.6-flash-m1';
--   （更稳的做法：从 bak_20261223_m1_modelprice 整段还原）
-- DELETE FROM models WHERE model_name = 'seedance-2.6-flash-m1';
-- DELETE FROM abilities WHERE model = 'seedance-2.6-flash-m1' AND channel_id = 33;
-- UPDATE channels SET models = replace(models, ',seedance-2.6-flash-m1', '') WHERE id = 33;
-- UPDATE models SET description = '（旧描述）' WHERE model_name = 'seedance-2.6-m3';
