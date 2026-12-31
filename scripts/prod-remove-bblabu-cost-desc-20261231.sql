-- 2026-12-31 去掉模型广场里暴露上游渠道与成本的描述片段
-- 「（上游 bblabu 人民币成本 +¥0.1）」出现在新上架的 bblabu 图片模型描述中。
-- 老机：postgres 库 new-api；api2：postgres 库 newapi_hh（脚本通用）。
-- Mac：sqlite3 ~/new-api-hh-mac/data/one-api.db（同语义，utf8 直接 LIKE）。

CREATE TABLE IF NOT EXISTS bak_models_desc_20261231 AS
  SELECT model_name, description FROM models
  WHERE description LIKE '%（上游 bblabu 人民币成本 +¥0.1）%';

UPDATE models
SET description = REPLACE(description, '（上游 bblabu 人民币成本 +¥0.1）', '')
WHERE description LIKE '%（上游 bblabu 人民币成本 +¥0.1）%';

-- 核对（应无 bblabu / 人民币成本 字样）
SELECT model_name, description FROM models WHERE description LIKE '%bblabu%';
