#!/usr/bin/env python3
"""Mac（newapi_hh / SQLite）2026-12-28：
happywan 分组统一定价 + o-happywan 上架（按条 3/4/5）。
先备份 one-api.db，只改目标 key；插件 source 就地替换并重算 sha256。
"""
import hashlib
import json
import shutil
import sqlite3

DB = "/Users/hgx-mac/new-api-hh-mac/data/one-api.db"
SRC = "/Users/hgx-mac/_hbdvideo_new.js"
shutil.copy2(DB, DB + ".bak-happywan-20261228")

new_source = open(SRC, encoding="utf-8").read()
new_hash = hashlib.sha256(new_source.encode("utf-8")).hexdigest()

conn = sqlite3.connect(DB)
conn.row_factory = sqlite3.Row
cur = conn.cursor()

def get_opt(key):
    row = cur.execute("SELECT value FROM options WHERE key=?", (key,)).fetchone()
    return json.loads(row["value"]) if row and row["value"] else {}

def set_opt(key, obj):
    cur.execute("UPDATE options SET value=? WHERE key=?",
                (json.dumps(obj, ensure_ascii=False, separators=(",", ":")), key))

expr = get_opt("billing_setting.billing_expr")
mode = get_opt("billing_setting.billing_mode")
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
set_opt("billing_setting.billing_expr", expr)
set_opt("billing_setting.billing_mode", mode)

# channels id=4（有赞直连）
row = cur.execute("SELECT models FROM channels WHERE id=4").fetchone()
if row and row["models"]:
    tokens = [x.strip() for x in row["models"].split(",")]
    if "o-happywan" not in tokens:
        cur.execute("UPDATE channels SET models=? WHERE id=4", (",".join(tokens + ["o-happywan"]),))

# abilities：与 happywan 同分组
existing = cur.execute("SELECT DISTINCT \"group\" FROM abilities WHERE model='happywan'").fetchall()
for g in [r[0] for r in existing] or ["default", "视频模型"]:
    row = cur.execute('SELECT rowid FROM abilities WHERE model=? AND channel_id=4 AND "group"=?',
                      ("o-happywan", g)).fetchone()
    if not row:
        cur.execute('INSERT INTO abilities ("group", model, channel_id, enabled) VALUES (?,?,4,1)',
                    (g, "o-happywan"))

# 模型卡片描述与新增
cur.execute("""UPDATE models SET description=?, updated_time=CAST(strftime('%s','now') AS INTEGER)
 WHERE model_name='happywan-orbi' AND deleted_at IS NULL""",
    ('HappyWan 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.18/秒、720P ¥0.31/秒、1080P ¥0.57/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。',))
cur.execute("""UPDATE models SET description=?, updated_time=CAST(strftime('%s','now') AS INTEGER)
 WHERE model_name='z-happywan-prime' AND deleted_at IS NULL""",
    ('HappyWan Prime 视频生成，支持 480P、720P、1080P，2–45 整秒。按秒计费：480P ¥0.258/秒、720P ¥0.466/秒、1080P ¥0.869/秒；带参考视频时计费秒数 = 生成秒数 + 参考视频总秒数。',))
if not cur.execute("SELECT 1 FROM models WHERE model_name='o-happywan' AND deleted_at IS NULL").fetchone():
    cur.execute("""INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints, status,
                    sync_official, created_time, updated_time, name_rule)
                   VALUES (?,?,?,?,?,?,?,?,?,?,?)""",
        ('o-happywan',
         'HappyWan 特价自供视频生成，支持 480P、720P、1080P，2–45 整秒（默认 5 秒、缺省 480P）。按条计费：480P ¥3/条、720P ¥4/条、1080P ¥5/条，与生成时长及参考视频时长无关；支持文生、图像、视频和音频参考，最多 50 张图、10 段视频、10 段音频。',
         '', 'video', 3, '["openai-video"]', 1, 0, 0, 0, 0))

# hbdvideo 插件
cur.execute("UPDATE task_plugins SET source=?, source_hash=?, remark=coalesce(remark,'')||? WHERE id=14",
            (new_source, new_hash, ' | 2026-12-28: o-happywan 按条 3/4/5'))

conn.commit()
print("plugin hash", new_hash)
print("expr o-happywan", expr["o-happywan"])
conn.close()
