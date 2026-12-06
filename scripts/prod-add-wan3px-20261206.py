#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""2026-12-06（双机通用）：wan3.0-video-px 上架数据面。

1. ModelPrice 加 wan3.0-video-px = 0.6164383561643836（¥4.5/条）。
   必须走 admin 接口：options 表 + 进程内缓存要同时落，直改 DB 要重启才生效。
2. YouzanWan3Pricing 合并三个键（fixed_prices / ratios / markup 各加 px 条目）：
   fixed_prices 钉死 {"720P": 4.5}，之后同步任务每次都用它覆盖上游成本价；
   markup 保底 {"720P": 1.0}（拿掉 fixed_prices 也不跳档）；ratios 兜底 {"720P": 1.0}。
   ⚠️ UpdateFromJSONString 对非空字段整体替换——必须带全现有条目，不能只发 px。
3. models 表插入上架行（status=1、vendor 9、tags video），带备份表与幂等。

只打印涉及键的差异，不打印其它 option（含密钥类字段）。
"""
import json
import subprocess
import sys
import urllib.request

BASE = "http://127.0.0.1:3000"
PX = "wan3.0-video-px"
PX_PRICE_USD = 0.6164383561643836  # = 4.5 / 7.3

DESCRIPTION = (
    "Wan3.0 视频生成（固定 720P 按条计费）。售价 ¥4.50/条，不随时长、画幅变化；"
    "输出固定 720P（显式传 480P / 1080P 会被拒绝）。时长 2-30 整数秒可选（不传默认 5 秒）。"
    "画幅支持 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / adaptive（不传默认 16:9）。"
    "支持文生视频、首帧控制与多素材参考：参考图最多 10、参考视频最多 5、参考音频最多 5"
    "（合计 ≤20，均须公网 http(s) URL）。成片带音轨。"
    "上游额度每天 9 点刷新，额度售罄时段可能拒单。"
)

row = subprocess.check_output(
    ["sudo", "docker", "exec", "-i", "postgres", "psql", "-U", "root", "-d", "new-api", "-tAc",
     "SELECT id || ' ' || access_token FROM users WHERE role=100 "
     "AND access_token IS NOT NULL AND access_token <> '' ORDER BY id LIMIT 1"],
    text=True,
).strip()
uid, token = row.split(" ", 1)
headers = {
    "Authorization": "Bearer " + token,
    "New-Api-User": uid,
    "Content-Type": "application/json",
}


def call(method, path, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode())


def get_option(key):
    for item in call("GET", "/api/option/")["data"]:
        if item.get("key") == key:
            return item.get("value")
    return None


def put_option(key, value):
    res = call("PUT", "/api/option/", {"key": key, "value": value})
    ok = res.get("success")
    print("PUT %s success=%s" % (key, ok))
    if not ok:
        sys.exit("PUT %s 失败: %s" % (key, res))


# ── 1. ModelPrice ──────────────────────────────────────────────
cur = get_option("ModelPrice")
if cur is None:
    sys.exit("ModelPrice 键不存在")
prices = json.loads(cur)
print("ModelPrice before: %s = %s" % (PX, prices.get(PX)))
prices[PX] = PX_PRICE_USD
put_option("ModelPrice", json.dumps(prices, ensure_ascii=False))
after = json.loads(get_option("ModelPrice"))
print("ModelPrice after: %s = %s" % (PX, after.get(PX)))

# ── 2. YouzanWan3Pricing ───────────────────────────────────────
cur = get_option("YouzanWan3Pricing")
if cur is None:
    sys.exit("YouzanWan3Pricing 键不存在（同步任务没跑过？先人工确认）")
policy = json.loads(cur)
print("YouzanWan3Pricing before:")
print("  fixed_prices.px = %s" % policy.get("fixed_prices", {}).get(PX))
print("  ratios.px       = %s" % policy.get("ratios", {}).get(PX))
print("  markup.px       = %s" % policy.get("markup", {}).get(PX))

policy.setdefault("fixed_prices", {})[PX] = {"720P": 4.5}
policy.setdefault("ratios", {})[PX] = {"720P": 1.0}
policy.setdefault("markup", {})[PX] = {"720P": 1.0}
put_option("YouzanWan3Pricing", json.dumps(policy, ensure_ascii=False))
after = json.loads(get_option("YouzanWan3Pricing"))
print("YouzanWan3Pricing after:")
print("  fixed_prices.px = %s" % after.get("fixed_prices", {}).get(PX))
print("  ratios.px       = %s" % after.get("ratios", {}).get(PX))
print("  markup.px       = %s" % after.get("markup", {}).get(PX))

# ── 3. models 表上架行（幂等 + 备份） ──────────────────────────
sql = """
CREATE TABLE IF NOT EXISTS bak_20261206_px_models AS
  SELECT * FROM models WHERE model_name = 'wan3.0-video-px';
INSERT INTO models (model_name, description, icon, tags, vendor_id, endpoints,
                    status, sync_official, created_time, updated_time, deleted_at,
                    name_rule, sort_weight)
SELECT 'wan3.0-video-px', '%s', NULL, 'video', 9, NULL,
       1, 1, EXTRACT(epoch FROM now())::bigint, EXTRACT(epoch FROM now())::bigint,
       NULL, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM models WHERE model_name = 'wan3.0-video-px');
SELECT 'models_rows=' || count(*) FROM models WHERE model_name = 'wan3.0-video-px';
""" % DESCRIPTION.replace("'", "''")
out = subprocess.check_output(
    ["sudo", "docker", "exec", "-i", "postgres", "psql", "-U", "root", "-d", "new-api", "-tAc", sql],
    text=True,
)
print("models:", out.strip().splitlines()[-1])
