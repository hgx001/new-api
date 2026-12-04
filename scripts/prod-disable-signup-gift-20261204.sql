-- 2026-12-04 取消「注册送一元」活动（老机 api.heibaidao.cn + 新机 api2.heibaidao.cn）
--
-- 背景：注册赠送共三条发钱路径，均为 68493 quota（68493 / 500000 × 7.3 = ¥1.00）：
--   QuotaForNewUser  = 68493  注册直接送 ¥1（近 30 天：老机 25 人 / 新机 23 人）
--   QuotaForInvitee  = 68493  注册时填邀请码再送 ¥1（老机 6 次 / 新机 4 次）——「注册白拿钱」的后门
--   QuotaForInviter  = 68493  邀请人佣金 ¥1（老机 6 次 / 新机 4 次）
-- 用户 2026-12-04 决定三条全关。
--
-- 影响面：user.go 的 Insert / InsertWithTx / FinalizeOAuthUserCreation 全部读
-- common.* 内存变量，且在 `> 0` 判断下才记账，所以置 0 后普通注册、OAuth 注册、
-- 邀请码三条路径同时失效；已注册用户的余额不受影响，历史记录不追溯。
--
-- 执行方式（两台各执行一次）：
--   老机：sudo docker exec -i postgres psql -U root -d new-api < prod-disable-signup-gift-20261204.sql
--   新机：docker exec -i postgres psql -U root -d "new-api" < prod-disable-signup-gift-20261204.sql
--
-- 已执行结果（2026-12-04 15:10 前后，两台一致）：
--   备份表 bak_20261204_quota_gift：3 行
--   options 三项 value = '0'
--   容器重启后经 GET /api/option/（内存 OptionMap）校验：三项均 0
--
-- ⚠️ 改库不会自动生效：common.QuotaForNewUser 等只在启动时 InitOptionMap() 读库，
--    没有定时同步。改完必须重启 new-api 容器（或走 /api/option/ 的 UpdateOption 接口）。
--
-- 恢复活动：把三项值从备份表写回并重启容器
--   update options o set value = b.value from bak_20261204_quota_gift b where o.key = b.key;

\pset pager off

drop table if exists bak_20261204_quota_gift;
create table bak_20261204_quota_gift as
  select * from options
  where key in ('QuotaForNewUser', 'QuotaForInvitee', 'QuotaForInviter');

update options set value = '0'
  where key in ('QuotaForNewUser', 'QuotaForInvitee', 'QuotaForInviter');

select key, value from options
  where key in ('QuotaForNewUser', 'QuotaForInvitee', 'QuotaForInviter')
  order by key;
