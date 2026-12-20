-- =============================================================================
-- 上架 T1-seedance-2.6-flash（MegaAI，type=64；2026-12-20）
--
-- 授权：用户「megabya T1-seedance-2.6-flash 这个按条的 也对接进来 定价4块一条」
--       → 对外 ¥4.00/次，不做真实生成测试。
--
-- 上游目录（newapi.megabyai.cc 的 /api/pricing，2026-12-20 实查）原文：
--   「仅支持 720p，时长 4–30 秒，按条计费。支持文生视频、首帧、首尾帧和图音参考，
--     最多 10 张图片、5 段音频。不支持参考视频、视频编辑和延长。
--     支持 16:9、9:16、4:3、3:4、1:1、21:9。」
--
-- 与 T1-seedance-2.5-720 / T3-seedance-2.5-flash 是独立商品（不是别名）；
-- 上游名与对外名一致，渠道无需 model_mapping。
--
-- 四处一起改（缺一处就是「能调用但广场看不到」或「广场有但调 503」）：
--   1. channels.models    （渠道 33 的 models 追加）
--   2. abilities          （路由行；channels.models 改了不会自动同步）
--   3. models 卡片        （模型广场展示；描述不得出现上游平台名/域名）
--   4. options.ModelPrice （按次一口价 ¥4.00；缺键 = 静默按 ¥0 计费）
--
-- ⚠️ 必须先发版再跑本脚本：旧代码不认识这个模型名 → usesUnifiedContract 为 false
--    会走 Sora 透传分支（上游收不到 duration/ratio/resolution 契约字段）、
--    参考视频不会被本地门控，且 pricing 白名单没放行 → 广场看不到。
-- ⚠️ 只对老机库 api.heibaidao.cn 执行（api2 为独立 hh 产品线）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份 ----------
CREATE TABLE IF NOT EXISTS bak_20261220_t1_26_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 33;
CREATE TABLE IF NOT EXISTS bak_20261220_t1_26_abilities AS
  SELECT * FROM abilities WHERE model = 'T1-seedance-2.6-flash';
CREATE TABLE IF NOT EXISTS bak_20261220_t1_26_models AS
  SELECT * FROM models WHERE model_name = 'T1-seedance-2.6-flash';
CREATE TABLE IF NOT EXISTS bak_20261220_t1_26_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 汇率前置检查 ----------
DO $$
DECLARE
  rate numeric;
BEGIN
  SELECT value::numeric INTO rate FROM options WHERE key = 'Price';
  IF rate IS NULL OR rate <= 0 THEN
    RAISE EXCEPTION '汇率选项 Price 缺失或非法（%），无法换算 ¥4.00', rate;
  END IF;
END $$;

-- ---------- 1. 渠道 models：追加（保序、幂等）----------
UPDATE channels
   SET models = CASE
                  WHEN COALESCE(btrim(models), '') = '' THEN 'T1-seedance-2.6-flash'
                  ELSE btrim(models) || ',T1-seedance-2.6-flash'
                END
 WHERE id = 33
   AND position('T1-seedance-2.6-flash' in COALESCE(models, '')) = 0;

-- ---------- 2. abilities：补路由行（default 组，渠道 33）----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'T1-seedance-2.6-flash', c.id, true, c.priority, c.weight, NULL
  FROM channels c
 WHERE c.id = 33
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id
        AND a.model = 'T1-seedance-2.6-flash'
        AND a."group" = 'default'
   );

-- ---------- 3. 模型卡片 ----------
UPDATE models
   SET description = 'Seedance 2.6 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
                     || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，'
                     || '支持文生视频、首帧、首尾帧和图音参考，'
                     || '最多 10 张参考图 / 5 段参考音频（素材须公网 http(s) 可访问；不支持参考视频），'
                     || '按次计费 ¥4.00/次。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = '["openai-video"]',
       status = 1,
       sync_official = 1,
       name_rule = 0,
       sort_weight = 4,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'T1-seedance-2.6-flash'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT 'T1-seedance-2.6-flash',
       'Seedance 2.6 视频生成。时长 4–30 秒（整数秒），分辨率 720p，'
       || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，'
       || '支持文生视频、首帧、首尾帧和图音参考，'
       || '最多 10 张参考图 / 5 段参考音频（素材须公网 http(s) 可访问；不支持参考视频），'
       || '按次计费 ¥4.00/次。',
       NULL, 'video', (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       '["openai-video"]',
       1, 1, 0, 4,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = 'T1-seedance-2.6-flash' AND deleted_at IS NULL
 );

-- ---------- 4. 价表：按次一口价 ¥4.00 → ModelPrice = 4.0 / options.Price ----------
UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{T1-seedance-2.6-flash}',
         to_jsonb(
           (4.0 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision
         )
       )::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收（只读） ----------
-- 1) 渠道：   SELECT id, models FROM channels WHERE id=33;   -- 含 T1-seedance-2.6-flash
-- 2) 能力行： SELECT model, channel_id, enabled FROM abilities WHERE model='T1-seedance-2.6-flash';
-- 3) 卡片：   SELECT status, left(description,30) FROM models WHERE model_name='T1-seedance-2.6-flash';
-- 4) 价表：   4.0 / Price = 0.547945205479452
-- 5) 广场/路由：/api/pricing、/v1/models 应含 T1-seedance-2.6-flash
--
-- 回滚（数据侧）：
--   UPDATE channels SET models = 'T5-seedance-2.5,T3-seedance-2.5-flash,seedance-2.6-m3' WHERE id=33;
--   DELETE FROM abilities WHERE model='T1-seedance-2.6-flash';
--   UPDATE models SET status=0 WHERE model_name='T1-seedance-2.6-flash';
--   UPDATE options SET value = (value::jsonb - 'T1-seedance-2.6-flash')::text WHERE key='ModelPrice';
