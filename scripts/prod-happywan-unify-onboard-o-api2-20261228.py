#!/usr/bin/env python3
"""api2（newapi_hh / PostgreSQL）2026-12-28：
happywan 分组统一定价 + o-happywan 上架（按条 3/4/5）。
仅改 key / 价格值，先备份；插件 source 就地替换并重算 sha256。
"""
import hashlib
import json
import subprocess

SRC = "/home/ubuntu/backup/_hbdvideo_new.js"
new_source = open(SRC, encoding="utf-8").read()
new_hash = hashlib.sha256(new_source.encode("utf-8")).hexdigest()

def psql(sql):
    r = subprocess.run(
        ["sudo", "docker", "exec", "-i", "postgres", "psql", "-U", "root", "-d", "newapi_hh",
         "-v", "ON_ERROR_STOP=1", "-t", "-A", "-c", sql],
        capture_output=True, text=True, check=True)
    return r.stdout.strip()

# 备份
psql("""
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_options AS
  SELECT key, value FROM options WHERE key IN
    ('billing_setting.billing_expr','billing_setting.billing_mode');
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_channels AS
  SELECT id, models FROM channels WHERE id = 175;
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_abilities AS
  SELECT * FROM abilities WHERE model = 'o-happywan';
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_models AS
  SELECT * FROM models WHERE model_name = 'o-happywan';
CREATE TABLE IF NOT EXISTS _bak_20261228_happywan_plugin AS
  SELECT id, source, source_hash, remark FROM task_plugins WHERE id = 14;
""")

# 1) billing_expr / billing_mode
expr = json.loads(psql("SELECT value FROM options WHERE key='billing_setting.billing_expr'"))
mode = json.loads(psql("SELECT value FROM options WHERE key='billing_setting.billing_mode'"))
expr["happywan-orbi"] = ('u("resolution") == "480P" ? tier("480P", u("n") * 0 + u("seconds") * 0.0246575342466)'
                         ' : u("resolution") == "720P" ? tier("720P", u("n") * 0 + u("seconds") * 0.0424657534247)'
                         ' : tier("1080P", u("n") * 0 + u("seconds") * 0.0780821917808)')
expr["z-happywan-prime"] = ('u("resolution") == "480P" ? tier("480P", u("n") * 0 + u("seconds") * 0.0353424657534)'
                            ' : u("resolution") == "720P" ? tier("720P", u("n") * 0 + u("seconds") * 0.0638356164384)'
                            ' : tier("1080P", u("n") * 0 + u("seconds") * 0.11904109589)')
expr["o-happywan"] = ('u("resolution") == "480P" ? tier("480P", 0.410958904109589)'
                      ' : u("resolution") == "720P" ? tier("720P", 0.547945205479452)'
                      ' : tier("1080P", 0.684931506849315)')
mode["o-happywan"] = "tiered_expr"

for key, obj in (("billing_setting.billing_expr", expr), ("billing_setting.billing_mode", mode)):
    payload = json.dumps(obj, ensure_ascii=False, separators=(",", ":"))
    # 用 psql 参数化传值避免转义问题：通过临时文件 + \copy 不现实，改用 base64 传入
    import base64
    b64 = base64.b64encode(payload.encode("utf-8")).decode("ascii")
    psql(f"UPDATE options SET value = convert_from(decode('{b64}','base64'),'UTF8') WHERE key='{key}'")
print("expr/mode updated")

# 2) 渠道 175 / abilities / 卡片
psql("""
UPDATE channels SET models = models || ',o-happywan'
 WHERE id = 175 AND (',' || models || ',') NOT LIKE '%,o-happywan,%';
INSERT INTO abilities ("group", model, channel_id, enabled, priority, weight, tag)
SELECT g, 'o-happywan', 175, true, 0, 0, ''
  FROM (VALUES ('default'), ('视频模型')) AS t(g)
 WHERE NOT EXISTS (
   SELECT 1 FROM abilities a WHERE a.model='o-happywan' AND a.channel_id=175 AND a."group"=g);
UPDATE models SET description = 'HappyWan 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.18/秒、720P ¥0.31/秒、1080P ¥0.57/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。',
       updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'happywan-orbi' AND deleted_at IS NULL;
UPDATE models SET description = 'HappyWan Prime 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.258/秒、720P ¥0.466/秒、1080P ¥0.869/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。',
       updated_time = EXTRACT(EPOCH FROM NOW())::bigint
 WHERE model_name = 'z-happywan-prime' AND deleted_at IS NULL;
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule)
SELECT 'o-happywan',
       'HappyWan 特价自供视频生成，支持 480P、720P、1080P，2–45 整秒（默认 5 秒、缺省 480P）。按条计费：480P ¥3/条、720P ¥4/条、1080P ¥5/条，与生成时长及参考视频时长无关；支持文生、图像、视频和音频参考，最多 50 张图、10 段视频、10 段音频。',
       '', 'video', 3, '["openai-video"]', 1, 0,
       EXTRACT(EPOCH FROM NOW())::bigint, EXTRACT(EPOCH FROM NOW())::bigint, 0
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name='o-happywan' AND deleted_at IS NULL);
""")

# 3) hbdvideo 插件 source + hash（base64 传入）
import base64
b64 = base64.b64encode(new_source.encode("utf-8")).decode("ascii")
psql(f"""UPDATE task_plugins
   SET source = convert_from(decode('{b64}','base64'),'UTF8'),
       source_hash = '{new_hash}',
       remark = coalesce(remark,'') || ' | 2026-12-28: o-happywan 按条 3/4/5'
 WHERE id = 14""")
print("plugin updated hash", new_hash)
print("verify expr:", psql("SELECT value::jsonb->'o-happywan', value::jsonb->'happywan-orbi' FROM options WHERE key='billing_setting.billing_expr'")[:200])
