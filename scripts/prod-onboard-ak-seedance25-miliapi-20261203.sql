-- =============================================================================
-- 上架 ak-seedance2.5（米粒 API，type=72；2026-12-03）
--
-- 授权：用户「https://api.miliapi.com/v1 … ak-seedance2.5 对接这个渠道的 这个模型
--       定价 5 块一条 描述也要加上」→ 对外 **¥5.00/条**，不做真实生成测试。
--
-- 上游（GET /v1/models，2026-12-03 实查）：supported_endpoint_types = ["openai-video"]，
-- 720p 规格，call_disabled=false，pricing 3 CNY/条 → 本站对外 ¥5.00/条（毛利 ¥2/条）。
--
-- 台面各处一起改（缺一处就是「能调用但广场看不到」或「广场有但调不通」）：
--   1. channels          （新渠道行：type=72、base_url、key、models）
--   2. abilities         （路由行；channels.models 改了**不会**自动同步）
--   3. models 卡片       （模型广场展示 + 描述）
--   4. options.ModelPrice（按次一口价；缺键 = 静默按 ¥0 计费）
--
-- ⚠️ 必须先发版、再跑本脚本：旧代码没有 type=72 的适配器（GetTaskAdaptor 返回 nil），
--    pricing 白名单也没放行 → 调用 503、广场看不到。
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：MEMORY_CACHE_ENABLED=true 下路由缓存 60s、pricing ~1min。
-- ⚠️ API Key 不进仓库：本脚本只引用 psql 变量 :mili_api_key，
--    调用方用 `psql -v mili_api_key="$KEY"` 传入（不写进任何文件、不进 shell 历史）。
-- ⚠️ 本次不做真实生成测试（用户口径「不需要测试」）。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份（回滚依赖）----------
CREATE TABLE IF NOT EXISTS bak_20261203_mili_channels AS
  SELECT * FROM channels WHERE name = '米粒 API';
CREATE TABLE IF NOT EXISTS bak_20261203_mili_abilities AS
  SELECT * FROM abilities WHERE model = 'ak-seedance2.5';
CREATE TABLE IF NOT EXISTS bak_20261203_mili_models AS
  SELECT * FROM models WHERE model_name = 'ak-seedance2.5';
CREATE TABLE IF NOT EXISTS bak_20261203_mili_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ---------- 汇率前置检查：换算来源是 options.Price（不是写死的 7.3）----------
DO $$
DECLARE
  rate numeric;
BEGIN
  SELECT value::numeric INTO rate FROM options WHERE key = 'Price';
  IF rate IS NULL OR rate <= 0 THEN
    RAISE EXCEPTION '汇率选项 Price 缺失或非法（%），无法把 ¥5 换算成 ModelPrice', rate;
  END IF;
END $$;

-- ---------- 0. Key 必填检查（防止用空 key 建出永远 401 的渠道）----------
-- psql 变量在 `$$ ... $$` 内部**不会**被替换（dollar-quoted 字符串原样发送），
-- 所以先把变量落进临时表，再由 DO 块读它做判空。
CREATE TEMP TABLE mili_key_input ON COMMIT DROP AS
  SELECT :'mili_api_key'::text AS api_key;

DO $$
BEGIN
  IF (SELECT api_key FROM mili_key_input) = '' THEN
    RAISE EXCEPTION '缺少 psql 变量 mili_api_key（用 -v mili_api_key=... 传入）';
  END IF;
END $$;

-- ---------- 1. 渠道行：type=72、base_url 用内置默认、models 含 ak-seedance2.5 ----------
INSERT INTO channels ("type", key, status, name, created_time, test_time, response_time,
                      "group", used_quota, models, priority, weight, auto_ban, other,
                      balance_updated_time, balance, tag, setting, param_override)
SELECT 72,
       (SELECT api_key FROM mili_key_input),
       1,
       '米粒 API',
       (EXTRACT(EPOCH FROM now()))::bigint,
       0, 0,
       'default',
       0,
       'ak-seedance2.5',
       0, 0, 1, '',
       0, 0, NULL, NULL, ''
 WHERE NOT EXISTS (SELECT 1 FROM channels WHERE name = '米粒 API' AND type = 72);

-- 已存在时：只补模型与启用，不覆盖 key（轮换 key 单独走运维流程）
UPDATE channels
   SET status = 1,
       models = CASE
                  WHEN coalesce(models, '') = '' THEN 'ak-seedance2.5'
                  WHEN position('ak-seedance2.5' in models) > 0 THEN models
                  ELSE models || ',ak-seedance2.5'
                END
 WHERE name = '米粒 API' AND type = 72;

-- ---------- 2. abilities：补路由行（default 组）----------
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'ak-seedance2.5', c.id, true, 0, 0, NULL
  FROM channels c
 WHERE c.name = '米粒 API'
   AND c.type = 72
   AND NOT EXISTS (
     SELECT 1 FROM abilities a
      WHERE a.channel_id = c.id AND a.model = 'ak-seedance2.5' AND a."group" = 'default'
   );

UPDATE abilities
   SET enabled = true
 WHERE model = 'ak-seedance2.5'
   AND channel_id IN (SELECT id FROM channels WHERE name = '米粒 API' AND type = 72 AND status = 1)
   AND enabled = false;

-- ---------- 3. 模型卡片：描述必须与实际能力一致，且不出现上游平台名/域名 ----------
UPDATE models
   SET description = 'Seedance 2.5 视频生成（720p）。时长 4–30 秒（整数秒；'
                     || '参考图超过 9 张或含任意参考音视频时为 5–30 秒），'
                     || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，省略时自动选择。'
                     || '参考素材最多 30 个（30 图 / 10 视频 / 10 音频），'
                     || '音视频每段 2–30 秒且合计不超过 30 秒；'
                     || '素材须为公网 http(s) 直链（.png/.jpg/.mp4/.mp3/.wav 等后缀）。'
                     || '按次计费 ¥5.00/次。',
       icon = NULL,
       tags = 'video',
       vendor_id = (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1),
       endpoints = NULL,
       status = 1,
       sort_weight = 2,
       updated_time = (EXTRACT(EPOCH FROM now()))::bigint
 WHERE model_name = 'ak-seedance2.5'
   AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, name_rule, sort_weight,
                    created_time, updated_time, deleted_at)
SELECT 'ak-seedance2.5',
       'Seedance 2.5 视频生成（720p）。时长 4–30 秒（整数秒；'
       || '参考图超过 9 张或含任意参考音视频时为 5–30 秒），'
       || '画面比例支持 21:9 / 16:9 / 9:16 / 1:1 / 4:3 / 3:4，省略时自动选择。'
       || '参考素材最多 30 个（30 图 / 10 视频 / 10 音频），'
       || '音视频每段 2–30 秒且合计不超过 30 秒；'
       || '素材须为公网 http(s) 直链（.png/.jpg/.mp4/.mp3/.wav 等后缀）。'
       || '按次计费 ¥5.00/次。',
       NULL, 'video', (SELECT id FROM vendors WHERE name = '字节跳动' LIMIT 1), NULL,
       1, 1, 0, 2,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint,
       NULL
 WHERE NOT EXISTS (
   SELECT 1 FROM models WHERE model_name = 'ak-seedance2.5' AND deleted_at IS NULL
 );

-- ---------- 4. 价表：按次一口价 ¥5 → ModelPrice = 5 / options.Price ----------
UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{ak-seedance2.5}',
         to_jsonb(
           (5.0 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision
         )
       )::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收 ----------
-- 1) 渠道：   SELECT id, type, status, models, left(key,7)||'…' FROM channels WHERE name='米粒 API';
--             期望 type=72、status=1、models 含 ak-seedance2.5
-- 2) 能力行： SELECT model, channel_id, enabled FROM abilities WHERE model='ak-seedance2.5';
--             期望 1 行（default 组、enabled=true）
-- 3) 卡片：   SELECT status, sort_weight, left(description,24) FROM models
--             WHERE model_name='ak-seedance2.5' AND deleted_at IS NULL;
--             期望 status=1、描述写「720p」「¥5.00/次」
-- 4) 价表：   SELECT round((value::jsonb->>'ak-seedance2.5')::numeric
--                        * (SELECT value::numeric FROM options WHERE key='Price'), 4)
--             FROM options WHERE key='ModelPrice';   -- 期望 5.0000
-- 5) 广场：   GET /api/pricing 里应出现 ak-seedance2.5；T5（7）/T3（4.8）/T1（4.5）不得变化
-- 6) 路由：   GET /v1/models（用真机令牌）应含 ak-seedance2.5
-- 7) 渠道测试：管理端「测试渠道」应 200（只读探测，不生成视频）
-- ⚠️ 以上全部是只读检查，不发起任何生成任务。
--
-- 回滚（数据侧）：
--   UPDATE channels SET status = 0 WHERE name='米粒 API' AND type=72;
--   DELETE FROM abilities WHERE model='ak-seedance2.5';
--   UPDATE models SET status=0 WHERE model_name='ak-seedance2.5';
--   UPDATE options SET value = (value::jsonb - 'ak-seedance2.5')::text WHERE key='ModelPrice';
