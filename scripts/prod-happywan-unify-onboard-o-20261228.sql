-- 2026-12-28 老机（api.heibaidao.cn / new-api）：
--   ① happywan 分组统一定价（用户口径「带 prime 的是另外一组，分开统一」）：
--      非 prime 组：happywan / happywan-orbi         → 0.18 / 0.31 / 0.57 元/秒
--      prime 组：   happywan-prime / z-happywan-prime → 0.258 / 0.466 / 0.869 元/秒
--      各自计费口径不变（是否并入参考视频秒数照旧）。
--   ② 新接入 o-happywan：上游按条 2/3/4 元 +¥1/档 → 3/4/5 元/条。
--      缺省显式 480P，ModelPrice 基准 480P = 3/7.3。
--
-- 前置：必须先发版到 70147c903（含新白名单、FixedPrices/Ratios、按条计费）。
-- 执行：sudo docker exec -i postgres psql -U root -d new-api -f /tmp/...
-- 备份：_bak_20261228_happywan_*；回滚见末尾。

\set ON_ERROR_STOP on

BEGIN;

-- ── 0. 备份 ──
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_options AS
  SELECT key, value FROM options
   WHERE key IN ('ModelPrice', 'YouzanWan3Pricing');
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_channels AS
  SELECT id, models, model_mapping FROM channels WHERE id = 17;
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_abilities AS
  SELECT * FROM abilities WHERE model = 'o-happywan';
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_models AS
  SELECT * FROM models WHERE model_name IN ('happywan','happywan-orbi','happywan-prime','z-happywan-prime','o-happywan');

-- ── 1. ModelPrice（只改两条价 + 新增一条，其余不动）──
UPDATE options
   SET value = (value::jsonb
     || '{"happywan-orbi": 0.024657534246575342, "z-happywan-prime": 0.03534246575342466, "o-happywan": 0.410958904109589}'::jsonb)::text
 WHERE key = 'ModelPrice';

-- ── 2. YouzanWan3Pricing：fixed_prices / ratios / markup 同步（jsonb 深合并）──
UPDATE options
   SET value = jsonb_set(jsonb_set(jsonb_set(value::jsonb,
     '{fixed_prices,happywan-orbi}', '{"480P":0.18,"720P":0.31,"1080P":0.57}'::jsonb),
     '{fixed_prices,z-happywan-prime}', '{"480P":0.258,"720P":0.466,"1080P":0.869}'::jsonb),
     '{fixed_prices,o-happywan}', '{"480P":3.0,"720P":4.0,"1080P":5.0}'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

UPDATE options
   SET value = jsonb_set(jsonb_set(jsonb_set(value::jsonb,
     '{ratios,happywan-orbi}', '{"480P":1.0,"720P":1.7222222222222223,"1080P":3.1666666666666665}'::jsonb),
     '{ratios,z-happywan-prime}', '{"480P":1.0,"720P":1.806201550387597,"1080P":3.3682170542635657}'::jsonb),
     '{ratios,o-happywan}', '{"480P":1.0,"720P":1.3333333333333333,"1080P":1.6666666666666667}'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

UPDATE options
   SET value = jsonb_set(jsonb_set(jsonb_set(value::jsonb,
     '{markup,happywan-orbi}', '{"480P":0.064,"720P":0.125,"1080P":0.293}'::jsonb),
     '{markup,z-happywan-prime}', '{"480P":0.102,"720P":0.232,"1080P":0.518}'::jsonb),
     '{markup,o-happywan}', '{"480P":1.0,"720P":1.0,"1080P":1.0}'::jsonb)::text
 WHERE key = 'YouzanWan3Pricing';

-- ── 3. 渠道 17：models 按逗号 token 幂等追加 ──
UPDATE channels
   SET models = models || ',o-happywan'
 WHERE id = 17
   AND (',' || models || ',') NOT LIKE '%,o-happywan,%';

-- ── 4. abilities ──
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT 'default', 'o-happywan', c.id, true, c.priority, c.weight, c.tag
  FROM channels c WHERE c.id = 17
   AND NOT EXISTS (
     SELECT 1 FROM abilities a WHERE a.model = 'o-happywan' AND a.channel_id = c.id
   );

-- ── 5. 模型卡片 ──
UPDATE models
   SET description = 'HappyWan 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.18/秒、720P ¥0.31/秒、1080P ¥0.57/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。支持文生、首尾帧与多模态参考，最多 50 张图、10 段视频、10 段音频。',
       updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'happywan-orbi' AND deleted_at IS NULL;

UPDATE models
   SET description = 'HappyWan Prime 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.258/秒、720P ¥0.466/秒、1080P ¥0.869/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。支持文生、首尾帧与多模态参考，最多 50 张图、10 段视频、10 段音频。',
       updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'z-happywan-prime' AND deleted_at IS NULL;

INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule, sort_weight)
SELECT 'o-happywan',
       'HappyWan 特价自供视频生成，支持 480P、720P、1080P，2–45 整秒（默认 5 秒、缺省 480P）。按条计费：480P ¥3/条、720P ¥4/条、1080P ¥5/条，与生成时长及参考视频时长无关；支持文生、图像、视频和音频参考，最多 50 张图、10 段视频、10 段音频。',
       '', 'video', 3, '["openai-video"]', 1, 0,
       EXTRACT(EPOCH FROM NOW())::bigint, EXTRACT(EPOCH FROM NOW())::bigint, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'o-happywan' AND deleted_at IS NULL);

COMMIT;

-- ── 验收 ──
-- SELECT value::jsonb->'happywan-orbi', value::jsonb->'z-happywan-prime', value::jsonb->'o-happywan' FROM options WHERE key='ModelPrice';
-- SELECT value::jsonb->'fixed_prices'->'o-happywan', value::jsonb->'ratios'->'o-happywan' FROM options WHERE key='YouzanWan3Pricing';
-- SELECT "group", model, channel_id, enabled FROM abilities WHERE model='o-happywan';
-- curl -s http://127.0.0.1:3000/api/pricing | jq '.data[]|select(.model_name|test("happywan"))|{model_name,model_price,model_ratio,completion_ratio}'

-- ── 回滚（先回滚二进制，再还原 options）──
-- UPDATE options o SET value = b.value FROM _bak_20261228_happywan_options b WHERE o.key = b.key;
-- DELETE FROM abilities WHERE model = 'o-happywan';
-- DELETE FROM models WHERE model_name = 'o-happywan';
-- UPDATE channels SET models = replace(models, ',o-happywan', '') WHERE id = 17;
