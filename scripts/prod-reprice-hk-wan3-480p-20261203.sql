-- =============================================================================
-- hk-wan3 480P 降价：¥0.18/秒 → **¥0.168/秒**（2026-12-03）
--
-- 授权：用户「hk-wan3 这个的480p的价格改为 0.168 别的不变」。
--
-- 三档对外价（改后）：
--   480P  ¥0.168/秒   ← 本次改（基准档，最低价档）
--   720P  ¥0.25/秒     不变
--   1080P ¥0.48/秒     不变
--
-- ⚠️ **基准档联动**（最容易漏的一环）：
--   hk-wan3 的 ModelPrice 按**最低价档**（480P）配，其余两档用相对倍率表达。
--   所以只改 ModelPrice 会让 720P 变成 0.25×旧倍率 = ¥0.347/秒（涨价 39%），
--   1080P 变成 ¥0.64/秒 —— 客户看到的是「我没改的档位突然涨价」。
--   必须同时把 ratios 的 720P / 1080P 改成 0.25÷0.168、0.48÷0.168。
--
-- 售价的**权威来源**是 youzanwan3_setting.FixedPrices（同步任务每次跑都用它覆盖
-- ModelPrice 与 ratios，不会被上游成本改写）。所以：
--   fixed_prices["hk-wan3"]["480P"] = 0.168   ← 对客价的唯一事实来源
--   markup["hk-wan3"]["480P"]       = 0.058   ← 兜底（拿掉 FixedPrices 时用）
--   ratios["hk-wan3"][档位]                   ← 相对倍率，同步任务会按 FixedPrices 重算
--   ModelPrice["hk-wan3"]          = 0.168/Price
--
-- ⚠️ 双机：老机 api.heibaidao.cn 与新机 api2.heibaidao.cn 各执行一次（幂等）。
-- ⚠️ 生效时延：options 60s 同步周期；ModelPrice 改完立即被 60s 内的
--    YouzanWan3Pricing 同步任务重算并覆盖（结果与这里写入的一致）。
-- ⚠️ 本脚本只改价，不发起任何生成任务。
-- =============================================================================

\set ON_ERROR_STOP on

BEGIN;

-- ---------- 备份（回滚依赖）----------
CREATE TABLE IF NOT EXISTS bak_20261203_hkwan3_pricing AS
  SELECT key, value FROM options WHERE key IN ('YouzanWan3Pricing', 'ModelPrice');

-- ---------- 1. FixedPrices：480P 对客价 0.18 → 0.168（唯一事实来源）----------
UPDATE options
   SET value = jsonb_set(value::jsonb, '{fixed_prices,hk-wan3,480P}', '0.168'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

-- ---------- 2. 加价规则：0.07 → 0.058（上游成本 0.11 + 0.058 = 0.168，与 FixedPrices 自洽）----------
UPDATE options
   SET value = jsonb_set(value::jsonb, '{markup,hk-wan3,480P}', '0.058'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

-- ---------- 3. 相对倍率：基准档变了，720P / 1080P 的倍率必须跟着变 ----------
--    0.25÷0.168 = 1.4880952380952381
--    0.48÷0.168 = 2.857142857142857
UPDATE options
   SET value = jsonb_set(
         jsonb_set(
           jsonb_set(value::jsonb, '{ratios,hk-wan3,480P}', '1.0'::jsonb),
           '{ratios,hk-wan3,720P}', to_jsonb(0.25 / 0.168)),
         '{ratios,hk-wan3,1080P}', to_jsonb(0.48 / 0.168)
       )::text
 WHERE key = 'YouzanWan3Pricing';

-- ---------- 4. ModelPrice：基准档 0.168 → 0.168/Price（USD 等值）----------
UPDATE options
   SET value = jsonb_set(
         value::jsonb,
         '{hk-wan3}',
         to_jsonb((0.168 / (SELECT value::numeric FROM options WHERE key = 'Price'))::double precision)
       )::text
 WHERE key = 'ModelPrice';

COMMIT;

-- ---------- 验收（三档绝对价必须精确落位）----------
-- 1) 钉死价与倍率：
--    SELECT value::jsonb#>'{fixed_prices,hk-wan3}' FROM options WHERE key='YouzanWan3Pricing';
--    期望 {"1080P":0.48,"480P":0.168,"720P":0.25}
-- 2) 三档绝对价验算（基准 × 倍率）：
--    SELECT res, round((value::jsonb->>'hk-wan3')::numeric
--                       * (select value::numeric from options where key='Price')
--                       * (select (value::jsonb#>'{ratios,hk-wan3}')::jsonb->>res)::numeric, 6)
--      FROM options, (VALUES ('480P'),('720P'),('1080P')) t(res)
--     WHERE key='YouzanWan3Pricing';
--    期望 0.168000 / 0.250000 / 0.480000
-- 3) 广场：GET /api/pricing 里 hk-wan3 的 model_price = 0.168/Price ≈ 0.0230137
-- 4) 同步任务跑完后（≤1 分钟）ModelPrice["hk-wan3"] 仍是 0.168/Price
--    （它按 FixedPrices 重算，结果与本次写入一致）
-- ⚠️ 以上全部是只读检查，不发起任何生成任务。
--
-- 回滚：
--   UPDATE options SET value = jsonb_set(value::jsonb, '{fixed_prices,hk-wan3,480P}', '0.18'::jsonb)::text
--    WHERE key='YouzanWan3Pricing';
--   UPDATE options SET value = jsonb_set(value::jsonb, '{markup,hk-wan3,480P}', '0.07'::jsonb)::text
--    WHERE key='YouzanWan3Pricing';
--   UPDATE options SET value = jsonb_set(jsonb_set(value::jsonb,'{ratios,hk-wan3,720P}',to_jsonb(0.25/0.18)),
--                                          '{ratios,hk-wan3,1080P}',to_jsonb(0.48/0.18))::text
--    WHERE key='YouzanWan3Pricing';
--   UPDATE options SET value = jsonb_set(value::jsonb, '{hk-wan3}',
--         to_jsonb((0.18/(select value::numeric from options where key='Price'))::double precision))::text
--    WHERE key='ModelPrice';
