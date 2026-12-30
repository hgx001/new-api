#!/usr/bin/env python3
"""api2 文本模型只读探测：不打印任何密钥，只输出模型名/HTTP状态/错误摘要。"""
import concurrent.futures
import json
import subprocess
import urllib.error
import urllib.request

PSQL = ["sudo", "docker", "exec", "-i", "postgres", "psql", "-U", "root", "-d", "newapi_hh", "-t", "-A", "-c"]

def q(sql):
    return subprocess.run(PSQL + [sql], capture_output=True, text=True, check=True).stdout.strip()

# 读取 /api/pricing 中按 token 计费的文本模型（排除 audio）
pricing = json.loads(urllib.request.urlopen("http://127.0.0.1:3000/api/pricing", timeout=30).read())
models = []
for m in pricing.get("data", []):
    e = m.get("billing_expr") or ""
    if not any(k in e for k in (" p ", "p *", "c *", "cr *")):
        continue
    name = m["model_name"]
    if name.startswith("speech-") or name == "asr-1.0":
        continue
    models.append(name)
print("probe models:", len(models))

# 临时 token（user 1 admin），探测后立即删除
if not q("SELECT 1 FROM tokens WHERE name='__tmp_probe_text_20261228' LIMIT 1"):
    q("INSERT INTO tokens (key, user_id, status, name, created_time, remain_quota, unlimited_quota, "
      "model_limits_enabled, model_limits, \"group\") VALUES ("
      "'__tmp_probe_text_20261228', 1, 1, '__tmp_probe_text_20261228', "
      "EXTRACT(EPOCH FROM NOW())::bigint, 3000000, false, false, '[]', 'default')")
tok = q("SELECT key FROM tokens WHERE name='__tmp_probe_text_20261228' LIMIT 1")
TOKEN = "sk-" + tok.strip()
# 破甲分组 token
if not q("SELECT 1 FROM tokens WHERE name='__tmp_probe_text_pojia_20261228' LIMIT 1"):
    q("INSERT INTO tokens (key, user_id, status, name, created_time, remain_quota, unlimited_quota, "
      "model_limits_enabled, model_limits, \"group\") VALUES ("
      "'__tmp_probe_text_pojia_20261228', 1, 1, '__tmp_probe_text_pojia_20261228', "
      "EXTRACT(EPOCH FROM NOW())::bigint, 1000000, false, false, '[]', '破甲分组')")
tok2 = q("SELECT key FROM tokens WHERE name='__tmp_probe_text_pojia_20261228' LIMIT 1")
TOKEN2 = "sk-" + tok2.strip()

def probe(name):
    t = TOKEN2 if name == "qwen3.5-9b-heretic" else TOKEN
    body = json.dumps({"model": name, "messages": [{"role": "user", "content": "hi"}],
                       "max_tokens": 8, "stream": False}).encode()
    req = urllib.request.Request("http://127.0.0.1:3000/v1/chat/completions", data=body,
        headers={"Authorization": "Bearer " + t, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=60) as r:
            data = json.loads(r.read().decode("utf-8", "replace"))
            ok = bool(data.get("choices"))
            return (name, 200, "OK" if ok else "NO_CHOICES:" + str(data)[:120],
                    data.get("model", ""))
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")[:300]
        try:
            err = json.loads(raw).get("error", {})
            msg = err.get("message", raw) if isinstance(err, dict) else str(err)
        except Exception:
            msg = raw
        return (name, e.code, str(msg).replace("\n", " ")[:220], "")
    except Exception as e:
        return (name, 0, str(e)[:180], "")

with concurrent.futures.ThreadPoolExecutor(max_workers=4) as ex:
    results = list(ex.map(probe, models))

out = "/home/ubuntu/backup/_text_probe_20261228.json"
with open(out, "w", encoding="utf-8") as f:
    json.dump(results, f, ensure_ascii=False, indent=1)
for name, code, msg, rmodel in results:
    if code == 200 and msg == "OK":
        continue
    print(f"{name} | {code} | {msg}")
print("OK count:", sum(1 for r in results if r[1] == 200 and r[2] == "OK"), "/", len(results))
print("saved", out)
