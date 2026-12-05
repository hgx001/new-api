"""wan3-新大陆（二春 Erchun ch34）与 hk-wan3（有赞 ch17）全参真机验证（2026-12-01）。

用户口径：两条各跑 **一条 4 秒 480P 全参**（prompt + resolution + ratio + duration
+ 参考图/参考视频/参考音频），确认「能不能用」。

成本（只跑一条/模型，用户授权）：
  新大陆 4s 出片 + 2s 参考视频 = 6 计费秒 × ¥0.138/秒 ≈ ¥0.83
  hk-wan3 4 计费秒 × ¥0.18/秒            ≈ ¥0.72

验证口径（每条）：
  1. 提交成功，任务落到预期渠道（新大陆 ch34 / hk-wan3 ch17）
  2. 上游受理并终态 completed（tasks.data.status）
  3. 参数确实传到上游：tasks.data 里 resolution/duration 与请求一致
  4. 计费 ≈ 档位单价 × 计费秒数（新大陆含参考视频秒数，hk-wan3 不含）
  5. 成片能取回，ffprobe 出 4 秒、480 高度

用法：python scripts/_e2e_xindalu_hkwan3_4s480p.py
"""
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

SSH = ["ssh", "-p", "877", "ubuntu@119.29.253.97"]
PG = "sudo docker exec -i postgres psql -U root -d new-api -t -A"
API = "https://api.heibaidao.cn"

DURATION = 4
RESOLUTION = "480P"
RATIO = "16:9"

REF_IMG = "https://api.heibaidao.cn/testassets/refimg.png"
REF_VID = "https://api.heibaidao.cn/testassets/refvid.mp4"  # 2.0 秒 640x360
REF_AUD = "https://api.heibaidao.cn/testassets/refaud.mp3"
REF_VID_SECONDS = 2

PROMPT = (
    "参考图1的配色与材质、视频1的镜头运动、音频1的环境底噪；"
    "一个陶艺师在轮盘前拉坯，暖黄侧光，镜头缓慢推近，桌面上有细微的陶土飞屑。"
)

# (model, 渠道 id, ModelPrice 每秒美元价, 参考视频是否并入计费)
CASES = [
    {"model": "wan3-新大陆", "channel_id": 34, "price": 0.018904109589041096, "ref_billed": True},
    {"model": "hk-wan3", "channel_id": 17, "price": 0.024657534246575342, "ref_billed": False},
]

QUOTA_PER_USD = 500000


def sql(query):
    out = subprocess.run(SSH + [f'{PG} -c "{query}"'], capture_output=True, text=True)
    if out.returncode != 0:
        raise RuntimeError(f"SQL failed: {out.stderr.strip()[:400]}\n{query}")
    return out.stdout.strip()


def token():
    key = sql("SELECT key FROM tokens WHERE id=144").strip()
    if not key:
        raise RuntimeError("找不到 token id=144")
    return key if key.startswith("sk-") else "sk-" + key


def redacted(tok):
    return tok[:3] + "***" + tok[-4:]


def http(method, path, tok, body=None, timeout=180, raw=False):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
    req = urllib.request.Request(
        f"{API}{path}", data=data, method=method,
        headers={"Authorization": f"Bearer {tok}", "Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            payload = resp.read()
            return resp.status, (payload if raw else payload.decode("utf-8", "replace"))
    except urllib.error.HTTPError as err:
        payload = err.read()
        return err.code, (payload if raw else payload.decode("utf-8", "replace"))


def wait_task(task_id, tok, timeout_s=900):
    deadline = time.time() + timeout_s
    last = None
    while time.time() < deadline:
        status, body = http("GET", f"/v1/video/generations/{task_id}", tok)
        try:
            doc = json.loads(body)
        except json.JSONDecodeError:
            doc = {"_raw": body[:400]}
        state = str(doc.get("status") or (doc.get("data") or {}).get("status") or "")
        if state != last:
            print(f"  [poll] {state!r}", flush=True)
            last = state
        if state.lower() in ("succeeded", "success", "completed", "failed",
                            "failure", "cancelled", "canceled", "rejected", "expired"):
            return status, doc
        time.sleep(10)
    raise RuntimeError(f"{task_id} 超时未终态")


def ffprobe(path):
    out = subprocess.run(
        ["ffprobe", "-v", "error", "-show_entries",
         "stream=width,height,codec_type:format=duration", "-of", "json", path],
        capture_output=True, text=True,
    )
    try:
        doc = json.loads(out.stdout)
    except json.JSONDecodeError:
        return {}
    streams = {s.get("codec_type"): s for s in doc.get("streams", [])}
    video = streams.get("video", {})
    return {
        "width": video.get("width"),
        "height": video.get("height"),
        "has_audio": "audio" in streams,
        "duration": round(float(doc.get("format", {}).get("duration") or 0), 2),
    }


def run_case(case, tok):
    model = case["model"]
    print(f"\n=== {model}（期望渠道 ch{case['channel_id']}）===")
    payload = {
        "model": model,
        "prompt": PROMPT,
        "duration": DURATION,
        "resolution": RESOLUTION,
        "ratio": RATIO,
        "media": [
            {"type": "reference_image", "url": REF_IMG},
            {"type": "reference_video", "url": REF_VID},
            {"type": "reference_audio", "url": REF_AUD},
        ],
    }
    quota_before = int(sql("SELECT quota FROM users WHERE id=28"))
    status, body = http("POST", "/v1/videos", tok, payload)
    print(f"[submit] HTTP {status}: {body[:500]}")
    if status >= 300:
        return {"model": model, "submitted": False, "http": status, "body": body[:500]}
    doc = json.loads(body)
    task_id = doc.get("id") or doc.get("task_id")
    if not task_id:
        return {"model": model, "submitted": False, "http": status, "body": body[:500]}

    status, final = wait_task(task_id, tok)
    row = sql(
        "SELECT channel_id || '|' || status || '|' || quota || '|' || "
        "coalesce(fail_reason,'') || '|' || coalesce(data::text,'') || '|' || "
        "coalesce(private_data::json->>'upstream_task_id','') "
        f"FROM tasks WHERE task_id='{task_id}'"
    )
    channel_id, db_status, quota, fail_reason, data_json, upstream_id = (row.split("|", 5) + [""] * 6)[:6]
    quota_after = int(sql("SELECT quota FROM users WHERE id=28"))

    expected_seconds = DURATION + (REF_VID_SECONDS if case["ref_billed"] else 0)
    expected_quota = round(case["price"] * expected_seconds * QUOTA_PER_USD)

    print(f"[task]   channel_id={channel_id} db_status={db_status} upstream_task_id={upstream_id}")
    print(f"[quota]  charged={quota} (期望≈{expected_quota}) users.quota {quota_before} -> {quota_after}")
    if fail_reason:
        print(f"[fail]   {fail_reason}")
    try:
        upstream = json.loads(data_json) if data_json else {}
    except json.JSONDecodeError:
        upstream = {}
    print(f"[upstream] status={upstream.get('status')} model={upstream.get('model')} "
          f"billing_status={upstream.get('billing_status')} content_url={upstream.get('content_url')}")
    for key in ("resolution", "duration", "duration_seconds", "seconds", "ratio",
                "aspect_ratio", "size", "media", "input_images", "input_videos",
                "input_audios"):
        if key in upstream:
            value = upstream[key]
            text = json.dumps(value, ensure_ascii=False) if not isinstance(value, str) else value
            print(f"           {key} = {text[:200]}")

    probe = {}
    if str(final.get("status", "")).lower() in ("completed", "succeeded", "success") or db_status == "SUCCESS":
        tmp = os.path.join(tempfile.mkdtemp(prefix="wan3_4s_"), f"{task_id}.mp4")
        code, blob = http("GET", f"/v1/videos/{task_id}/content", tok, timeout=300, raw=True)
        if code == 200:
            with open(tmp, "wb") as handle:
                handle.write(blob)
            probe = ffprobe(tmp)
            print(f"[content] {len(blob)} bytes -> {probe}")
        else:
            print(f"[content] HTTP {code}: {blob[:200]!r}")

    return {
        "model": model, "submitted": True, "task_id": task_id, "channel_id": channel_id,
        "db_status": db_status, "quota": int(quota or 0), "expected_quota": expected_quota,
        "fail_reason": fail_reason,
        "upstream_status": upstream.get("status"),
        "upstream_resolution": upstream.get("resolution"),
        "upstream_duration": upstream.get("duration") or upstream.get("duration_seconds"),
        "probe": probe,
        "final": {k: final.get(k) for k in ("status", "progress", "seconds", "size", "completed_at") if k in final},
    }


def main():
    tok = token()
    print(f"[token] id=144 {redacted(tok)}  group={sql('SELECT \\"group\\" FROM users WHERE id=28')}")
    results = [run_case(case, tok) for case in CASES]
    print("\n=== 汇总 ===")
    for item in results:
        print(json.dumps(item, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())
