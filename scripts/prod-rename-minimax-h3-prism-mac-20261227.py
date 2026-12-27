#!/usr/bin/env python3
"""Mac (hh 版 SQLite) 2026-12-27：minimax_h3_prism → minimax_h3 对外改名。

只改 key/字符串，不改任何价格数值；插件 source 在 Mac 当前版本上就地替换并重算
sha256（source_hash），不拷贝 api2 的插件或价格。
"""
import hashlib
import json
import shutil
import sqlite3
import sys

DB = "/Users/hgx-mac/new-api-hh-mac/data/one-api.db"
OLD, NEW = "minimax_h3_prism", "minimax_h3"

conn = sqlite3.connect(DB)
conn.row_factory = sqlite3.Row
cur = conn.cursor()

# 0. 备份（含 -wal/-shm 状态检查）
for suffix in ("", "-wal", "-shm"):
    src = DB + suffix
    try:
        shutil.copy2(src, src + ".bak-rename-h3-20261227")
    except FileNotFoundError:
        pass

# 1. channels.models 完整 token 替换
for row in cur.execute("SELECT id, models FROM channels WHERE models IS NOT NULL").fetchall():
    tokens = [x.strip() for x in row["models"].split(",")]
    if OLD in tokens:
        out = [NEW if x == OLD else x for x in tokens]
        cur.execute("UPDATE channels SET models = ? WHERE id = ?", (",".join(out), row["id"]))
        print("channels", row["id"], "renamed")

# 2. abilities：改名（冲突则合并 enabled 后删旧行）
rows = cur.execute("SELECT rowid, * FROM abilities WHERE model = ?", (OLD,)).fetchall()
for r in rows:
    exists = cur.execute(
        'SELECT rowid FROM abilities WHERE model = ? AND channel_id = ? AND "group" = ?',
        (NEW, r["channel_id"], r["group"]),
    ).fetchone()
    if exists:
        if r["enabled"]:
            cur.execute("UPDATE abilities SET enabled = 1 WHERE rowid = ?", (exists["rowid"],))
        cur.execute("DELETE FROM abilities WHERE rowid = ?", (r["rowid"],))
    else:
        cur.execute("UPDATE abilities SET model = ? WHERE rowid = ?", (NEW, r["rowid"]))
print("abilities", len(rows), "renamed")

# 3. 模型卡片
cur.execute("UPDATE models SET model_name = ? WHERE model_name = ?", (NEW, OLD))
print("models", cur.rowcount, "renamed")

# 4. options：JSON key 改名，值一字不动
for key in ("billing_setting.billing_expr", "billing_setting.billing_mode", "canvas_models"):
    row = cur.execute("SELECT value FROM options WHERE key = ?", (key,)).fetchone()
    if not row or not row["value"]:
        continue
    try:
        obj = json.loads(row["value"])
    except Exception:
        continue
    changed = False
    if isinstance(obj, dict):
        if OLD in obj and NEW not in obj:
            obj[NEW] = obj.pop(OLD)
            changed = True
        # canvas_models.entries 里的 model 字段
        if isinstance(obj.get("entries"), list):
            for e in obj["entries"]:
                if isinstance(e, dict) and e.get("model") == OLD:
                    e["model"] = NEW
                    changed = True
    if changed:
        cur.execute("UPDATE options SET value = ? WHERE key = ?",
                    (json.dumps(obj, ensure_ascii=False, separators=(",", ":")), key))
        print("options", key, "key renamed (values untouched)")

# 5. task_plugins：Mac 当前 source 就地替换 + 重算 sha256
for row in cur.execute("SELECT id, source, source_hash, remark FROM task_plugins").fetchall():
    src = row["source"] or ""
    if OLD not in src:
        continue
    new_src = src.replace(OLD, NEW)
    new_hash = hashlib.sha256(new_src.encode("utf-8")).hexdigest()
    new_remark = (row["remark"] or "").replace(OLD, NEW)
    cur.execute("UPDATE task_plugins SET source = ?, source_hash = ?, remark = ? WHERE id = ?",
                (new_src, new_hash, new_remark, row["id"]))
    print("task_plugins", row["id"], "hash", row["source_hash"][:8], "->", new_hash[:8])

conn.commit()

# 验收
print("=== verify ===")
for row in cur.execute("SELECT id, models FROM channels WHERE models LIKE '%minimax_h3%'"):
    print("channel", row["id"], row["models"])
for row in cur.execute('SELECT "group", model, channel_id, enabled FROM abilities WHERE model LIKE "%minimax_h3%"'):
    print("ability", tuple(row))
for row in cur.execute("SELECT model_name, status FROM models WHERE model_name LIKE '%minimax_h3%'"):
    print("model", tuple(row))
for row in cur.execute("SELECT key, value FROM options WHERE value LIKE '%minimax_h3_prism%'"):
    print("LEFTOVER option", row["key"], file=sys.stderr)
for row in cur.execute("SELECT id, source_hash FROM task_plugins WHERE source LIKE '%minimax_h3_prism%'"):
    print("LEFTOVER plugin", row["id"], file=sys.stderr)
conn.close()
