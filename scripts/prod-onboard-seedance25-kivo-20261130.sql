-- =============================================================================
-- 上架 seedance-2.5-kivo（有赞 Wan3，type=63；2026-11-30）
--
-- 授权：用户「有赞的这个模型也对接进来」+「按照 30 图 10 视频 10 音频开放」
--       + 定价「每档 +¥0.05/秒」→ 对外 480P ¥0.25 / 720P ¥0.40 / 1080P ¥1.05。
--
-- 上游实况（api.youzan666.vip 的 /api/pricing，2026-11-30 实查）：
--   卡片名「SD2.5特价渠道」，tiered_expr **按秒 + 分辨率档**，
--   参考视频 none/present 同价：480p 0.20 / 720p 0.35 / 1080p 1.00（4k 1.80）。
--
-- 台面四处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels 17 的 models；
--   2. abilities（裸改 channels.models 不会自动生成能力行）；
--   3. models 卡片（描述 / 标签 / 供应商 / 状态 / 置顶权重）；
--   4. options.ModelPrice（720P 基准秒单价，USD 等值 = 元/7.3）。
--
-- ⚠️ 先发版、再跑本脚本：旧代码不认识这个模型名（upstreamModelFor 直接报
--    unsupported），先改库会让客户调 503。
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ 不做真实生成测试（用户 2026-11-30 口径「上架后不需要测试了」）。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份 ----------
CREATE TABLE IF NOT EXISTS bak_20261130_kivo_channels AS
  SELECT id, name, models FROM channels WHERE type = 63;
CREATE TABLE IF NOT EXISTS bak_20261130_kivo_abilities AS
  SELECT * FROM abilities WHERE model = 'seedance-2.5-kivo';
CREATE TABLE IF NOT EXISTS bak_20261130_kivo_models AS
  SELECT * FROM models WHERE model_name = 'seedance-2.5-kivo';
CREATE TABLE IF NOT EXISTS bak_20261130_kivo_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 1. 渠道 models：追加 kivo（保序、幂等，不覆盖其它在售模型）----------
-- ⚠️ 从 channels LEFT JOIN parts 出发：先过滤再 GROUP BY 会得到零个分组，
--    CTE 直接没行，UPDATE 静默改 0 行（2026-11-24 踩过）。
WITH ch AS (
  SELECT id, COALESCE(models, '') AS models FROM channels WHERE type = 63
),
parts AS (
  SELECT ch.id, btrim(part.value) AS m, part.ord
    FROM ch
    CROSS JOIN LATERAL unnest(string_to_array(ch.models, ',')) WITH ORDINALITY AS part(value, ord)
),
kept AS (
  SELECT ch.id,
         string_agg(parts.m, ',' ORDER BY parts.ord)
           FILTER (WHERE parts.m <> '' AND parts.m <> 'seedance-2.5-kivo') AS joined
    FROM ch
    LEFT JOIN parts ON parts.id = ch.id
   GROUP BY ch.id
),
want AS (
  SELECT id,
         CASE
           WHEN COALESCE(joined, '') = '' THEN 'seedance-2.5-kivo'
           ELSE joined || ',seedance-2.5-kivo'
         END AS models
    FROM kept
)
UPDATE channels c
   SET models = want.models
  FROM want
 WHERE c.id = want.id
   AND c.models IS DISTINCT FROM want.models;

-- ---------- 2. abilities：补路由行 ----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'seedance-2.5-kivo', c.id, true, 0, 0, NULL
  FROM channels c
 WHERE c.type = 63
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = 'seedance-2.5-kivo' AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model = 'seedance-2.5-kivo'
   AND channel_id IN (SELECT id FROM channels WHERE type = 63 AND status = 1)
   AND enabled = false;

-- ---------- 3. models 卡片 ----------
-- 描述不得出现上游平台名/域名；按秒计费要写清「/秒」。
UPDATE models
   SET description = 'Seedance 2.5 视频生成。时长 4–30 秒（整数秒，不传按 5 秒），'
                     || '分辨率 480P / 720P / 1080P，画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9，'
                     || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
                     || '（素材须公网 http(s) 可访问，参考视频与参考音频各累计 ≤30 秒、且不额外计费）。'
                     || '按秒计费：480P ¥0.25/秒、720P ¥0.40/秒、1080P ¥1.05/秒。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = NULL,
       status = 1,
       sort_weight = CASE WHEN COALESCE(sort_weight, 0) < 4 THEN 4 ELSE sort_weight END,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'seedance-2.5-kivo'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT 'seedance-2.5-kivo',
       'Seedance 2.5 视频生成。时长 4–30 秒（整数秒，不传按 5 秒），'
       || '分辨率 480P / 720P / 1080P，画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9，'
       || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
       || '（素材须公网 http(s) 可访问，参考视频与参考音频各累计 ≤30 秒、且不额外计费）。'
       || '按秒计费：480P ¥0.25/秒、720P ¥0.40/秒、1080P ¥1.05/秒。',
       NULL, 'video', (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1), NULL,
       1, 1, 0, 4,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = 'seedance-2.5-kivo' AND deleted_at IS NULL
 );

-- ---------- 4. 价表：480P 基准 ¥0.25/秒 → 0.25/7.3 = 0.03424657534246575 ----------
-- 基准档取**最低价档 480P**（与 hk-wan3 同口径：标价挂最低档，倍率往上乘）
-- 720P（1.6）/ 1080P（4.2）的倍率在 adaptor 的 kivoResolutionSizeRatio
-- 与 options.YouzanWan3Pricing.ratios 里，三处必须成对改。
UPDATE options
   SET value = jsonb_set(value::jsonb, '{seedance-2.5-kivo}',
                         to_jsonb(0.03424657534246575::double precision))::text
 WHERE key = 'ModelPrice';

-- ---------- 5. YouzanWan3Pricing：把 kivo 纳入加价/钉价/倍率 ----------
-- 存在的 option 才是权威口径（一旦存在，代码里的 defaultPolicy 就不再生效），
-- 所以动态倍率必须在库里同步一份，否则「标 ¥0.25 却按 ¥0.40 乘法算」会错位。
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(
                   jsonb_set(value::jsonb,
                             '{markup,seedance-2.5-kivo}', '{"*": 0.05}'::jsonb),
                   '{fixed_prices,seedance-2.5-kivo}',
                   '{"480P": 0.25, "720P": 0.40, "1080P": 1.05}'::jsonb),
                 '{ratios,seedance-2.5-kivo}',
                 '{"480P": 1.0, "720P": 1.6, "1080P": 4.2}'::jsonb)
 WHERE key = 'YouzanWan3Pricing';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：  SELECT models FROM channels WHERE type=63;
--            期望含 seedance-2.5-kivo，且 magi-2 / hk-wan3 等一个不少
-- 2) 能力行：SELECT model, channel_id, enabled FROM abilities WHERE model='seedance-2.5-kivo';
-- 3) 卡片：  SELECT status, sort_weight, left(description,30) FROM models
--            WHERE model_name='seedance-2.5-kivo' AND deleted_at IS NULL;
-- 4) 价表：  SELECT round((value::jsonb->>'seedance-2.5-kivo')::numeric * 7.3, 4)
--            FROM options WHERE key='ModelPrice';   -- 期望 0.2500（480P 基准）
-- 5) 倍率：  SELECT value::jsonb->'ratios'->'seedance-2.5-kivo' FROM options WHERE key='YouzanWan3Pricing';
--            期望 480P 1.0 / 720P 1.6 / 1080P 4.2
-- 6) 广场：  /api/pricing 里应有 seedance-2.5-kivo，model_price=0.03424657534246575
--            （前端 isPerSecondModel 已登记 → 显示「/秒」）
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = replace(models, ',seedance-2.5-kivo', '') WHERE type=63;
--   DELETE FROM abilities WHERE model='seedance-2.5-kivo';
--   UPDATE models SET status=0 WHERE model_name='seedance-2.5-kivo';
--   UPDATE options SET value = (value::jsonb - 'seedance-2.5-kivo')::text WHERE key='ModelPrice';
--   UPDATE options SET value = value::jsonb #- '{ratios,seedance-2.5-kivo}' #- '{markup,seedance-2.5-kivo}'
--     #- '{fixed_prices,seedance-2.5-kivo}' WHERE key='YouzanWan3Pricing';
