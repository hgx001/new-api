-- 2026-12-30 api2（newapi_hh）：下线两轮实测均不可用的 12 个文本模型
-- 探测方式：POST /v1/chat/completions，{"messages":[{"role":"user","content":"hi"}],"max_tokens":8}
-- 两轮均失败（超时 / 上游 404 / 500 / 502 / 503 / 无可用渠道）。
-- 只下线这 12 个；其余 28 个文本模型两轮均 200 正常，保持不动。
-- 备份：_bak_20261230_offline_text_*；回滚见末尾。

\set ON_ERROR_STOP on

BEGIN;

CREATE TABLE IF NOT EXISTS _bak_20261230_offline_text_abilities AS
  SELECT * FROM abilities
   WHERE model IN ('claude-opus-4-6','qwen3.5-9b-heretic','claude-haiku-5-5','gpt-5.6-sol',
                   'claude-sonnet-5','claude-opus-5-5','claude-sonnet-5-5','claude-opus-5',
                   'gpt-5.6-terra','gpt-6-luna','qwen4-35b-a3b-uncensored','mimo-v2.6-pro');
CREATE TABLE IF NOT EXISTS _bak_20261230_offline_text_channels AS
  SELECT id, models FROM channels;
CREATE TABLE IF NOT EXISTS _bak_20261230_offline_text_models AS
  SELECT * FROM models
   WHERE model_name IN ('qwen3.5-9b-heretic','mimo-v2.6-pro');

-- 1) 路由层：全部 abilities 置 disabled（与站上既有下线模型口径一致）
UPDATE abilities SET enabled = false
 WHERE model IN ('claude-opus-4-6','qwen3.5-9b-heretic','claude-haiku-5-5','gpt-5.6-sol',
                 'claude-sonnet-5','claude-opus-5-5','claude-sonnet-5-5','claude-opus-5',
                 'gpt-5.6-terra','gpt-6-luna','qwen4-35b-a3b-uncensored','mimo-v2.6-pro')
   AND enabled = true;

-- 2) 渠道 models 清单按逗号 token 精确移除（避免误伤子串）
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-opus-4-6'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-opus-4-6,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'qwen3.5-9b-heretic'), ',')
 WHERE (',' || models || ',') LIKE '%,qwen3.5-9b-heretic,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-haiku-5-5'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-haiku-5-5,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'gpt-5.6-sol'), ',')
 WHERE (',' || models || ',') LIKE '%,gpt-5.6-sol,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-sonnet-5'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-sonnet-5,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-opus-5-5'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-opus-5-5,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-sonnet-5-5'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-sonnet-5-5,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'claude-opus-5'), ',')
 WHERE (',' || models || ',') LIKE '%,claude-opus-5,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'gpt-5.6-terra'), ',')
 WHERE (',' || models || ',') LIKE '%,gpt-5.6-terra,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'gpt-6-luna'), ',')
 WHERE (',' || models || ',') LIKE '%,gpt-6-luna,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'qwen4-35b-a3b-uncensored'), ',')
 WHERE (',' || models || ',') LIKE '%,qwen4-35b-a3b-uncensored,%';
UPDATE channels
   SET models = array_to_string(
        array_remove(string_to_array(models, ','), 'mimo-v2.6-pro'), ',')
 WHERE (',' || models || ',') LIKE '%,mimo-v2.6-pro,%';

-- 3) 模型卡片下架（仅这两件有卡片）
UPDATE models SET status = 0
 WHERE model_name IN ('qwen3.5-9b-heretic','mimo-v2.6-pro') AND deleted_at IS NULL;

-- 4) 清理探测临时 token
DELETE FROM tokens WHERE name IN ('__tmp_probe_text_20261228','__tmp_probe_text_pojia_20261228');

COMMIT;

-- 验收
-- SELECT count(*) FROM abilities WHERE enabled;
-- curl -s http://127.0.0.1:3000/api/pricing | python3 -c "import sys,json; d=json.load(sys.stdin); print(len(d['data']))"

-- 回滚（ abilities + channels.models + 卡片；billing_expr 从未删，无需还原）：
-- UPDATE abilities a SET enabled = b.enabled FROM _bak_20261230_offline_text_abilities b
--  WHERE a.model = b.model AND a."group" = b."group" AND a.channel_id = b.channel_id;
-- UPDATE channels c SET models = b.models FROM _bak_20261230_offline_text_channels b WHERE c.id = b.id;
-- UPDATE models m SET status = b.status FROM _bak_20261230_offline_text_models b WHERE m.model_name = b.model_name;
