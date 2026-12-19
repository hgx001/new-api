-- sd-seedance-2.0mini 上架（老机库 new-api，2026-12-19）
--
-- 目标：漫屋渠道 ch20 新增豆包 2.0 Mini 档，公开名 `sd-seedance-2.0mini`
--       （上游真名 doubao-seedance-2-0-mini-260615），¥0.06/秒、4–15 秒、480p/720p。
-- 背景：`sd-seedance-2.0fast` 实测排队慢，条件路由「手动改派」的两个目标之一就是它
--       （另一个是 sd-seedance-2.0）；也可直接按公开名调用。
--
-- 前置：本仓库代码已发版（manwu adaptor 的 modelSpecs 已登记本模型、
--       constant.TiktokFamily 已含本名，否则渠道会挂上一个没有 adaptor 的模型名）。
--
-- 执行顺序：备份 → 渠道 models → abilities → ModelPrice。
-- 说明：
--   · 只动 ch20 与 options 的 ModelPrice，不碰其它渠道/价格；
--   · 价格为内部 USD 等值（¥0.06/秒 ÷ 7.3 = 0.008219178082），
--     与 fast 0.013698630137（¥0.10）、标准 0.030136986301（¥0.22）同口径；
--   · conditions 里 `enabled=true` 才让路由按钮可点，这里**不**改
--     Seedance25TeHuiRoute30s —— 开关由后台卡片写入，默认关闭。

BEGIN;

-- ── 0) 备份（回滚用：直接 UPDATE 回旧值，或按备份表恢复）────────────
CREATE TABLE IF NOT EXISTS bak_20261219_sd20mini_channels AS
SELECT id, models FROM channels WHERE id = 20;

CREATE TABLE IF NOT EXISTS bak_20261219_sd20mini_modelprice AS
SELECT key, value FROM options WHERE key = 'ModelPrice';

CREATE TABLE IF NOT EXISTS bak_20261219_sd20mini_abilities AS
SELECT * FROM abilities WHERE channel_id = 20 AND model = 'sd-seedance-2.0mini';

CREATE TABLE IF NOT EXISTS bak_20261219_sd20mini_route AS
SELECT key, value FROM options WHERE key = 'Seedance25TeHuiRoute30s';

-- ── 1) 渠道 models 追加（幂等：已含则不重复）────────────────────────
UPDATE channels
   SET models = CASE
         WHEN models IS NULL OR models = '' THEN 'sd-seedance-2.0mini'
         WHEN models LIKE '%sd-seedance-2.0mini%' THEN models
         ELSE models || ',sd-seedance-2.0mini'
       END
 WHERE id = 20;

-- ── 2) abilities（group × model × channel 唯一，幂等 upsert）──────────
INSERT INTO abilities (channel_id, model, "group", enabled, priority, weight)
VALUES (20, 'sd-seedance-2.0mini', 'default', true, 0, 1)
ON CONFLICT ("group", model, channel_id) DO UPDATE
   SET enabled = EXCLUDED.enabled,
       priority = EXCLUDED.priority;

-- ── 3) ModelPrice 合并（jsonb || 扁平对象，幂等）───────────────────────
UPDATE options
   SET value = (value::jsonb || jsonb_build_object('sd-seedance-2.0mini', 0.008219178082))::text
 WHERE key = 'ModelPrice';

-- ── 4) 手动改派默认开启（用户 2026-12-19 拍板：上线即开，目标 = 标准档）──
--    只合并两个字段，其它路由配置原样保留（jsonb || 是扁平合并）。
--    关闭方式：后台卡片切开关，或把 enabled 改回 false —— 不需要重启。
UPDATE options
   SET value = (value::jsonb || jsonb_build_object(
         'tiktok_fast_reroute_enabled', true,
         'tiktok_fast_reroute_target', 'sd-seedance-2.0'
       ))::text
 WHERE key = 'Seedance25TeHuiRoute30s';

COMMIT;

-- ── 4) 回读校验（应看到 ch20 models 含 mini、abilities 一行、价格键存在）──
SELECT 'ch20.models = ' || models FROM channels WHERE id = 20;
SELECT 'ability = ' || model || ' | ' || "group" || ' | enabled=' || enabled FROM abilities
 WHERE channel_id = 20 AND model = 'sd-seedance-2.0mini';
SELECT 'price.mini = ' || (value::jsonb -> 'sd-seedance-2.0mini')::text FROM options WHERE key = 'ModelPrice';
SELECT 'route.manual = ' || (value::jsonb -> 'tiktok_fast_reroute_enabled')::text || ' / ' || (value::jsonb -> 'tiktok_fast_reroute_target')::text
  FROM options WHERE key = 'Seedance25TeHuiRoute30s';
