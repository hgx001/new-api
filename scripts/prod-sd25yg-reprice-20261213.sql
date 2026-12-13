-- ════════════════════════════════════════════════════════════════════════════
-- sd2.5-yg 调价：480P ¥4.50 不变，720P ¥4.50 → **¥5.00**（2026-12-13 用户口径）
--
-- 上游成本两档同为 ¥3.0/条，所以这是纯售价调整：
--   480P 加价 1.5、720P 加价 2.0。
--
-- ⚠️ 必须**先发版**再跑本脚本。这次改的不只是价：2026-12-12 首版把 sd2.5-yg
-- 登记进了 constant.TaskPerCallModels（按次一口价语义，EstimateBilling 返 nil）。
-- 两档不同价后，那份名单会清空全部 size 倍率 → 720P 只收 ¥4.50、每单少收 ¥0.50。
-- 新版本已把它摘出该名单、改成返 {"size": ratio}（同 wan-3.0-pro / magi-2）。
--
-- ModelPrice 不变（基准档 480P 仍是 ¥4.50 → 0.6164383561643836）；
-- 只有 YouzanWan3Pricing 的 fixed_prices / markup / ratios 三处要改。
-- ════════════════════════════════════════════════════════════════════════════

\set ON_ERROR_STOP on

-- ── 0. 备份 ─────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261213_sd25yg_repricing;
CREATE TABLE bak_20261213_sd25yg_repricing AS
SELECT key, value FROM options
WHERE key IN ('ModelPrice', 'YouzanWan3Pricing');

-- ── 1. YouzanWan3Pricing：钉死价 / 加价 / 倍率 ──────────────────────────────
-- fixed_prices 480P 4.5（基准，最低档）、720P 5.0
-- markup       480P 1.5（=4.5-3.0）、720P 2.0（=5.0-3.0）
-- ratios       480P 1.0（基准）、720P 5.0/4.5 ≈ 1.1111111111111112
UPDATE options
SET value = jsonb_set(
              jsonb_set(
                jsonb_set(value::jsonb,
                  '{markup,sd2.5-yg}', '{"480P":1.5,"720P":2.0}'::jsonb, true),
                '{fixed_prices,sd2.5-yg}', '{"480P":4.5,"720P":5.0}'::jsonb, true),
              '{ratios,sd2.5-yg}', '{"480P":1.0,"720P":1.1111111111111112}'::jsonb, true)::text
WHERE key = 'YouzanWan3Pricing';

-- ── 2. ModelPrice 只做兜底（基准档没变，正常情况下这一句不改任何东西） ──────
UPDATE options
SET value = (value::jsonb || '{"sd2.5-yg":0.6164383561643836}'::jsonb)::text
WHERE key = 'ModelPrice'
  AND NOT (value::jsonb ? 'sd2.5-yg');

-- ── 3. 卡片描述：改成两档不同价 ─────────────────────────────────────────────
UPDATE models
SET description =
      'Seedance 2.5 视频生成（SD2.5 内卷专供）。按条计费：480P ¥4.50/条、720P ¥5.00/条，'
      '不随时长与参考素材变化。时长 4–30 整数秒（不传按 5 秒），分辨率只支持 480P / 720P'
      '（不传按 720P 交付；1080P 不支持）。画面比例 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9'
      '（不传默认 16:9）。支持文生视频、首尾帧（各一张，尾帧需配首帧，与普通参考素材二选一）'
      '与多模态参考：图片 + 视频 + 音频参考合计最多 50 份（素材须公网 http(s) 可访问）。'
      '正常生成时段 9:30–23:30，其余时段提交的任务排队到正常时段处理。',
    updated_time = (EXTRACT(EPOCH FROM now()))::bigint
WHERE model_name = 'sd2.5-yg' AND deleted_at IS NULL;

-- ── 4. 核对 ──────────────────────────────────────────────────────────────────
SELECT 'model_price_480P基准' AS item, (value::jsonb ->> 'sd2.5-yg') AS value
  FROM options WHERE key = 'ModelPrice'
UNION ALL
SELECT 'fixed_prices', (value::jsonb -> 'fixed_prices' -> 'sd2.5-yg')::text
  FROM options WHERE key = 'YouzanWan3Pricing'
UNION ALL
SELECT 'markup', (value::jsonb -> 'markup' -> 'sd2.5-yg')::text
  FROM options WHERE key = 'YouzanWan3Pricing'
UNION ALL
SELECT 'ratios', (value::jsonb -> 'ratios' -> 'sd2.5-yg')::text
  FROM options WHERE key = 'YouzanWan3Pricing'
UNION ALL
SELECT 'card_has_5yuan', (description LIKE '%720P ¥5.00%')::text
  FROM models WHERE model_name = 'sd2.5-yg' AND deleted_at IS NULL;
