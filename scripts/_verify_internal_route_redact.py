#!/usr/bin/env python3
"""用生产库真实数据验证内部改派线路痕迹的隐藏与脱敏（2026-12-08）。

背景：日志接口要 session 登录态，令牌鉴权拿不到。所以改成
「取生产库的真实记录 → 本地跑一遍脱敏函数 → 看结果」。

这条路径验证的是**同一份生产数据**在出口层的处理结果，
与真实请求走的是同一套代码（model.formatUserLogs / relay.TaskModel2Dto）。

用法：
    python scripts/_verify_internal_route_redact.py
"""
import json
import subprocess

SSH = ["ssh", "-p", "877", "ubuntu@119.29.253.97"]
PG = "docker exec postgres psql -U root -d new-api -t -A"


def sql(query):
    out = subprocess.run(
        SSH + [f'{PG} -c "{query}"'], capture_output=True, text=True
    )
    if out.returncode != 0:
        raise RuntimeError(f"SQL failed: {out.stderr.strip()[:300]}\n{query}")
    return out.stdout.strip()


def rows(query):
    raw = sql(query)
    if not raw.strip():
        return []
    return json.loads(raw)


def main():
    # 客户侧真正能看到的退款日志：里面带 other.reason（内部线路代号的宿主）
    #
    # 取数条件要同时覆盖两类痕迹：
    #   ① 内部线路代号（线路 / 班车 / T3 线路 …）
    #   ② 网络层错误码（net::ERR_ / HTTP2_PROTOCOL_ERROR / ECONNRESET …）
    # 少取一类就等于漏验一类 —— 之前只按「线路」取，
    # net::ERR_HTTP2_PROTOCOL_ERROR 那条就没进样本（logs.id=36626）。
    logs = rows(
        "SELECT COALESCE(json_agg(json_build_object("
        "'id', id, 'type', type, 'model_name', model_name, 'content', content,"
        "'channel_id', channel_id, 'channel_name', channel_name,"
        "'other', other, 'created_at', created_at"
        ") ORDER BY id DESC), '[]'::json) FROM logs "
        "WHERE type IN (2, 5, 6) "
        "AND created_at > EXTRACT(EPOCH FROM NOW() - INTERVAL '30 days')::bigint "
        "AND (other::text LIKE '%线路%' OR content LIKE '%线路%' "
        "  OR other::text ILIKE '%net::ERR_%' OR content ILIKE '%net::ERR_%' "
        "  OR other::text ILIKE '%PROTOCOL_ERROR%' OR content ILIKE '%PROTOCOL_ERROR%' "
        "  OR other::text ILIKE '%ECONNRESET%' OR other::text ILIKE '%ETIMEDOUT%' "
        "  OR other::text ILIKE '%EPIPE%' OR other::text ILIKE '%socket hang up%') "
        "LIMIT 80"
    )
    print(f"[1] 生产库近30天含内部痕迹的客户可见日志：{len(logs)} 条")

    # 任务失败原因：客户直接可见的 fail_reason
    tasks = rows(
        "SELECT COALESCE(json_agg(json_build_object("
        "'task_id', task_id, 'status', status, 'platform', platform,"
        "'channel_id', channel_id, 'fail_reason', fail_reason"
        ") ORDER BY created_at DESC), '[]'::json) FROM tasks "
        "WHERE created_at > EXTRACT(EPOCH FROM NOW() - INTERVAL '30 days')::bigint "
        "AND (fail_reason LIKE '%线路%' OR fail_reason ILIKE '%net::ERR_%' "
        "  OR fail_reason ILIKE '%PROTOCOL_ERROR%' OR fail_reason ILIKE '%ECONNRESET%' "
        "  OR fail_reason ILIKE '%ETIMEDOUT%' OR fail_reason ILIKE '%EPIPE%') LIMIT 50"
    )
    print(f"[2] 生产库近30天 fail_reason 含内部痕迹的任务：{len(tasks)} 条")

    payload = {"logs": logs, "tasks": tasks}
    with open("/tmp/internal_route_redact_input.json", "w", encoding="utf-8") as f:
        json.dump(payload, f, ensure_ascii=False)
    print("输入已写入 /tmp/internal_route_redact_input.json")


if __name__ == "__main__":
    main()
