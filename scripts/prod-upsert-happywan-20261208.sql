-- =============================================================================
-- 上架 happywan / happywan-prime（有赞 Wan3，type=63；2026-12-08）
--
-- 授权：用户 2026-12-08「把名称计费改下和上游对齐，价格每一档加 0.05 元」。
--
-- ⚠️ 上游当天改过名与计费：早先是 happy-horse-2.0 / -prime 按条（per_call），
--    现在 /v1/models 与 /api/pricing 里只有 **happywan / happywan-prime**，
--    且改成 **按秒 + 分辨率档，参考视频秒数并入**：
--
--      happywan        (seconds + input_video_seconds) × 0.13 / 0.26 / 0.52
--      happywan-prime  (seconds + input_video_seconds) × 0.208 / 0.416 / 0.819
--
--    旧名（happy-horse-*）已从上游目录消失，**不要再用**。
--
-- 对外售价（每档 +¥0.05/秒）：
--      happywan        480P 0.18 / 720P 0.31 / 1080P 0.57 元/秒
--      happywan-prime  480P 0.258 / 720P 0.466 / 1080P 0.869 元/秒
--
-- 基准档 = **480P**（最低价档 = 广场徽标，与 hk-wan3 / kivo 同口径）：
--      ModelPrice(happywan)       = 0.18/7.3  = 0.024657534246575343
--      ModelPrice(happywan-prime) = 0.258/7.3 = 0.03534246575342466
--    720P / 1080P 由 options.YouzanWan3Pricing.ratios 表达（与 adaptor 常量成对）：
--      happywan       720P 0.31/0.18 ≈ 1.722222、1080P 0.57/0.18 ≈ 3.166667
--      happywan-prime 720P 0.466/0.258 ≈ 1.806202、1080P 0.869/0.258 ≈ 3.368217
--
-- 台面五处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels 的 models；2. abilities；3. models 卡片（描述/标签/状态）；
--   4. options.ModelPrice；5. options.YouzanWan3Pricing（markup/fixed_prices/ratios）。
--
-- ⚠️ **先发版、再跑本脚本**：旧代码不认识 happywan 这两个名字
--    （upstreamModelFor 直接报 unsupported），先改库会让客户调 503。
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ 不做真实生成测试（用户 2026-12-08「不真测」）。契约见
--    docs/agent-guides/channel-contracts.md 的 happywan 节（上游 docs 专节
--    在浏览器里动态生成，tags「HappyWan多模态」）。
-- ⚠️ 若库里还留着旧名 happy-horse-2.0 / happy-horse-2.0-prime 的渠道/能力/卡片
--    （本脚本之前的 WIP 从未上架，正常不存在），请一并清掉：
--    DELETE FROM abilities WHERE model LIKE 'happy-horse-%'; 等，见文末回滚区。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份 ----------
CREATE TABLE IF NOT EXISTS bak_20261208_hw_channels AS
  SELECT id, name, models FROM channels WHERE type = 63;
CREATE TABLE IF NOT EXISTS bak_20261208_hw_abilities AS
  SELECT * FROM abilities WHERE model IN ('happywan', 'happywan-prime');
CREATE TABLE IF NOT EXISTS bak_20261208_hw_models AS
  SELECT * FROM models WHERE model_name IN ('happywan', 'happywan-prime');
CREATE TABLE IF NOT EXISTS bak_20261208_hw_options AS
  SELECT key, value FROM options WHERE key IN ('ModelPrice', 'YouzanWan3Pricing');

-- ---------- 1. 渠道 models：追加两个模型（保序、幂等，不覆盖其它在售模型）----------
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
           FILTER (WHERE parts.m <> ''
                     AND parts.m NOT IN ('happywan', 'happywan-prime')) AS joined
    FROM ch
    LEFT JOIN parts ON parts.id = ch.id
   GROUP BY ch.id
),
want AS (
  SELECT id,
         CASE
           WHEN COALESCE(joined, '') = '' THEN 'happywan,happywan-prime'
           ELSE joined || ',happywan,happywan-prime'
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
  CROSS JOIN (VALUES ('happywan'), ('happywan-prime')) AS want(model)
 WHERE c.type = 63
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = want.model AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model IN ('happywan', 'happywan-prime')
   AND channel_id IN (SELECT id FROM channels WHERE type = 63 AND status = 1)
   AND enabled = false;

-- ---------- 3. models 卡片 ----------
-- 描述不得出现上游平台名/域名；按**秒**计费要写清「/秒」。
-- 不传分辨率按 720P 交付、不传时长按 15 秒交付，必须写明。
-- 参考视频**参与计费**（上游把 input_video_seconds 并入），描述里要写。
UPDATE models
   SET description = CASE model_name
         WHEN 'happywan' THEN
           'HappyWan 视频生成。时长 2–45 秒（整数秒，不传按 15 秒），'
           || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应）。'
           || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频'
           || '（合计不超过 70 份，素材须公网 http(s) 可访问，参考音频需配合图片或视频）。'
           || '不支持首尾帧。参考视频单条与合计不超过 45 秒，时长按秒并入计费。'
           || '按秒计费：480P ¥0.18/秒、720P ¥0.31/秒、1080P ¥0.57/秒。'
         WHEN 'happywan-prime' THEN
           'HappyWan Prime 视频生成。时长 2–45 秒（整数秒，不传按 15 秒），'
           || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应）。'
           || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频'
           || '（合计不超过 70 份，素材须公网 http(s) 可访问，参考音频需配合图片或视频）。'
           || '不支持首尾帧。参考视频单条与合计不超过 45 秒，时长按秒并入计费。'
           || '按秒计费：480P ¥0.258/秒、720P ¥0.466/秒、1080P ¥0.869/秒。'
       END,
       icon = NULL,
       tags = 'video',
       endpoints = '[]',
       status = 1,
       sort_weight = CASE WHEN COALESCE(sort_weight, 0) < 4 THEN 4 ELSE sort_weight END,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name IN ('happywan', 'happywan-prime')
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
    ('happywan',
     'HappyWan 视频生成。时长 2–45 秒（整数秒，不传按 15 秒），'
     || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应）。'
     || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频'
     || '（合计不超过 70 份，素材须公网 http(s) 可访问，参考音频需配合图片或视频）。'
     || '不支持首尾帧。参考视频单条与合计不超过 45 秒，时长按秒并入计费。'
     || '按秒计费：480P ¥0.18/秒、720P ¥0.31/秒、1080P ¥0.57/秒。'),
    ('happywan-prime',
     'HappyWan Prime 视频生成。时长 2–45 秒（整数秒，不传按 15 秒），'
     || '分辨率 480P / 720P / 1080P（不传按 720P 交付），画面比例支持 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9 / adaptive（自适应）。'
     || '支持文生视频与多模态参考：最多 50 张参考图 / 10 个参考视频 / 10 段参考音频'
     || '（合计不超过 70 份，素材须公网 http(s) 可访问，参考音频需配合图片或视频）。'
     || '不支持首尾帧。参考视频单条与合计不超过 45 秒，时长按秒并入计费。'
     || '按秒计费：480P ¥0.258/秒、720P ¥0.466/秒、1080P ¥0.869/秒。')
  ) AS v(model_name, description)
 WHERE NOT EXISTS (
   SELECT 1 FROM models mo WHERE mo.model_name = v.model_name AND mo.deleted_at IS NULL
 );

-- ---------- 4. 价表：480P 基准秒单价（USD 等值 = 元/7.3）----------
-- 直接写表达式 0.18/7.3、0.258/7.3（与代码里的 `/ USD2RMB` 逐位一致）。
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(value::jsonb, '{happywan}',
                           to_jsonb((0.18 / 7.3)::double precision)),
                 '{happywan-prime}',
                 to_jsonb((0.258 / 7.3)::double precision))::text
 WHERE key = 'ModelPrice';

-- ---------- 5. YouzanWan3Pricing：加价 / 钉价 / 倍率 ----------
-- 存在的 option 才是权威口径（一旦存在，代码里的 defaultPolicy 就不再生效），
-- 所以三块都必须在库里同步一份，否则「标 ¥0.18/秒 却按别的倍率乘法算」会错位。
-- ⚠️ 参考视频时长也走这个秒价（上游 billing_expr 并入 input_video_seconds）。
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(
                   jsonb_set(
                     jsonb_set(
                       jsonb_set(
                         jsonb_set(value::jsonb,
                                   '{markup,happywan}', '{"*": 0.05}'::jsonb),
                         '{markup,happywan-prime}', '{"*": 0.05}'::jsonb),
                       '{fixed_prices,happywan}',
                       '{"480P": 0.18, "720P": 0.31, "1080P": 0.57}'::jsonb),
                     '{fixed_prices,happywan-prime}',
                     '{"480P": 0.258, "720P": 0.466, "1080P": 0.869}'::jsonb),
                   '{ratios,happywan}',
                   '{"480P": 1.0, "720P": 1.722222, "1080P": 3.166667}'::jsonb),
                 '{ratios,happywan-prime}',
                 '{"480P": 1.0, "720P": 1.806202, "1080P": 3.368217}'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：  SELECT models FROM channels WHERE type = 63;
--            期望含 happywan, happywan-prime，且 magi-2 / hk-wan3 / seedance-2.5-kivo 等一个不少。
-- 2) 能力行：SELECT model, channel_id, enabled FROM abilities
--            WHERE model IN ('happywan','happywan-prime');
-- 3) 卡片：  SELECT model_name, status, sort_weight, left(description, 24) FROM models
--            WHERE model_name IN ('happywan','happywan-prime') AND deleted_at IS NULL;
-- 4) 价表：  SELECT round((value::jsonb->>'happywan')::numeric * 7.3, 4),
--                   round((value::jsonb->>'happywan-prime')::numeric * 7.3, 4)
--              FROM options WHERE key = 'ModelPrice';          -- 期望 0.1800 / 0.2580
-- 5) 倍率：  SELECT value::jsonb->'ratios'->'happywan',
--                   value::jsonb->'ratios'->'happywan-prime',
--                   value::jsonb->'fixed_prices'
--              FROM options WHERE key = 'YouzanWan3Pricing';
--            期望 happywan 480P 1.0 / 720P 1.722222 / 1080P 3.166667，
--                 prime   480P 1.0 / 720P 1.806202 / 1080P 3.368217。
-- 6) 广场：  /api/pricing 里应有两个模型，model_price = 0.024657534246575343 /
--            0.03534246575342466，前端 isPerSecondModel 已登记 → 显示「/秒」。
-- 7) 若库里残留旧名（本脚本之前从未上架，正常应为空）：
--    SELECT model FROM abilities WHERE model LIKE 'happy-horse-%';
--    SELECT model_name FROM models WHERE model_name LIKE 'happy-horse-%' AND deleted_at IS NULL;
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = replace(replace(models, ',happywan-prime', ''), ',happywan', '')
--    WHERE type = 63;
--   DELETE FROM abilities WHERE model IN ('happywan','happywan-prime');
--   UPDATE models SET status = 0 WHERE model_name IN ('happywan','happywan-prime');
--   UPDATE options SET value = (value::jsonb - 'happywan' - 'happywan-prime')::text
--    WHERE key = 'ModelPrice';
--   UPDATE options SET value = value::jsonb
--       #- '{markup,happywan}' #- '{markup,happywan-prime}'
--       #- '{fixed_prices,happywan}' #- '{fixed_prices,happywan-prime}'
--       #- '{ratios,happywan}' #- '{ratios,happywan-prime}'
--    WHERE key = 'YouzanWan3Pricing';
--   -- 清理本次 WIP 可能残留的旧名（正常不存在）：
--   DELETE FROM abilities WHERE model IN ('happy-horse-2.0','happy-horse-2.0-prime');
--   UPDATE channels SET models = replace(replace(models, ',happy-horse-2.0-prime', ''),
--                                                  ',happy-horse-2.0', '')
--    WHERE type = 63;
--   UPDATE models SET status = 0
--    WHERE model_name IN ('happy-horse-2.0','happy-horse-2.0-prime');
