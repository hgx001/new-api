"""关闭「万相官网 → wan3-新大陆」改派开关（2026-12-03 止损）。

背景：ch34 二春上游把 wan3 的模型 ID（mdl_97ab8f…）下架，实测 4s 480P 全参
提交即 404 model_not_found。开关仍为 true = 任何不带参考视频的
wan3.0-video-官网 请求都会被改派到这个 404。

用户口径（2026-12-03）：**先关开关止损，channels 映射另议**。
本脚本只翻这一个 bool，不动 channels / abilities / 价表，走管理端接口
（saveRoutePolicy → UpdateOption + 内存热更新），不需要重启容器。

用法：python scripts/_disable_wan3_guanwang_xindalu.py
"""
import json
import subprocess
import sys
import urllib.error
import urllib.request

HOSTS = [
    ("老机 api", ["ssh", "-p", "877", "ubuntu@119.29.253.97"], "https://api.heibaidao.cn"),
    ("新机 api2", ["ssh", "newapi"], "https://api2.heibaidao.cn"),
]
PG = "sudo docker exec -i postgres psql -U root -d new-api -t -A"
PATH = "/api/video-route/policy/wan3-guanwang-xindalu"
OPTION_KEY = "Seedance25TeHuiRoute30s"


def sql(ssh, query):
    out = subprocess.run(ssh + [f'{PG} -c "{query}"'], capture_output=True, text=True)
    if out.returncode != 0:
        raise RuntimeError(out.stderr.strip()[:400])
    return out.stdout.strip()


def admin_creds(ssh):
    row = sql(ssh, "SELECT id || ' ' || access_token FROM users "
                   "WHERE role >= 10 AND deleted_at IS NULL AND access_token <> '' "
                   "ORDER BY id LIMIT 1")
    uid, _, token = row.partition(" ")
    if not token:
        raise RuntimeError("找不到管理员 access_token")
    return uid, token


def switch_state(ssh):
    return sql(ssh, f"SELECT value::json->>'wan3_guanwang_xindalu_enabled' "
                    f"FROM options WHERE key='{OPTION_KEY}'")


def call(host, uid, token, enabled):
    body = json.dumps({"enabled": enabled}).encode()
    req = urllib.request.Request(
        f"{host}{PATH}", data=body, method="POST",
        headers={"Authorization": token, "New-Api-User": uid,
                 "Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return resp.status, resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as err:
        return err.code, err.read().decode("utf-8", "replace")


def main():
    rc = 0
    for label, ssh, host in HOSTS:
        before = switch_state(ssh)
        uid, token = admin_creds(ssh)
        code, body = call(host, uid, token, False)
        after = switch_state(ssh)
        print(f"[{label}] before={before} HTTP {code} after={after}")
        print(f"          resp: {body[:260]}")
        # Policy 里该字段带 omitempty：写成 false 时整个键被省略，json->> 取回 NULL。
        # 所以「空」就是 false，不是写失败。
        if after not in ("", "false", "f"):
            print("          WARN 开关未落成 false，需人工介入")
            rc = 1
    return rc


if __name__ == "__main__":
    sys.exit(main())
