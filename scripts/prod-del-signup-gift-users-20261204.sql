-- 2026-12-04 清理当天注册并拿到「注册送 1 元」（68493 quota）赠额的账号
-- 执行范围：老机 api.heibaidao.cn（119.29.253.97:877）与新机 api2.heibaidao.cn（114.132.252.150）分别执行
-- 方式：软删（deleted_at + status=2）+ 禁用全部令牌 + 清理 Redis user:<id> 缓存
-- 复核依据：5 个账号均无 top_ups 充值记录（充值表 top_ups，0 行）
--
-- 老机命中（users.id）：75 u673945930 / 76 u678424666 / 77 u679635379 / 78 rectest1956
--   令牌：209,212(uid75) 210(uid76) 211(uid77) 234,235,236(uid78)，共 7 条
-- 新机命中（users.id）：76 shaheer12060（无令牌）

BEGIN;

-- 老机
DROP TABLE IF EXISTS bak_20261204_del_gift_users;
CREATE TABLE bak_20261204_del_gift_users AS SELECT * FROM users WHERE id IN (75, 76, 77, 78);
DROP TABLE IF EXISTS bak_20261204_del_gift_tokens;
CREATE TABLE bak_20261204_del_gift_tokens AS SELECT * FROM tokens WHERE user_id IN (75, 76, 77, 78);

UPDATE users
   SET deleted_at = now(),
       status = 2,
       remark = 'deleted 2026-12-04 signup-gift cleanup'
 WHERE id IN (75, 76, 77, 78)
   AND deleted_at IS NULL;

UPDATE tokens SET status = 2 WHERE user_id IN (75, 76, 77, 78);

COMMIT;

-- 新机（id 必须与 username 同时约束，新机 id=76 与老机 id=76 不是同一账号）
BEGIN;
DROP TABLE IF EXISTS bak_20261204_del_gift_users;
CREATE TABLE bak_20261204_del_gift_users AS
  SELECT * FROM users WHERE id = 76 AND username = 'shaheer12060';
DROP TABLE IF EXISTS bak_20261204_del_gift_tokens;
CREATE TABLE bak_20261204_del_gift_tokens AS SELECT * FROM tokens WHERE user_id = 76;

UPDATE users
   SET deleted_at = now(), status = 2, remark = 'deleted 2026-12-04 signup-gift cleanup'
 WHERE id = 76 AND username = 'shaheer12060' AND deleted_at IS NULL;

UPDATE tokens SET status = 2 WHERE user_id = 76;
COMMIT;

-- 缓存清理（两台分别执行，需 Redis 密码）：
--   redis-cli DEL user:75 user:76 user:77 user:78   -- 老机
--   redis-cli DEL user:76                            -- 新机

-- 回滚（软删可恢复；如需恢复先确认无新占用）：
--   UPDATE users SET deleted_at = NULL, status = 1, remark = NULL WHERE id IN (...);
--   UPDATE tokens SET status = 1 WHERE user_id IN (...);
--   （恢复后需 DEL user:<id> 让缓存重建）
