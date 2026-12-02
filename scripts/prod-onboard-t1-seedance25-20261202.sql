-- =============================================================================
-- 上架 T1-seedance-2.5-720（MegaAI，type=64；2026-12-02）
--
-- 授权：用户「T1-seedance-2.5-720 把和 T3 同渠道的 T1 也接进来，不需要测试，
--       定价 4.5 一条」→ 对外 **¥4.5/次**，不做真实生成测试。
--
-- 上游目录（newapi.megabyai.cc 的 /api/pricing，2026-12-02 实查有该商品）原文：
--   「参考素材按条计费，不额外累加参考视频秒数；文生、图生和混合参考使用同一计费单位。
--     模型：T1-seedance-2.5-720。仅支持 720p；时长为 4～30 秒的 JSON 整数。
--     画幅比例支持 21:9、16:9、9:16、1:1、4:3、3:4。提示词最多 15000 字符，默认生成声音，
--     不支持关闭声音或负面提示词字段。参考图片最多 30 张、参考视频最多 10 段、参考音频最多
--     10 段，素材合计不超过 50 份。」
--
-- 与 T3-seedance-2.5 的关系：**同一上游、同一套任务接口，但是两个独立商品**（价格不同）。
-- 上游名带 `-720` 后缀，与本站对外名一致 → 渠道无需配 model_mapping。
--
-- 台面四处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels.models   （渠道 models 追加）
--   2. abilities         （路由行；channels.models 改了**不会**自动同步）
--   3. models 卡片       （模型广场展示）
--   4. options.ModelPrice（按次一口价；缺键 = 静默按 ¥0 计费）
--
-- ⚠️ 必须先发版、再跑本脚本：旧代码不认识这个模型名 → `usesUnifiedContract` 为 false
--    会走 Sora 透传分支（上游收不到 duration/ratio/resolution 契约字段），
--    且 pricing 白名单没放行 → 广场看不到。新代码见
--    `relay/channel/task/megabyai/constants.go` 的 T1Seedance25Model。
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ 本次不做真实生成测试（用户口径「不需要测试」）。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份（回滚依赖）----------
CREATE TABLE IF NOT EXISTS bak_20261202_t1_channels AS
  SELECT id, name, models FROM channels WHERE name = 'MegaAI';
CREATE TABLE IF NOT EXISTS bak_20261202_t1_abilities AS
  SELECT * FROM abilities WHERE model = 'T1-seedance-2.5-720';
CREATE TABLE IF NOT EXISTS bak_20261202_t1_models AS
  SELECT * FROM models WHERE model_name = 'T1-seedance-2.5-720';
CREATE TABLE IF NOT EXISTS bak_20261202_t1_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 汇率前置检查：换算来源是 options.Price（不是写死的 7.3）----------
DO $$
DECLARE
  rate numeric;
BEGIN
  SELECT value::numeric INTO rate FROM options WHERE key = 'Price';
  IF rate IS NULL OR rate <= 0 THEN
    RAISE EXCEPTION '汇率选项 Price 缺失或非法（%），无法把 ¥4.5 换算成 ModelPrice', rate;
  END IF;
END $$;

-- ---------- 1. 渠道 models：追加 T1（保序、幂等，不动 m5 两档与 T3）----------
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
           FILTER (WHERE parts.m <> '' AND parts.m <> 'T1-seedance-2.5-720') AS joined
    FROM ch
    LEFT JOIN parts ON parts.id = ch.id
   GROUP BY ch.id
),
want AS (
  SELECT id,
         CASE
           WHEN COALESCE(joined, '') = '' THEN 'T1-seedance-2.5-720'
           ELSE joined || ',T1-seedance-2.5-720'
         END AS models
    FROM kept
)
UPDATE channels c
   SET models = want.models
  FROM want
 WHERE c.id = want.id
   AND c.models IS DISTINCT FROM want.models;

-- ---------- 2. abilities：补路由行（default 组；改 channels.models 不会自动同步）----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'T1-seedance-2.5-720', c.id, true, 0, 0, NULL
  FROM channels c
 WHERE c.name = 'MegaAI'
   AND c.type = 64
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = 'T1-seedance-2.5-720' AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model = 'T1-seedance-2.5-720'
   AND channel_id IN (SELECT id FROM channels WHERE name = 'MegaAI' AND type = 64 AND status = 1)
   AND enabled = false;

-- ---------- 3. 模型卡片：按现口径写描述（不得出现上游平台名/域名）----------
UPDATE models
   SET description = 'Seedance 2.5 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
                     || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，'
                     || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
                     || '（素材须公网 http(s) 可访问），'
                     || '按次计费 ¥4.50/次。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = NULL,
       status = 1,
       sort_weight = 2,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'T1-seedance-2.5-720'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT 'T1-seedance-2.5-720',
       'Seedance 2.5 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
       || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，'
       || '最多 30 张参考图 / 10 个参考视频 / 10 段参考音频'
       || '（素材须公网 http(s) 可访问），'
       || '按次计费 ¥4.50/次。',
       NULL, 'video', (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1), NULL,
       1, 1, 0, 2,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = 'T1-seedance-2.5-720' AND deleted_at IS NULL
 );

-- ---------- 4. 价表：按次一口价 ¥4.5 → ModelPrice = 4.5 / options.Price ----------
-- 没有档位差价，adaptor 不配 SizeRatios、EstimateBilling 返回 nil → 只读这一个键。
UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{T1-seedance-2.5-720}',
         to_jsonb(
           (4.5 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision
         )
       )::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：   SELECT id, models FROM channels WHERE name='MegaAI';
--             期望含 T1-seedance-2.5-720，且仍含 T3-seedance-2.5,seedance-2.0-fast-m5,seedance-2.0-m5
-- 2) 能力行： SELECT model, channel_id, enabled FROM abilities WHERE model='T1-seedance-2.5-720';
--             期望 1 行（default 组、enabled=true）
-- 3) 卡片：   SELECT status, sort_weight, left(description,30) FROM models
--             WHERE model_name='T1-seedance-2.5-720' AND deleted_at IS NULL;
--             期望 status=1、描述写「分辨率 720p」「¥4.50/次」
-- 4) 价表：   SELECT round((value::jsonb->>'T1-seedance-2.5-720')::numeric
--                        * (SELECT value::numeric FROM options WHERE key='Price'), 4)
--             FROM options WHERE key='ModelPrice';   -- 期望 4.5000
-- 5) 广场：   GET /api/pricing 里应出现 T1-seedance-2.5-720（model_price = 4.5 / Price，
--             汇率 7.3 时约 0.6164383561643836）；T3-seedance-2.5 价格不得变化
-- 6) 路由：   GET /v1/models（用真机令牌）应含 T1-seedance-2.5-720
-- ⚠️ 以上全部是只读检查，不发起任何生成任务。
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = 'seedance-2.0-fast-m5,seedance-2.0-m5,T3-seedance-2.5'
--    WHERE name='MegaAI';
--   DELETE FROM abilities WHERE model='T1-seedance-2.5-720';
--   UPDATE models SET status=0 WHERE model_name='T1-seedance-2.5-720';
--   UPDATE options SET value = (value::jsonb - 'T1-seedance-2.5-720')::text WHERE key='ModelPrice';
