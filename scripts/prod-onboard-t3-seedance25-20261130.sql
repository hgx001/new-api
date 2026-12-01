-- =============================================================================
-- 重新上架 T3-seedance-2.5（MegaAI，type=64；2026-11-30）
--
-- 授权：用户「你上线这个模型」+ 定价口径「上游 +¥1」→ 对外 **720p ¥4.8/次**。
--
-- 上游现口径（newapi.megabyai.cc 的 /api/pricing，2026-11-30 实查）：
--   「30图10视频10音频，720p，4-30秒，不卡脸，支持 16:9/9:16/1:1」
--   resolution_prices = {720p: 3.8}，unit=call → **只有 720p 一档、按次**
--   ⚠️ 与 2026-11-23 首次上架时不同：那次是 480p ¥3 / 720p ¥4 两档，480p 已取消。
--
-- 台面四处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels.models（11-24 下架脚本把它摘掉了）
--   2. abilities（11-24 是 DELETE，不是 disable → 必须 INSERT 回来）
--   3. models 卡片（status=0 + 描述还是旧的「480p/720p ¥4/¥5」）
--   4. options.ModelPrice（11-24 把键删了；缺键 = 按次计费静默走 ¥0）
--
-- ⚠️ 先发版、再跑本脚本：旧代码（v-11-24 那版）只认 480p/720p 两档，
--    客户不传分辨率会下发 480p（上游已取消）→ 直接失败；传 720p 会乘 1.25
--    倍率（¥4.8 × 1.25 = ¥6，多收 25%）。
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ 本次不做真实生成测试（用户 2026-11-30 口径「上架后不需要测试了」）。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份（回滚依赖）----------
CREATE TABLE IF NOT EXISTS bak_20261130_t3_channels AS
  SELECT id, name, models FROM channels WHERE name = 'MegaAI';
CREATE TABLE IF NOT EXISTS bak_20261130_t3_abilities AS
  SELECT * FROM abilities WHERE model = 'T3-seedance-2.5';
CREATE TABLE IF NOT EXISTS bak_20261130_t3_models AS
  SELECT * FROM models WHERE model_name = 'T3-seedance-2.5';
CREATE TABLE IF NOT EXISTS bak_20261130_t3_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 1. 渠道 models：追加 T3（保序、幂等，不覆盖 m5 两档）----------
WITH ch AS (
  SELECT id, COALESCE(models, '') AS models FROM channels WHERE name = 'MegaAI' AND type = 64
),
parts AS (
  SELECT ch.id, btrim(part.value) AS m, part.ord
    FROM ch
    CROSS JOIN LATERAL unnest(string_to_array(ch.models, ',')) WITH ORDINALITY AS part(value, ord)
),
kept AS (
  SELECT ch.id,
         string_agg(parts.m, ',' ORDER BY parts.ord)
           FILTER (WHERE parts.m <> '' AND parts.m <> 'T3-seedance-2.5') AS joined
    FROM ch
    LEFT JOIN parts ON parts.id = ch.id
   GROUP BY ch.id
),
want AS (
  SELECT id,
         CASE
           WHEN COALESCE(joined, '') = '' THEN 'T3-seedance-2.5'
           ELSE joined || ',T3-seedance-2.5'
         END AS models
    FROM kept
)
UPDATE channels c
   SET models = want.models
  FROM want
 WHERE c.id = want.id
   AND c.models IS DISTINCT FROM want.models;

-- ---------- 2. abilities：补回路由行 ----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'T3-seedance-2.5', c.id, true, 0, 0, NULL
  FROM channels c
 WHERE c.name = 'MegaAI'
   AND c.type = 64
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = 'T3-seedance-2.5' AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model = 'T3-seedance-2.5'
   AND channel_id IN (SELECT id FROM channels WHERE name = 'MegaAI' AND type = 64 AND status = 1)
   AND enabled = false;

-- ---------- 3. 模型卡片：重新上架 + 描述按现口径重写 ----------
-- 描述里不得出现上游平台名/域名；只讲能力与价格。
UPDATE models
   SET description = 'Seedance 2.5 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
                     || '画面比例支持 16:9 / 9:16 / 1:1，'
                     || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
                     || '（素材须公网 http(s) 可访问），'
                     || '按次计费 ¥4.80/次。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = NULL,
       status = 1,
       sort_weight = 3,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'T3-seedance-2.5'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT 'T3-seedance-2.5',
       'Seedance 2.5 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
       || '画面比例支持 16:9 / 9:16 / 1:1，'
       || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
       || '（素材须公网 http(s) 可访问），'
       || '按次计费 ¥4.80/次。',
       NULL, 'video', (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1), NULL,
       1, 1, 0, 3,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = 'T3-seedance-2.5' AND deleted_at IS NULL
 );

-- ---------- 4. 价表：¥4.80 / 7.3 = 0.6575342465753424（按次一口价）----------
-- 没有档位差价，adaptor 不配 SizeRatios、EstimateBilling 返回 nil → 只读这一个键。
UPDATE options
   SET value = jsonb_set(value::jsonb, '{T3-seedance-2.5}',
                         to_jsonb(0.6575342465753424::double precision))::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：   SELECT id, models FROM channels WHERE name='MegaAI';
--             期望含 T3-seedance-2.5 且仍含 seedance-2.0-fast-m5,seedance-2.0-m5
-- 2) 能力行： SELECT model, channel_id, enabled FROM abilities WHERE model='T3-seedance-2.5';
--             期望 1 行（default 组、enabled=true）
-- 3) 卡片：   SELECT status, sort_weight, left(description,30) FROM models
--             WHERE model_name='T3-seedance-2.5' AND deleted_at IS NULL;
--             期望 status=1、sort_weight=3、描述写「分辨率 720p」「¥4.80/次」
-- 4) 价表：   SELECT round((value::jsonb->>'T3-seedance-2.5')::numeric * 7.3, 4)
--             FROM options WHERE key='ModelPrice';   -- 期望 4.8000
-- 5) 广场：   curl /api/pricing 里应出现 T3-seedance-2.5，model_price=0.6575342465753424
--             （isAllowedPricingModel 白名单随本次发版恢复）
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = 'seedance-2.0-fast-m5,seedance-2.0-m5' WHERE name='MegaAI';
--   DELETE FROM abilities WHERE model='T3-seedance-2.5';
--   UPDATE models SET status=0 WHERE model_name='T3-seedance-2.5';
--   UPDATE options SET value = (value::jsonb - 'T3-seedance-2.5')::text WHERE key='ModelPrice';
