-- 2026-12-06 新机 api2：给漫屋 ch20 补 seedance-2-5 路由
--
-- 背景：T3-flash / T5 → 豆包（seedance-2-5）改派上线时发现新机没有这个模型，
-- 中间件会在改派前探到「目标无渠道」而放行原链路 —— 开关在 api2 打开也
-- 一单都送不出去，且没有任何报错。老机 ch20 本来就有，无需改动。
--
-- 备份表（执行前已在库）：
--   bak_20261206_ch20_abilities   abilities WHERE channel_id=20 全量
--   bak_20261206_ch20_channels    channels   id=20 的 models 原值
--
-- 回滚：
--   DELETE FROM abilities WHERE "group"='default' AND model='seedance-2-5' AND channel_id=20;
--   UPDATE channels SET models = (SELECT models FROM bak_20261206_ch20_channels WHERE id=20)
--    WHERE id=20;

BEGIN;

-- 1) 路由：group×model×channel_id 一行。参数与 ch20 既有行一致（weight 1 / priority 0）。
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'seedance-2-5', 20, true, 0, 1, ''
WHERE NOT EXISTS (
    SELECT 1 FROM abilities
     WHERE "group" = 'default' AND model = 'seedance-2-5' AND channel_id = 20
);

-- 2) 渠道模型清单：直接改 channels.models **不会**同步 abilities，
--    两处必须成对改（abilities 决定路由，channels.models 决定渠道自检与后台展示）。
UPDATE channels
   SET models = models || ',seedance-2-5'
 WHERE id = 20
   AND (',' || models || ',') NOT LIKE '%,seedance-2-5,%';

COMMIT;

-- 验收：
--   SELECT model, enabled FROM abilities WHERE channel_id = 20 AND model LIKE 'seedance-2-%';
--   → 应包含 seedance-2-5（enabled=t）
--   MEMORY_CACHE_ENABLED=true 下 SyncChannelCache 每 60s 重建路由，等 60s 再验。
