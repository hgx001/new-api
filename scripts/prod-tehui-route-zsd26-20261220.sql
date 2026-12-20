-- ---------------------------------------------------------------------------
-- 促销族母本 seedance2.5-特惠 全量改派 z-seedance-2.6（2026-12-20 用户口径）
--
-- 口径：2.5 特惠全部路由到 z-seedance-2.6，不路由豆包；兜底也不再选客美 tj /
-- 有赞 hk-wan3。
--
-- 前置：**必须先发支持 z-seedance-2.6 常驻目标的二进制**再跑本脚本；旧二进制的
-- 常驻目标校验会落进客美默认分支（画幅/首尾帧/时长下限闸门不同）。
--
-- 只对老机 api.heibaidao.cn 执行（api2 是 hh 产品线，不得执行本脚本）。
-- 幂等，可重复执行；备份表只保留第一次快照。
--
-- 改动：
--   1) source_overrides["seedance2.5-特惠"].seconds_rule_enabled = false  （停规则一豆包 2.5）
--   2) source_overrides["seedance2.5-特惠"].short_rule_enabled   = false  （停规则六豆包 Fast / 自营短档）
--   3) source_overrides["seedance2.5-特惠"].promo_resident_model = "z-seedance-2.6"
--   4) promo_short_own_enabled = false
--   规则二/三/七/九的按源覆盖仍为 false；规则八 total fallback 保持关闭。
-- 改完等 SyncOptions（60s）生效，无需重启容器。
-- ---------------------------------------------------------------------------

BEGIN;

CREATE TABLE IF NOT EXISTS bak_20261220_tehui_zsd26_option AS
SELECT * FROM options WHERE key = 'Seedance25TeHuiRoute30s';

UPDATE options
   SET value = (
         value::jsonb
         || jsonb_build_object('promo_short_own_enabled', false)
         || jsonb_build_object(
              'source_overrides',
              jsonb_set(
                coalesce(value::jsonb -> 'source_overrides', '{}'::jsonb),
                '{seedance2.5-特惠}',
                coalesce(value::jsonb -> 'source_overrides' -> 'seedance2.5-特惠', '{}'::jsonb)
                  || jsonb_build_object(
                       'seconds_rule_enabled', false,
                       'short_rule_enabled',   false,
                       'promo_resident_model', 'z-seedance-2.6'
                     )
              )
            )
         || jsonb_build_object('updated_at', floor(extract(epoch FROM now()))::bigint)
       )::text
 WHERE key = 'Seedance25TeHuiRoute30s';

COMMIT;

-- 自检
SELECT value::jsonb -> 'source_overrides' -> 'seedance2.5-特惠' AS tehui_override,
       value::jsonb ->> 'promo_short_own_enabled' AS promo_short_own_enabled
  FROM options WHERE key = 'Seedance25TeHuiRoute30s';

-- 回滚：
-- UPDATE options SET value = (SELECT value FROM bak_20261220_tehui_zsd26_option)
--  WHERE key = 'Seedance25TeHuiRoute30s';
