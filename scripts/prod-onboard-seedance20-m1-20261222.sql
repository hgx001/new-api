-- =============================================================================
-- 上架 seedance-2.0-fast-m1 / seedance-2.0-m1（MegaAI，type=64；2026-12-22）
--
-- 授权：用户 2026-12-22「seedance-2.0-fast-m1  seedance-2.0-m1  把这两个模型接进来
--       这个平台的 https://newapi.megabyai.cc/pricing  不需要测试 接进来就行」
--       → 售价口径用户同轮拍板「上游 +¥0.04/秒（同 m5）」，不做真实生成测试。
--
-- 上游目录（newapi.megabyai.cc 的 /api/pricing，2026-12-22 实查）原文：
--   两条一致：「9图3视频3音频，4-15秒，不卡脸，按秒计费」
--             「带参考视频：按单价计费，计费时长 = 生成时长 + 全部参考视频的实际总时长。」
--   fast 另写「支持9:16和16:9」，标准版写「支持全比例」。
--
-- 上游价目（按秒、分辨率档；带不带参考视频同价）：
--   seedance-2.0-fast-m1：480p ¥0.07/秒、720p ¥0.14/秒
--   seedance-2.0-m1     ：480p ¥0.09/秒、720p ¥0.19/秒
--
-- 本站售价 = 上游各档 + ¥0.04/秒（与 m5 同口径）：
--   seedance-2.0-fast-m1：480p ¥0.11/秒、720p ¥0.18/秒（倍率 0.18/0.11）
--   seedance-2.0-m1     ：480p ¥0.13/秒、720p ¥0.23/秒（倍率 0.23/0.13）
--
-- 上游名与对外名一致，渠道无需 model_mapping。
--
-- ⚠️ 与 m5 的关键差别：上游把**参考视频总秒数**按同价并入计费时长
--   （adaptor 在 validate 阶段探测并写进 EstimateBilling 的 seconds）。
--   若库里漏配 ModelPrice，按秒模型的预扣会直接按 0 算 —— 所以第 4 步不可省。
--
-- 四处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels.models    （渠道 33 的 models 追加）
--   2. abilities          （路由行；channels.models 改了不会自动同步）
--   3. models 卡片        （模型广场展示；描述不得出现上游平台名/域名）
--   4. options.ModelPrice （按秒价：480p 基准秒单价，720p 由 adaptor 倍率乘上去）
--
-- ⚠️ 必须先发版再跑本脚本：旧代码不认识这两个模型名 → usesUnifiedContract 为 false
--    会走 Sora 透传分支（上游收不到 duration/ratio/resolution 契约字段）、
--    参考视频秒数不会被探测并入计费（每单按秒少收），且 pricing 白名单没放行 → 广场看不到。
-- ⚠️ 只对老机库 api.heibaidao.cn 执行（api2 为独立 hh 产品线）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份 ----------
CREATE TABLE IF NOT EXISTS bak_20261222_m1_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 33;
CREATE TABLE IF NOT EXISTS bak_20261222_m1_abilities AS
  SELECT * FROM abilities WHERE model IN ('seedance-2.0-fast-m1', 'seedance-2.0-m1');
CREATE TABLE IF NOT EXISTS bak_20261222_m1_models AS
  SELECT * FROM models WHERE model_name IN ('seedance-2.0-fast-m1', 'seedance-2.0-m1');
CREATE TABLE IF NOT EXISTS bak_20261222_m1_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 汇率前置检查 ----------
DO $$
DECLARE
  rate numeric;
BEGIN
  SELECT value::numeric INTO rate FROM options WHERE key = 'Price';
  IF rate IS NULL OR rate <= 0 THEN
    RAISE EXCEPTION '汇率选项 Price 缺失或非法（%），无法换算按秒价', rate;
  END IF;
END $$;

-- ---------- 1. 渠道 models：追加（保序、幂等）----------
UPDATE channels
   SET models = CASE
                  WHEN COALESCE(btrim(models), '') = '' THEN 'seedance-2.0-fast-m1,seedance-2.0-m1'
                  ELSE btrim(models)
                       || CASE WHEN position('seedance-2.0-fast-m1' in models) = 0
                               THEN ',seedance-2.0-fast-m1' ELSE '' END
                       || CASE WHEN position('seedance-2.0-m1' in models) = 0
                               THEN ',seedance-2.0-m1' ELSE '' END
                END
 WHERE id = 33;

-- ---------- 2. abilities：补路由行（default 组，渠道 33）----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', m.model, c.id, true, c.priority, c.weight, NULL
  FROM channels c
  CROSS JOIN (VALUES ('seedance-2.0-fast-m1'), ('seedance-2.0-m1')) AS m(model)
 WHERE c.id = 33
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id
        AND a.model = m.model
        AND a."group" = 'default'
   );

-- ---------- 3. 模型卡片 ----------
-- 描述里只写能力与售价，不出现上游平台名/域名（脱敏名单含 megabyai/megaai）。
UPDATE models
   SET description = 'Seedance 2.0 视频生成（快速档）。时长 4–15 秒（整数秒），'
                     || '分辨率 480p / 720p，画面比例支持 16:9 / 9:16，'
                     || '最多 9 张参考图 / 3 段参考视频 / 3 段参考音频（素材须公网 http(s) 可访问），'
                     || '按秒计费 ¥0.11/秒（480p）、¥0.18/秒（720p）；'
                     || '带参考视频时计费秒数 = 生成时长 + 参考视频总时长。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = '["openai-video"]',
       status = 1,
       sync_official = 1,
       name_rule = 0,
       sort_weight = 4,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'seedance-2.0-fast-m1'
   AND deleted_at IS NULL;

UPDATE models
   SET description = 'Seedance 2.0 视频生成。时长 4–15 秒（整数秒），'
                     || '分辨率 480p / 720p，画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，'
                     || '最多 9 张参考图 / 3 段参考视频 / 3 段参考音频（素材须公网 http(s) 可访问），'
                     || '按秒计费 ¥0.13/秒（480p）、¥0.23/秒（720p）；'
                     || '带参考视频时计费秒数 = 生成时长 + 参考视频总时长。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = '["openai-video"]',
       status = 1,
       sync_official = 1,
       name_rule = 0,
       sort_weight = 4,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'seedance-2.0-m1'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT v.model_name, v.description, NULL, 'video',
       (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       '["openai-video"]', 1, 1, 0, 4,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
  FROM (VALUES
    ('seedance-2.0-fast-m1',
     'Seedance 2.0 视频生成（快速档）。时长 4–15 秒（整数秒），'
     || '分辨率 480p / 720p，画面比例支持 16:9 / 9:16，'
     || '最多 9 张参考图 / 3 段参考视频 / 3 段参考音频（素材须公网 http(s) 可访问），'
     || '按秒计费 ¥0.11/秒（480p）、¥0.18/秒（720p）；'
     || '带参考视频时计费秒数 = 生成时长 + 参考视频总时长。'),
    ('seedance-2.0-m1',
     'Seedance 2.0 视频生成。时长 4–15 秒（整数秒），'
     || '分辨率 480p / 720p，画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，'
     || '最多 9 张参考图 / 3 段参考视频 / 3 段参考音频（素材须公网 http(s) 可访问），'
     || '按秒计费 ¥0.13/秒（480p）、¥0.23/秒（720p）；'
     || '带参考视频时计费秒数 = 生成时长 + 参考视频总时长。')
  ) AS v(model_name, description)
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = v.model_name AND deleted_at IS NULL
 );

-- ---------- 4. 价表：480p 基准秒单价 → ModelPrice = 元价 / options.Price ----------
-- 720p 由 megabyai adaptor 的 m1*ResolutionSizeRatio 乘上去，两处必须成对改。
UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{seedance-2.0-fast-m1}',
         to_jsonb(
           (0.11 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision
         )
       )::text
 WHERE key = 'ModelPrice';

UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{seedance-2.0-m1}',
         to_jsonb(
           (0.13 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision
         )
       )::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收（只读） ----------
-- 1) 渠道：  SELECT id, models FROM channels WHERE id=33;  -- 含 seedance-2.0-fast-m1 / seedance-2.0-m1
-- 2) 能力行：SELECT model, channel_id, enabled FROM abilities
--            WHERE model IN ('seedance-2.0-fast-m1','seedance-2.0-m1');
-- 3) 卡片：  SELECT status, left(description,30) FROM models
--            WHERE model_name IN ('seedance-2.0-fast-m1','seedance-2.0-m1');
-- 4) 价表：  Price=7.3 时 0.11/7.3 = 0.01506849、0.13/7.3 = 0.01780822
--            SELECT value::jsonb->>'seedance-2.0-fast-m1', value::jsonb->>'seedance-2.0-m1'
--              FROM options WHERE key='ModelPrice';
-- 5) 广场/路由：/api/pricing、/v1/models 应含这两个名字。
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = 'T5-seedance-2.5,T3-seedance-2.5-flash,seedance-2.6-m3,T1-seedance-2.6-flash' WHERE id=33;
--   DELETE FROM abilities WHERE model IN ('seedance-2.0-fast-m1','seedance-2.0-m1');
--   UPDATE models SET status=0 WHERE model_name IN ('seedance-2.0-fast-m1','seedance-2.0-m1');
--   UPDATE options SET value = (value::jsonb - 'seedance-2.0-fast-m1' - 'seedance-2.0-m1')::text WHERE key='ModelPrice';
