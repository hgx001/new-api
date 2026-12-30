#!/usr/bin/env python3
"""复测 api2 文本模型首轮失败项（90s 超时，并发 2）。"""
import json
import urllib.error
import urllib.request
import subprocess

PSQL = ["sudo", "docker", "exec", "-i", "postgres", "psql", "-U", "root", "-d", "newapi_hh", "-t", "-A", "-c"]
def q(sql):
    return subprocess.run(PSQL + [sql], capture_output=True, text=True, check=True).stdout.strip()
TOKEN = "sk-" + q("SELECT key FROM tokens WHERE name='__tmp_probe_text_20261228' LIMIT 1").strip()
TOKEN2 = "sk-" + q("SELECT key FROM tokens WHERE name='__tmp_probe_text_pojia_20261228' LIMIT 1").strip()

names = ["claude-opus-4-6","qwen3.5-9b-heretic","claude-haiku-5-5","gpt-5.6-sol",
         "claude-sonnet-5","claude-opus-5-5","claude-sonnet-5-5","claude-opus-5",
         "gpt-5.6-terra","gpt-6-luna","qwen4-35b-a3b-uncensored","mimo-v2.6-pro"]
res = []
for name in names:
    t = TOKEN2 if name == "qwen3.5-9b-heretic" else TOKEN
    body = json.dumps({"model": name, "messages": [{"role": "user", "content": "hi"}],
                       "max_tokens": 8, "stream": False}).encode()
    req = urllib.request.Request("http://127.0.0.1:3000/v1/chat/completions", data=body,
        headers={"Authorization": "Bearer " + t, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=90) as r:
            data = json.loads(r.read().decode("utf-8", "replace"))
            out = (name, 200, "OK" if data.get("choices") else "NO_CHOICES")
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8", "replace")[:300]
        try:
            err = json.loads(raw).get("error", {})
            msg = err.get("message", raw) if isinstance(err, dict) else str(err)
        except Exception:
            msg = raw
        out = (name, e.code, str(msg).replace("\n", " ")[:200])
    except Exception as e:
        out = (name, 0, str(e)[:140])
    res.append(out)
    print(*out, sep=" | ", flush=True)
with open("/home/ubuntu/backup/_text_probe_retry_20261228.json", "w", encoding="utf-8") as f:
    json.dump(res, f, ensure_ascii=False, indent=1)
