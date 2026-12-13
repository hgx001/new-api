-- ════════════════════════════════════════════════════════════════════════════
-- sd2.5-yg（有赞 SD2.5 内卷专供）生产上架台账
--
-- 渠道：有赞 Wan3（id=17，type=63），服务分组 default。
-- 定价：上游 per_call ¥3.0/条（480p/720p 同价）→ 对外 ¥4.5/条。
--
-- 先发版（06d621901）再跑本脚本：老版本没有 sd2.5-yg 的 adaptor 分支，
-- 提前加路由会让请求 400。
--
-- 幂等：models 追加、abilities upsert、卡片仅缺行时插入、options 键存在才跳过。
-- ════════════════════════════════════════════════════════════════════════════

\set ON_ERROR_STOP on

-- ── 0. 备份 ─────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261213_sd25yg_channels;
CREATE TABLE bak_20261213_sd25yg_channels AS
SELECT id, models FROM channels WHERE id = 17;

DROP TABLE IF EXISTS bak_20261213_sd25yg_options;
CREATE TABLE bak_20261213_sd25yg_options AS
SELECT key, value FROM options WHERE key IN ('ModelPrice', 'YouzanWan3Pricing');

DROP TABLE IF EXISTS bak_20261213_sd25yg_models;
CREATE TABLE bak_20261213_sd25yg_models AS
SELECT * FROM models WHERE model_name IN ('sd2.5-yg', 'seedance-2.5-kivo');

-- ── 1. channels.models 追加（幂等） ──────────────────────────────────────────
UPDATE channels
SET models = CASE WHEN models IS NULL OR models = '' THEN 'sd2.5-yg'
                  ELSE models || ',sd2.5-yg' END
WHERE id = 17
  AND (',' || coalesce(models, '') || ',') NOT LIKE '%,sd2.5-yg,%';

-- ── 2. abilities（default 组，priority 与同渠道在售模型一致取 10） ───────────
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight)
VALUES ('default', 'sd2.5-yg', 17, true, 10, 0)
ON CONFLICT ("group", model, channel_id) DO UPDATE
  SET enabled = true;

-- ── 3. 模型广场卡片（vendor 6 = 字节跳动，与 seedance-2.5-kivo 同口径） ──────
INSERT INTO models (model_name, description, tags, vendor_id, sort_weight,
                    status, sync_official, name_rule, created_time, updated_time)
SELECT 'sd2.5-yg',
       'Seedance 2.5 视频生成（SD2.5 内卷专供）。按条计费：¥4.50/条，不随时长、分辨率与参考素材变化。'
       '时长 4–30 整数秒（不传按 5 秒），分辨率 480P / 720P（不传按 720P 交付；1080P 不支持）。'
       '画面比例 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9（不传默认 16:9）。'
       '支持文生视频、首尾帧（各一张，尾帧需配首帧，与普通参考素材二选一）与多模态参考：'
       '图片 + 视频 + 音频参考合计最多 50 份（素材须公网 http(s) 可访问）。'
       '正常生成时段 9:30–23:30，其余时段提交的任务排队到正常时段处理。',
       'video', 6, 4, 1, 1, 0,
       (EXTRACT(EPOCH FROM now()))::bigint,
       (EXTRACT(EPOCH FROM now()))::bigint
WHERE NOT EXISTS (
  SELECT 1 FROM models WHERE model_name = 'sd2.5-yg' AND deleted_at IS NULL
);

-- ── 4. ModelPrice：4.5 / 7.3 = 0.6164383561643836 ────────────────────────────
UPDATE options
SET value = (value::jsonb || '{"sd2.5-yg":0.6164383561643836}'::jsonb)::text
WHERE key = 'ModelPrice'
  AND NOT (value::jsonb ? 'sd2.5-yg');

-- ── 5. YouzanWan3Pricing：钉死价 + 倍率 + 上游加价 ──────────────────────────
-- 上游 per_call 3.0 → 售价 4.5，每档加价 1.5；两档同价 → 倍率恒 1。
UPDATE options
SET value = jsonb_set(
              jsonb_set(
                jsonb_set(value::jsonb,
                  '{markup,sd2.5-yg}', '{"480P":1.5,"720P":1.5}'::jsonb, true),
                '{fixed_prices,sd2.5-yg}', '{"480P":4.5,"720P":4.5}'::jsonb, true),
              '{ratios,sd2.5-yg}', '{"480P":1.0,"720P":1.0}'::jsonb, true)::text
WHERE key = 'YouzanWan3Pricing'
  AND NOT (value::jsonb -> 'fixed_prices' ? 'sd2.5-yg');

-- ── 6. 核对 ──────────────────────────────────────────────────────────────────
SELECT 'channel_models' AS item, models AS value FROM channels WHERE id = 17
UNION ALL
SELECT 'ability', ("group" || '/' || model || ' enabled=' || enabled::text)
  FROM abilities WHERE channel_id = 17 AND model = 'sd2.5-yg'
UNION ALL
SELECT 'card', (model_name || ' vendor=' || coalesce(vendor_id::text, '-') ||
                ' sort=' || sort_weight || ' status=' || status::text)
  FROM models WHERE model_name = 'sd2.5-yg'
UNION ALL
SELECT 'model_price', (value::jsonb ->> 'sd2.5-yg') FROM options WHERE key = 'ModelPrice'
UNION ALL
SELECT 'fixed_prices', (value::jsonb -> 'fixed_prices' -> 'sd2.5-yg')::text
  FROM options WHERE key = 'YouzanWan3Pricing'
UNION ALL
SELECT 'ratios', (value::jsonb -> 'ratios' -> 'sd2.5-yg')::text
  FROM options WHERE key = 'YouzanWan3Pricing';
