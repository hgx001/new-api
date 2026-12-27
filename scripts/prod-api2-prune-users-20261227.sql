-- api2（newapi_hh）2026-12-27：仅保留 admin(id=1) 与 zhangli(id=1000170)，
-- 删除其余 2056 个用户（含 2 个二级管理员 cceng88 / wcsan）及其令牌/登录凭据，
-- 让他们无法登录或使用 API。历史日志/账单保留用于对账。
--
-- 执行：sudo docker exec -i postgres psql -U root -d newapi_hh -f /tmp/...
-- ⚠️ 删库后需清 Redis 的 token:* / user:* 缓存（见脚本末尾说明）。

\set ON_ERROR_STOP on

BEGIN;

-- ── 0. 全量备份（可回滚）──
CREATE TABLE IF NOT EXISTS _bak_20261227_prune_users AS SELECT * FROM users;
CREATE TABLE IF NOT EXISTS _bak_20261227_prune_tokens AS SELECT * FROM tokens;
CREATE TABLE IF NOT EXISTS _bak_20261227_prune_user_access_tokens AS SELECT * FROM user_access_tokens;
CREATE TABLE IF NOT EXISTS _bak_20261227_prune_user_sessions AS SELECT * FROM user_sessions;

-- ── 1. 删令牌 / 登录凭据 ──
DELETE FROM tokens                 WHERE user_id NOT IN (1, 1000170);
DELETE FROM user_access_tokens     WHERE user_id NOT IN (1, 1000170);
DELETE FROM user_sessions          WHERE user_id NOT IN (1, 1000170);
DELETE FROM two_fas                WHERE user_id NOT IN (1, 1000170);
DELETE FROM two_fa_backup_codes    WHERE user_id NOT IN (1, 1000170);
DELETE FROM passkey_credentials    WHERE user_id NOT IN (1, 1000170);
DELETE FROM auth_flows             WHERE user_id NOT IN (1, 1000170);
DELETE FROM external_identity_claims WHERE user_id NOT IN (1, 1000170);
DELETE FROM user_oauth_bindings    WHERE user_id NOT IN (1, 1000170);

-- ── 2. 删用户 ──
DELETE FROM users WHERE id NOT IN (1, 1000170);

COMMIT;

-- ── 验收 ──
-- SELECT id, username, role, status FROM users ORDER BY id;         -- 应仅 2 行
-- SELECT count(*) FROM tokens;                                      -- 应仅剩 admin/zhangli 的令牌
