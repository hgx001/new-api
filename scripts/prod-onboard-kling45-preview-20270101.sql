-- 2027-01-01 kling-4.5-preview 上架（老机 api.heibaidao.cn）
-- 前置：二进制 33fd4a328（md5 c4754651f0c3b9192544e1024b8c6ac9）已发版。
-- 结构：MegaAI ch33 优先（ability priority 5）、客美 ch32 兜底（priority 0），
--       同一对外名 kling-4.5-preview；定价 480P ¥0.3/秒、1080P ¥1/秒（按秒分档）。
-- 回滚：见文件末尾注释（备份表 bak_kling_20270101）。

BEGIN;

-- ── 备份 ──
CREATE TABLE IF NOT EXISTS bak_kling_20270101_channels AS
  SELECT id, name, models FROM channels WHERE id IN (32, 33);
CREATE TABLE IF NOT EXISTS bak_kling_20270101_options AS
  SELECT "key", value FROM options WHERE "key" = 'ModelPrice';
CREATE TABLE IF NOT EXISTS bak_kling_20270101_abilities AS
  SELECT * FROM abilities WHERE channel_id IN (32, 33) AND model = 'kling-4.5-preview';

-- ── 渠道 models 追加（幂等：已含则跳过）──
UPDATE channels SET models = models || ',kling-4.5-preview'
WHERE id = 33 AND models NOT LIKE '%kling-4.5-preview%';
UPDATE channels SET models = models || ',kling-4.5-preview'
WHERE id = 32 AND models NOT LIKE '%kling-4.5-preview%';

-- ── abilities（ MegaAI ch33 priority 5 优先；客美 ch32 priority 0 兜底）──
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT "group", 'kling-4.5-preview', 33, true, 5, 0, tag
FROM abilities WHERE channel_id = 33 AND model = 'happywan-m1' LIMIT 1
ON CONFLICT DO NOTHING;

INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT "group", 'kling-4.5-preview', 32, true, 0, 1, tag
FROM abilities WHERE channel_id = 32 AND model = 'wan3.0-video-tj' LIMIT 1
ON CONFLICT DO NOTHING;

-- ── ModelPrice：480P 基准价 ¥0.3/秒 → 0.3/7.3 USD ──
UPDATE options
SET value = (value::jsonb || '{"kling-4.5-preview": 0.04109589041095890}'::jsonb)::text
WHERE "key" = 'ModelPrice' AND value::jsonb ->> 'kling-4.5-preview' IS NULL;

-- ── 模型卡片（描述不含渠道/上游名）──
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status, sync_official, created_time, updated_time, sort_weight)
VALUES ('kling-4.5-preview',
  '可灵 4.5 Preview 视频生成。按秒计费：480P ¥0.3/秒、1080P ¥1/秒（分档价，基准档 480P）。时长 4–45 整数秒（须指定）。支持文生视频、首帧、首尾帧与最多 9 张参考图；不支持参考视频与音频。聚合线路：主线路提交失败自动切换备用线路。',
  '', 'video', NULL,
  '{"openai-video": {"path": "/v1/videos", "method": "POST"}}',
  1, 1, EXTRACT(EPOCH FROM now())::bigint, EXTRACT(EPOCH FROM now())::bigint, 0)
ON CONFLICT (model_name, deleted_at) WHERE deleted_at IS NULL DO NOTHING;

COMMIT;

-- ── 核对 ──
SELECT id, name, models FROM channels WHERE id IN (32, 33);
SELECT channel_id, model, enabled, priority, weight FROM abilities WHERE model = 'kling-4.5-preview';
SELECT value FROM options WHERE "key" = 'ModelPrice';  -- 人工搜 kling-4.5-preview
SELECT model_name, description FROM models WHERE model_name = 'kling-4.5-preview';

-- ── 回滚 ──
-- UPDATE channels SET models = array_to_string(array_remove(string_to_array(models, ','), 'kling-4.5-preview'), ',') WHERE id IN (32,33);
-- DELETE FROM abilities WHERE model = 'kling-4.5-preview';
-- UPDATE options SET value = (value::jsonb - 'kling-4.5-preview')::text WHERE "key" = 'ModelPrice';
-- UPDATE models SET deleted_at = now() WHERE model_name = 'kling-4.5-preview' AND deleted_at IS NULL;

-- ── 补充（发版后实测）：内存缓存模式下 /v1/videos 路由取**渠道级 priority**，
-- abilities 的 priority 只在非缓存/重试路径生效。ch33 与 ch32 渠道级 priority
-- 都是 0 时随机命中。ch33 全部模型均为 MegaAI 独占，提渠道级 priority 无副作用：
UPDATE channels SET priority = 5 WHERE id = 33 AND priority = 0;
SELECT id, name, priority FROM channels WHERE id IN (32, 33);
