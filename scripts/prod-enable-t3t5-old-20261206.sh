#!/usr/bin/env bash
# 2026-12-06 老机（api.heibaidao.cn）：打开 T3-flash/T5 → 豆包(seedance-2-5) 改派，
# 条件 = 每日 15 条 + 时长 ≥25 秒（用户当日拍板；窗口上限不设 = 0 不限）。
#
# 走 admin 接口而不是直改 options：DB 直改不会刷新进程内 Options 缓存，
# 开关要等重启才生效（线上不能为改开关去重启）。
#
# ⚠️ new-api 的 access token 鉴权还要求 New-Api-User 头（用户 id），
# 少了它即使 token 正确也报 401「New-Api-User header not provided」。
set -euo pipefail

BASE=http://127.0.0.1:3000
ROW=$(sudo docker exec -i postgres psql -U root -d new-api -tAc \
  "SELECT id || ' ' || access_token FROM users WHERE role=100 AND access_token IS NOT NULL AND access_token <> '' ORDER BY id LIMIT 1")
UID_=${ROW%% *}
TOKEN=${ROW#* }
[ -n "${TOKEN:-}" ] || { echo "NO_TOKEN"; exit 1; }
echo "uid=$UID_ token_len=${#TOKEN}"

AUTH=(-H "Authorization: Bearer $TOKEN" -H "New-Api-User: $UID_")

show() {
  curl -s -m 10 "$BASE/api/video-route/policy" "${AUTH[@]}" \
    | python3 -c "import sys,json;d=json.load(sys.stdin).get('data') or {};print(json.dumps({k:v for k,v in d.items() if 't3t5' in k or 'kivo' in k}, ensure_ascii=False))"
}

echo "--- before:"; show

echo "--- POST t3t5-seedance25:"
curl -s -m 20 -X POST "$BASE/api/video-route/policy/t3t5-seedance25" "${AUTH[@]}" \
  -H "Content-Type: application/json" \
  -d '{"enabled":true,"max_per_day":15,"min_seconds":25}' | head -c 600
echo

echo "--- after:"; show
