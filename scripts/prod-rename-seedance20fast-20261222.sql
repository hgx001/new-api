-- seedance-2-0-fast → seedance-2.0fast（改名 + 收窄口径 + 改价）
-- 2026-12-22 用户口径：
--   · 公开名改为 seedance-2.0fast，旧名 seedance-2-0-fast **立即停用**；
--   · 描述：支持 4–15 秒；
--   · 价格：480p ¥0.11/秒、720p ¥0.18/秒（ModelPrice 只存 480p 基准，
--     720p 倍率 = 0.18/0.11 在 manwu adaptor 的 doubaoFast720PRatio）；
--   · 执行链路：豆包官网 Fast 优先，提交失败兜底一次 seedance-2.0-fast-m1（同价）。
--
-- 前置：**必须先发版**（旧二进制不认识新模型名、也不会按 480p/720p 分档计费，
-- 旧二进制还会把 1080p / 16–30 秒照收下来）。
--
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：bak_20261222_fast_* 三张表，回滚语句在本文件末尾。

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261222_fast_channels;
CREATE TABLE bak_20261222_fast_channels AS
  SELECT id, models FROM channels WHERE models LIKE '%seedance-2-0-fast%';

DROP TABLE IF EXISTS bak_20261222_fast_abilities;
CREATE TABLE bak_20261222_fast_abilities AS
  SELECT * FROM abilities WHERE model IN ('seedance-2-0-fast', 'seedance-2.0fast');

DROP TABLE IF EXISTS bak_20261222_fast_models;
CREATE TABLE bak_20261222_fast_models AS
  SELECT * FROM models WHERE model_name IN ('seedance-2-0-fast', 'seedance-2.0fast');

DROP TABLE IF EXISTS bak_20261222_fast_modelprice;
CREATE TABLE bak_20261222_fast_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ── 1. 渠道模型清单：逐 token 替换（不做子串替换，避免误伤别的模型名）──
--    ch20 漫屋 ArcReel 的 models 是逗号分隔清单，直接整串 replace 会命不中边界，
--    这里按元素拆开替换再拼回，保证只换这一个名字。
UPDATE channels
SET models = (
  SELECT string_agg(
           CASE WHEN trim(token) = 'seedance-2-0-fast' THEN 'seedance-2.0fast'
                ELSE trim(token) END,
           ',' ORDER BY ord)
  FROM unnest(string_to_array(channels.models, ',')) WITH ORDINALITY AS t(token, ord)
)
WHERE models LIKE '%seedance-2-0-fast%';

-- ── 2. 路由表 abilities：删旧行、插新行（group/model/channel 三元组必须齐全）──
--    店铺只在 default 组卖它（广场 groups=["default"]），直接写 default，
--    不从别的模型复制 group —— 抄错组会让模型在客户的分组里消失。
DELETE FROM abilities WHERE model = 'seedance-2-0-fast';

INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'seedance-2.0fast', 20, true, 0, 1, ''
WHERE NOT EXISTS (
  SELECT 1 FROM abilities
   WHERE "group" = 'default' AND model = 'seedance-2.0fast' AND channel_id = 20
);

-- ── 3. 模型卡片：改名 + 新描述（保持 id / vendor / tags / status 不变）──
UPDATE models
SET model_name = 'seedance-2.0fast',
    description = 'Seedance 2.0 视频生成（快速档）。时长 4–15 秒（整数秒），分辨率 480p / 720p，画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9（不指定则跟随上游默认），最多 9 张参考图（仅图片素材），按秒计费 ¥0.11/秒（480p）、¥0.18/秒（720p）；豆包官网链路优先，提交失败自动再试一次备用链路，账单不变。',
    updated_time = floor(extract(epoch from now()))
WHERE model_name = 'seedance-2-0-fast';

-- ── 4. 价表：删旧 key、写新 key（480p 基准秒价 0.11/7.3 ≈ 0.01506849）──
UPDATE options
SET value = (
  (value::jsonb - 'seedance-2-0-fast')
  || '{"seedance-2.0fast": 0.015068493150684932}'::jsonb
)::text
WHERE key = 'ModelPrice';

COMMIT;

-- ── 验收（全部应为期望值）──────────────────────────────────────────────
-- 渠道 20 的 models 里应有 seedance-2.0fast、且**没有** seedance-2-0-fast：
--   SELECT models FROM channels WHERE id = 20;
-- 路由表两行（default 组）：
--   SELECT "group", model, channel_id, enabled FROM abilities
--    WHERE model IN ('seedance-2.0fast');
-- 卡片：
--   SELECT id, model_name, status, left(description, 40) FROM models
--    WHERE model_name = 'seedance-2.0fast';
-- 价表：
--   SELECT value::jsonb -> 'seedance-2.0fast' AS new_price,
--          value::jsonb -> 'seedance-2-0-fast' AS old_price
--     FROM options WHERE key = 'ModelPrice';
-- 广场：
--   curl -s https://api.heibaidao.cn/api/pricing | jq '.data[] | select(.model_name|test("seedance-2"))'

-- ── 回滚（先回滚代码/镜像，再跑这段数据回滚）──────────────────────────
-- UPDATE channels SET models = (
--   SELECT string_agg(
--            CASE WHEN trim(token) = 'seedance-2.0fast' THEN 'seedance-2-0-fast'
--                 ELSE trim(token) END,
--            ',' ORDER BY ord)
--   FROM unnest(string_to_array(channels.models, ',')) WITH ORDINALITY AS t(token, ord)
-- ) WHERE models LIKE '%seedance-2.0fast%';
-- DELETE FROM abilities WHERE model = 'seedance-2.0fast';
-- INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
--   SELECT 'default', 'seedance-2-0-fast', 20, true, 0, 1, ''
--   WHERE NOT EXISTS (
--     SELECT 1 FROM abilities
--      WHERE "group" = 'default' AND model = 'seedance-2-0-fast' AND channel_id = 20
--   );
-- UPDATE models SET model_name = 'seedance-2-0-fast',
--   description = 'Seedance 2.0 Fast 文/图生视频。4–30 秒逐秒可选，¥0.10/秒；7 档比例（含 auto），≤10 张参考图'
--   WHERE model_name = 'seedance-2.0fast';
-- UPDATE options SET value = (
--   (value::jsonb - 'seedance-2.0fast') || '{"seedance-2-0-fast": 0.0136986301369863}'::jsonb
-- )::text WHERE key = 'ModelPrice';
