-- ---------------------------------------------------------------------------
-- wan3.0-video-px 接入 + 促销族常驻目标切换（2026-12-05）
--
-- 背景：有赞新上 wan3.0-video-px（「WAN3限量（额度每天 9 点刷新）」），按条
-- 计费（480P ¥3 / 720P ¥3.5 / 1080P ¥4.5 每条、与时长无关）。同样 720P/30 秒，
-- hk-wan3 按秒是 ¥6.3、px 只要 ¥3.5，所以把 `seedance2.5-特惠` 的常驻执行链路
-- 从 hk-wan3 换成 px（用户 2026-12-05 口径）。
--
-- 前置：**必须先上支持 px 的二进制的版本（≥ b00d1286b）**再跑本脚本。
-- 旧二进制不认识 px 的按条契约，会把 duration/size 塞进 px 请求。
--
-- 双机执行（老机 api.heibaidao.cn / 新机 api2.heibaidao.cn 各自独立 DB），
-- 幂等：可重复执行。
--
-- 不设 ModelPrice：px 只做常驻内部链路，`ListModels` 会按 HasModelBillingConfig
-- 过滤掉它，直接调用在价格阶段 400。改完等 SyncChannelCache / SyncOptions 的
-- 60 秒周期生效，不用重启容器。
-- ---------------------------------------------------------------------------

BEGIN;

-- 1) 渠道 17（有赞 Wan3）的模型列表追加 px
UPDATE channels
   SET models = models || ',wan3.0-video-px'
 WHERE id = 17
   AND models NOT LIKE '%wan3.0-video-px%';

-- 2) 路由表 abilities 追加 px：镜像同渠道 hk-wan3 行的 group/priority/weight/tag
--    （group 必须是客户实际使用的 `default`，否则常驻改派前的
--     channelAvailabilityProbe 会判成「目标无可用渠道」而不改派）
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT a."group", 'wan3.0-video-px', a.channel_id, true, a.priority, a.weight, a.tag
  FROM abilities a
 WHERE a.model = 'hk-wan3'
   AND a.channel_id = 17
   AND NOT EXISTS (
       SELECT 1 FROM abilities b
        WHERE b.model = 'wan3.0-video-px' AND b.channel_id = 17
   );

-- 3) 特惠常驻执行链路：hk-wan3 -> wan3.0-video-px
--    只改 source_overrides 里这一个字段，其它规则（规则一/六、自营短档、
--    failover 等）原样不动。
UPDATE options
   SET value = jsonb_set(
                 jsonb_set(
                   value::jsonb,
                   '{source_overrides,seedance2.5-特惠,promo_resident_model}',
                   '"wan3.0-video-px"'
                 ),
                 '{updated_at}',
                 to_jsonb(floor(extract(epoch FROM now()))::bigint)
               )::text
 WHERE key = 'Seedance25TeHuiRoute30s';

COMMIT;

-- 自检
SELECT models FROM channels WHERE id = 17;
SELECT model, channel_id, "group", enabled, priority, weight, tag
  FROM abilities WHERE channel_id = 17 ORDER BY model;
SELECT value::jsonb -> 'source_overrides' -> 'seedance2.5-特惠' ->> 'promo_resident_model' AS resident
  FROM options WHERE key = 'Seedance25TeHuiRoute30s';
