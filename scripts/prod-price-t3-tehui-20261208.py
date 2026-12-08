#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""2026-12-08 给 T3-seedance-2.5-特惠 补按次价（老机 / 新机通用）。

为什么要走 admin 接口：ModelPrice 存在 options 表里，进程内还有一份缓存；
直改 DB 不会刷新缓存，价格要等重启才生效。PUT /api/option/ 会同时落库+刷缓存。

价格与 T3-seedance-2.5-flash 同值：0.6575342465753424 USD（= ¥4.80/次）——
三个名字（旧名 / 特惠 / flash）对外同价。

只打印这一个键的差异，不打印其它 option（里面含密钥类字段）。
"""
import json
import subprocess
import sys
import urllib.request

BASE = "http://127.0.0.1:3000"
TARGET = "T3-seedance-2.5-特惠"
PRICE = 0.6575342465753424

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


opts = call("GET", "/api/option/")["data"]
cur = None
for item in opts:
    if item.get("key") == "ModelPrice":
        cur = item.get("value")
        break
if cur is None:
    sys.exit("ModelPrice 键不存在，先人工确认价格存哪里")

prices = json.loads(cur)
print("before: %s = %s" % (TARGET, prices.get(TARGET)))
if prices.get(TARGET) == PRICE:
    print("already ok, skip PUT")
else:
    prices[TARGET] = PRICE
    res = call("PUT", "/api/option/", {"key": "ModelPrice", "value": json.dumps(prices, ensure_ascii=False)})
    print("PUT success=%s" % res.get("success"))
    after = json.loads(next(i["value"] for i in call("GET", "/api/option/")["data"] if i["key"] == "ModelPrice"))
    print("after: %s = %s" % (TARGET, after.get(TARGET)))
