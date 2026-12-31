-- 2026-12-31 去掉模型广场描述里暴露上游渠道/成本/加价的片段
-- 覆盖：bblabu 图片 4 条（2.5/2.6 flare/sunburst） + happywan-m1/prime-m1/o-happywan + wan-3.0-yz + z-seedance-2.6-flash-720p-promo
-- 老机：postgres 库 new-api；api2：postgres 库 newapi_hh（脚本通用，不存在的模型 UPDATE 0 行）。
-- Mac：sqlite3 ~/new-api-hh-mac/data/one-api.db（同语义，utf8 直接 LIKE）。
-- 备份表 bak_models_desc_20261231 保存改前 description。

CREATE TABLE IF NOT EXISTS bak_models_desc_20261231 AS
  SELECT model_name, description FROM models
  WHERE description LIKE '%（上游 bblabu 人民币成本 +¥0.1）%';

INSERT INTO bak_models_desc_20261231 (model_name, description)
SELECT model_name, description FROM models
WHERE model_name IN ('happywan-m1','happywan-prime-m1','o-happywan','wan-3.0-yz','z-seedance-2.6-flash-720p-promo')
  AND model_name NOT IN (SELECT model_name FROM bak_models_desc_20261231);

-- bblabu 图片：去掉成本句
UPDATE models
SET description = REPLACE(description, '（上游 bblabu 人民币成本 +¥0.1）', '')
WHERE description LIKE '%（上游 bblabu 人民币成本 +¥0.1）%';

-- happywan-m1 / prime-m1：去掉上游名 MegaAI 与「上游每档 +¥0.05」
UPDATE models SET description = REPLACE(REPLACE(description, 'MegaAI ', ''), '（上游每档 +¥0.05）', '')
WHERE model_name IN ('happywan-m1','happywan-prime-m1');

-- o-happywan：去掉「特价自供」与「上游 3/4/5 +¥1」
UPDATE models SET description = REPLACE(REPLACE(description, 'HappyWan 特价自供视频生成', 'HappyWan 视频生成'), '（上游 3/4/5 +¥1）', '')
WHERE model_name = 'o-happywan';

-- wan-3.0-yz：去掉「有赞标准版」
UPDATE models SET description = REPLACE(description, 'Wan3.0 视频生成（有赞标准版）。', 'Wan3.0 视频生成。')
WHERE model_name = 'wan-3.0-yz';

-- seedance-2.6-flash 720p 兜底档：去掉「有赞」
UPDATE models SET description = REPLACE(description, '有赞 720P 特惠兜底档', '720P 特惠兜底档')
WHERE model_name = 'z-seedance-2.6-flash-720p-promo';

-- 核对（应无 bblabu / 人民币成本 / MegaAI / 有赞 / 上游每档 +¥）
SELECT model_name, description FROM models
WHERE description ~* '(bblabu|人民币成本|megaai|有赞|上游[^，。]*\+¥)' ORDER BY model_name;
