#!/usr/bin/env bash
# 2026-12-06 新机（api2.heibaidao.cn）：把两个改派开关都打开，条件 = 每日 15 条 + ≥25 秒。
#   * kivo      → seedance-2-5   （新机原先关着，count_day 停在 12-04）
#   * T3-flash/T5 → seedance-2-5 （新机原先没有 T3-flash 商品，本轮上架后一起开）
# 口径与老机对齐（用户当日拍板）。窗口上限不设（max_seconds=0 = 不限）。
set -euo pipefail

BASE=http://127.0.0.1:3000
ROW=$(sudo docker exec -i postgres psql -U root -d new-api -tAc \
  "SELECT id || ' ' || access_token FROM users WHERE role=100 AND access_token IS NOT NULL AND access_token <> '' ORDER BY id LIMIT 1")
UID_=${ROW%% *}
TOKEN=${ROW#* }
[ -n "${TOKEN:-}" ] || { echo "NO_TOKEN"; exit 1; }
echo "uid=$UID_ token_len=${#TOKEN}"

AUTH=(-H "Authorization: Bearer $TOKEN" -H "New-Api-User: $UID_" -H "Content-Type: application/json")

show() {
  curl -s -m 10 "$BASE/api/video-route/policy" "${AUTH[@]}" \
    | python3 -c "import sys,json;d=json.load(sys.stdin).get('data') or {};print(json.dumps({k:v for k,v in d.items() if 't3t5' in k or 'kivo' in k}, ensure_ascii=False))"
}

echo "--- before:"; show

for P in seedance25-kivo t3t5-seedance25; do
  echo "--- POST $P:"
  curl -s -m 20 -X POST "$BASE/api/video-route/policy/$P" "${AUTH[@]}" \
    -d '{"enabled":true,"max_per_day":15,"min_seconds":25}' \
    | python3 -c "import sys,json;d=json.load(sys.stdin);print('success=',d.get('success'),d.get('message',''))"
done

echo "--- after:"; show
