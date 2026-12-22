-- seedance-2-0（豆包 2.0 标准版）：放开 480p + 分档计价 0.13 / 0.25
-- 2026-12-22 用户口径（与 seedance-2.0fast 同一套设计）：
--   · 描述：支持 4–15 秒、480p / 720p；
--   · 价格：480p ¥0.13/秒、720p ¥0.25/秒（ModelPrice 只存 480p 基准，
--     720p 倍率 = 0.25/0.13 在 manwu adaptor 的 doubaoStandard720PRatio）；
--   · 执行链路：豆包官网标准版优先，提交失败兜底一次 seedance-2.0-m1（同价）；
--   · 后台开关 seedance_20_std_doubao_enabled（默认开）。
--
-- 前置：**必须先发版**（旧二进制对标准版强制 720p、显式 480p 直接 400，
-- 也不给 size 倍率 —— 先改价会让 720p 按 480p 收钱）。
--
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：bak_20261222_std_* 两张表，回滚语句在本文件末尾。

BEGIN;

-- ── 0. 备份 ────────────────────────────────────────────────────────────────
DROP TABLE IF EXISTS bak_20261222_std_models;
CREATE TABLE bak_20261222_std_models AS
  SELECT * FROM models WHERE model_name = 'seedance-2-0';

DROP TABLE IF EXISTS bak_20261222_std_modelprice;
CREATE TABLE bak_20261222_std_modelprice AS
  SELECT key, value FROM options WHERE key = 'ModelPrice';

-- ── 1. 模型卡片描述：补 480p + 新价目（名字/vendor/tags/status 不动）──
UPDATE models
SET description = 'Seedance 2.0 视频生成（标准版）。时长 4–15 秒（整数秒），分辨率 480p / 720p，画面比例支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9（不指定则跟随上游默认），最多 9 张参考图（仅图片素材），按秒计费 ¥0.13/秒（480p）、¥0.25/秒（720p）；豆包官网链路优先，提交失败自动再试一次备用链路，账单不变。',
    updated_time = floor(extract(epoch from now()))
WHERE model_name = 'seedance-2-0';

-- ── 2. 价表：标准版基准秒价 0.13/7.3 ≈ 0.017808219178082192 ──
UPDATE options
SET value = (
  value::jsonb || '{"seedance-2-0": 0.017808219178082192}'::jsonb
)::text
WHERE key = 'ModelPrice';

COMMIT;

-- ── 验收 ────────────────────────────────────────────────────────────────
-- 价表：
--   SELECT value::jsonb -> 'seedance-2-0' FROM options WHERE key = 'ModelPrice';
-- 卡片：
--   SELECT model_name, status, left(description, 60) FROM models WHERE model_name = 'seedance-2-0';
-- 广场：
--   curl -s https://api.heibaidao.cn/api/pricing | jq '.data[] | select(.model_name=="seedance-2-0")'

-- ── 回滚（先回滚镜像，再跑这段数据回滚）──────────────────────────────
-- UPDATE models SET description = 'Seedance 2.0 视频生成。时长 4–15 秒（整数秒），
--   分辨率固定 720p，按秒计费 ¥0.25/秒'
--   WHERE model_name = 'seedance-2-0';
-- UPDATE options SET value = (
--   value::jsonb || '{"seedance-2-0": 0.03424657534246575}'::jsonb
-- )::text WHERE key = 'ModelPrice';
