-- =============================================================================
-- 上架 happywan-orbi / z-happywan-prime（有赞 Wan3，type=63；2026-12-18）
-- ⚠️ 仅老服务器 api.heibaidao.cn 执行（用户 2026-12-18「只接老服务器就行」）。
--
-- 上游 /api/pricing（2026-12-18 实查）两个新商品（tags「系列:happywan」），
-- 公开名 == 上游 ID：
--
--   happywan-orbi
--     billing_expr：output_seconds × 0.116 / 0.185 / 0.277（480p/720p/1080p）
--     时长 10–45 整秒（默认 10），分辨率默认 480P，画幅 7 档（默认 16:9）
--     参考 50 图 / 1 视频 / 10 音频（合计 61），支持首尾帧，成片始终有声
--     按**输出秒数**计费（参考视频不另计时长）
--
--   z-happywan-prime
--     billing_expr：output_seconds × 0.156 / 0.234 / 0.351（480p/720p/1080p）
--     时长 10–45 整秒（默认 10），分辨率默认 720P，画幅仅 16:9 / 9:16（默认 16:9）
--     参考 50 图 / 10 视频 / 10 音频（合计 70），不支持首尾帧
--     按**输出秒数**计费（参考视频不另计时长）
--
-- 对外售价（用户 2026-12-18 口径「上游每档 +¥0.05/秒」）：
--   happywan-orbi    480P 0.166 / 720P 0.235 / 1080P 0.327 元/秒
--   z-happywan-prime 480P 0.206 / 720P 0.284 / 1080P 0.401 元/秒
--
-- 基准档 = **480P**（最低价档 = 广场徽标，与 happywan 同口径）：
--   ModelPrice(happywan-orbi)     = 0.166/7.3
--   ModelPrice(z-happywan-prime)  = 0.206/7.3
--   720P / 1080P 由 options.YouzanWan3Pricing.ratios 表达（与 adaptor 常量成对）：
--     happywan-orbi    720P 0.235/0.166、1080P 0.327/0.166
--     z-happywan-prime 720P 0.284/0.206、1080P 0.401/0.206
--
-- 台面五处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels 的 models；2. abilities；3. models 卡片（描述/标签/状态）；
--   4. options.ModelPrice；5. options.YouzanWan3Pricing（markup/fixed_prices/ratios）。
--
-- ⚠️ **先发版、再跑本脚本**：旧代码不认识这两个名字（upstreamModelFor 直接报
--    unsupported），先改库会让客户调 503。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ 不做真实生成测试（用户口径不问真测）。契约见
--    docs/agent-guides/channel-contracts.md 的 happywan 节。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份 ----------
CREATE TABLE IF NOT EXISTS bak_20261218_hwn_channels AS
  SELECT id, name, models FROM channels WHERE type = 63;
CREATE TABLE IF NOT EXISTS bak_20261218_hwn_abilities AS
  SELECT * FROM abilities WHERE model IN ('happywan-orbi', 'z-happywan-prime');
CREATE TABLE IF NOT EXISTS bak_20261218_hwn_models AS
  SELECT * FROM models WHERE model_name IN ('happywan-orbi', 'z-happywan-prime');
CREATE TABLE IF NOT EXISTS bak_20261218_hwn_options AS
  SELECT key, value FROM options WHERE key IN ('ModelPrice', 'YouzanWan3Pricing');

-- ---------- 1. 渠道 models：追加两个模型（保序、幂等，不覆盖其它在售模型）----------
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
           FILTER (WHERE parts.m <> ''
                     AND parts.m NOT IN ('happywan-orbi', 'z-happywan-prime')) AS joined
    FROM ch
    LEFT JOIN parts ON parts.id = ch.id
   GROUP BY ch.id
),
want AS (
  SELECT id,
         CASE
           WHEN COALESCE(joined, '') = '' THEN 'happywan-orbi,z-happywan-prime'
           ELSE joined || ',happywan-orbi,z-happywan-prime'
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
SELECT 'default', want.model, c.id, true, 0, 0, NULL
  FROM channels c
  CROSS JOIN (VALUES ('happywan-orbi'), ('z-happywan-prime')) AS want(model)
 WHERE c.type = 63
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = want.model AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model IN ('happywan-orbi', 'z-happywan-prime')
   AND channel_id IN (SELECT id FROM channels WHERE type = 63 AND status = 1)
   AND enabled = false;

-- ---------- 3. models 卡片 ----------
-- 描述不得出现上游平台名/域名；按**秒**计费要写清「/秒」。
UPDATE models
   SET description = CASE model_name
         WHEN 'happywan-orbi' THEN
           'HappyWan Orbi 视频生成。时长 10–45 秒（整数秒，不传按 10 秒），'
           || '分辨率 480P / 720P / 1080P（不传按 480P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应，不传按 16:9）。'
           || '支持文生视频、首尾帧与多模态参考：最多 50 张参考图 / 1 个参考视频 / 10 段参考音频（合计不超过 61 份，素材须公网 http(s) 可访问）。'
           || '首尾帧与参考素材可同时提交，成片始终有声。'
           || '按输出秒数计费：480P ¥0.166/秒、720P ¥0.235/秒、1080P ¥0.327/秒（参考视频不另计时长）。'
         WHEN 'z-happywan-prime' THEN
           'HappyWan Prime 视频生成。时长 10–45 秒（整数秒，不传按 10 秒），'
           || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例仅支持 16:9 / 9:16（不传按 16:9）。'
           || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频（合计不超过 70 份，素材须公网 http(s) 可访问），不支持首尾帧。'
           || '按输出秒数计费：480P ¥0.206/秒、720P ¥0.284/秒、1080P ¥0.401/秒（参考视频不另计时长）。'
       END,
       icon = NULL,
       tags = 'video',
       endpoints = '[]',
       status = 1,
       sort_weight = CASE WHEN COALESCE(sort_weight, 0) < 4 THEN 4 ELSE sort_weight END,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name IN ('happywan-orbi', 'z-happywan-prime')
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT v.model_name, v.description, NULL, 'video', NULL, '[]',
       1, 1, 0, 4,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
  FROM (VALUES
    ('happywan-orbi',
     'HappyWan Orbi 视频生成。时长 10–45 秒（整数秒，不传按 10 秒），'
     || '分辨率 480P / 720P / 1080P（不传按 480P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应，不传按 16:9）。'
     || '支持文生视频、首尾帧与多模态参考：最多 50 张参考图 / 1 个参考视频 / 10 段参考音频（合计不超过 61 份，素材须公网 http(s) 可访问）。'
     || '首尾帧与参考素材可同时提交，成片始终有声。'
     || '按输出秒数计费：480P ¥0.166/秒、720P ¥0.235/秒、1080P ¥0.327/秒（参考视频不另计时长）。'),
    ('z-happywan-prime',
     'HappyWan Prime 视频生成。时长 10–45 秒（整数秒，不传按 10 秒），'
     || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例仅支持 16:9 / 9:16（不传按 16:9）。'
     || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频（合计不超过 70 份，素材须公网 http(s) 可访问），不支持首尾帧。'
     || '按输出秒数计费：480P ¥0.206/秒、720P ¥0.284/秒、1080P ¥0.401/秒（参考视频不另计时长）。')
  ) AS v(model_name, description)
 WHERE NOT EXISTS (
   SELECT 1 FROM models mo WHERE mo.model_name = v.model_name AND mo.deleted_at IS NULL
 );

-- ---------- 4. 价表：480P 基准秒单价（USD 等值 = 元/7.3）----------
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(value::jsonb, '{happywan-orbi}',
                           to_jsonb((0.166 / 7.3)::double precision)),
                 '{z-happywan-prime}',
                 to_jsonb((0.206 / 7.3)::double precision))::text
 WHERE key = 'ModelPrice';

-- ---------- 5. YouzanWan3Pricing：加价 / 钉价 / 倍率 ----------
-- 存在的 option 才是权威口径（一旦存在，代码里的 defaultPolicy 就不再生效），
-- 所以三块都必须在库里同步一份。
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(
                   jsonb_set(
                     jsonb_set(
                       jsonb_set(
                         jsonb_set(value::jsonb,
                                   '{markup,happywan-orbi}', '{"*": 0.05}'::jsonb),
                         '{markup,z-happywan-prime}', '{"*": 0.05}'::jsonb),
                       '{fixed_prices,happywan-orbi}',
                       '{"480P": 0.166, "720P": 0.235, "1080P": 0.327}'::jsonb),
                     '{fixed_prices,z-happywan-prime}',
                     '{"480P": 0.206, "720P": 0.284, "1080P": 0.401}'::jsonb),
                   '{ratios,happywan-orbi}',
                   jsonb_build_object('480P', 1.0,
                                      '720P', (0.235::double precision / 0.166::double precision),
                                      '1080P', (0.327::double precision / 0.166::double precision))),
                 '{ratios,z-happywan-prime}',
                 jsonb_build_object('480P', 1.0,
                                    '720P', (0.284::double precision / 0.206::double precision),
                                    '1080P', (0.401::double precision / 0.206::double precision)))::text
 WHERE key = 'YouzanWan3Pricing';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：  SELECT models FROM channels WHERE type = 63;
--            期望含 happywan-orbi, z-happywan-prime，且其它在售模型一个不少。
-- 2) 能力行：SELECT model, channel_id, enabled FROM abilities
--            WHERE model IN ('happywan-orbi','z-happywan-prime');
-- 3) 卡片：  SELECT model_name, status, sort_weight, left(description, 24) FROM models
--            WHERE model_name IN ('happywan-orbi','z-happywan-prime') AND deleted_at IS NULL;
-- 4) 价表：  SELECT round((value::jsonb->>'happywan-orbi')::numeric * 7.3, 4),
--                   round((value::jsonb->>'z-happywan-prime')::numeric * 7.3, 4)
--              FROM options WHERE key = 'ModelPrice';          -- 期望 0.1660 / 0.2060
-- 5) 倍率：  SELECT value::jsonb->'ratios'->'happywan-orbi',
--                   value::jsonb->'ratios'->'z-happywan-prime',
--                   value::jsonb->'fixed_prices'->'happywan-orbi',
--                   value::jsonb->'fixed_prices'->'z-happywan-prime'
--              FROM options WHERE key = 'YouzanWan3Pricing';
-- 6) 广场：  /api/pricing 里应有两个模型，model_price = 0.166/7.3、0.206/7.3。
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = replace(replace(models, ',z-happywan-prime', ''), ',happywan-orbi', '')
--    WHERE type = 63;
--   DELETE FROM abilities WHERE model IN ('happywan-orbi','z-happywan-prime');
--   UPDATE models SET status = 0 WHERE model_name IN ('happywan-orbi','z-happywan-prime');
--   UPDATE options SET value = (value::jsonb - 'happywan-orbi' - 'z-happywan-prime')::text
--    WHERE key = 'ModelPrice';
--   UPDATE options SET value = value::jsonb
--       #- '{markup,happywan-orbi}' #- '{markup,z-happywan-prime}'
--       #- '{fixed_prices,happywan-orbi}' #- '{fixed_prices,z-happywan-prime}'
--       #- '{ratios,happywan-orbi}' #- '{ratios,z-happywan-prime}'
--    WHERE key = 'YouzanWan3Pricing';
