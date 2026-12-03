#!/usr/bin/env bash
# new-api 后端部署脚本（服务器侧执行体），带 SHA 断言（避免"构建了旧 commit 却以为成功"）。
# ⚠️ 在生产服务器上执行，勿在本地直接运行。
# 本地入口: deploy/deploy-backend.sh <sha>（SSH 管道把本脚本送上服务器执行）
# 用法（服务器上）: bash deploy/backend-remote.sh <short-sha>
set -Eeuo pipefail
TARGET="${1:?need target sha}"
APP_DIR="${DEPLOY_APP_DIR:-/home/ubuntu/new-api-src}"
MIN_FREE_MB="${DEPLOY_MIN_FREE_MB:-2048}"
# 构建前至少要留出的磁盘：低于这个值先回收构建缓存，避免构建层把盘写满。
MIN_BUILD_FREE_MB="${DEPLOY_MIN_BUILD_FREE_MB:-4096}"
# 构建资源上限（2026-11-27 事故后加）：
# 这台 4 核 / 3.7G 的机器同时跑着 postgres、mysql、emqx、sub2api、dcp、ArcReel，
# 无限制的 Go 全量编译会把 CPU 打满、SSH 都连不上，整机失联后重启。
# 用 systemd scope 给构建套 cgroup 上限：超限时**构建失败**，而不是拖垮整机。
BUILD_CPU_QUOTA="${DEPLOY_BUILD_CPU_QUOTA:-150%}"
BUILD_MEMORY_MAX="${DEPLOY_BUILD_MEMORY_MAX:-1536M}"
BUILD_MEMORY_SWAP_MAX="${DEPLOY_BUILD_MEMORY_SWAP_MAX:-1024M}"
cd "$APP_DIR"

die() { echo "ABORT: $*" >&2; exit 1; }

# ---------------------------------------------------------------------------
# 0.0 并发部署锁。
#
# 2026-12-04 事故：本地 ssh 链路抖动导致 deploy-backend.sh 误判失败并重试，
# 而第一次的远端部署其实已经被 nohup 拉起来了 —— 两个 backend-remote.sh
# 同时跑，各自把容器 rename 成 new-api-prev-*，第二个 docker run 就报
# 「name /new-api is already in use」；两个脚本的回滚又互相踩，
# 最后**没有名为 new-api 的容器**，api2 站点直接不可用。
#
# 锁用 flock（进程退出自动释放，不依赖清理）：
#   - 已有部署在跑 → 本次直接退出，不碰容器；
#   - 拿不到 flock（比如机器没装 util-linux）→ 退化成 pgrep 兜底。
# ---------------------------------------------------------------------------
LOCKFILE="/tmp/newapi-deploy.lock"
if command -v flock >/dev/null 2>&1; then
  exec 9>"$LOCKFILE"
  if ! flock -n 9; then
    echo "ABORT: 本机已有部署脚本在运行（并发保护），请等它结束后再重试" >&2
    exit 1
  fi
else
  for pid in $(pgrep -f 'backend-remote\.sh' 2>/dev/null || true); do
    if [ "$pid" != "$$" ] && [ "$pid" != "$PPID" ]; then
      echo "ABORT: 本机已有部署脚本在运行（pid=$pid，并发保护），请等它结束后再重试" >&2
      exit 1
    fi
  done
fi

# ---------------------------------------------------------------------------
# 0. 磁盘预检。
#    2026-10-22 10:24 事故：磁盘 99% 时 `docker inspect > env 文件` 因 ENOSPC
#    只写出 0 字节，脚本没校验就 `--env-file` 起容器 → 新容器没有 SQL_DSN →
#    new-api 回落到空 SQLite（users/channels/tokens 全 0 行），而 /api/status
#    仍然 success，HEALTH_OK 骗过所有人，站点数据面实际瘫痪。
# ---------------------------------------------------------------------------
free_mb=$(df -Pm / | awk 'NR==2 {print $4}')
[[ "$free_mb" =~ ^[0-9]+$ ]] || die "无法读取磁盘剩余空间"
if [ "$free_mb" -lt "$MIN_FREE_MB" ]; then
  die "磁盘剩余 ${free_mb}MB < ${MIN_FREE_MB}MB，先清理磁盘再发版（docker builder prune / 旧 release）"
fi
echo "DISK_OK: ${free_mb}MB free"

# github 偶尔连不上（本次就遇到）。只要本地已有该 commit 就继续，
# 否则必须报错退出——绝不能在代码不对的情况下构建。
#
# ⚠️ 必须带 timeout：服务器到 github 不通时，裸 `git fetch` 会一直挂在
# TCP 超时上（2026-11-06 实测卡了 15 分钟，部署停在第一步没有任何输出）。
# 超时后走「本地已有该 commit」分支。
#
# ⚠️ 超时值给到 90 秒：老机到 github 是**慢**而不是不通
# （2026-11-14 19:38 实测：手动 fetch 用 60 秒成功，脚本的 25 秒连续两次
# 判定失败 → ABORT）。25 秒那次是「网好时的经验值」，慢一点的机器上
# 就变成了误判。宁可多等一分钟，不要在代码没拉到的状态下误判。
if ! timeout 90 git fetch -q origin main 2>/dev/null; then
  echo "WARN: fetch 失败，检查本地是否已有 $TARGET"
  if ! git cat-file -e "${TARGET}^{commit}" 2>/dev/null; then
    echo "ABORT: 本地也没有 $TARGET，无法部署"
    exit 1
  fi
  echo "本地已有该 commit，继续"
fi
git checkout --detach "$TARGET"
GOT=$(git rev-parse HEAD)
# git 的 --short 长度不固定（7~9 位），用**完整 SHA 前缀**比较
if [[ "$GOT" != "$TARGET"* ]]; then
  echo "ABORT: HEAD=$GOT 不是请求的 $TARGET 的前缀 —— 不会用错误代码构建"
  exit 1
fi
echo "checkout OK: ${GOT:0:9} (requested $TARGET)"

TS=$(date +%Y%m%d%H%M%S)
BUILD_LOG="/tmp/newapi-build-$TS.log"

# 构建前再确认一次磁盘余量：构建层写入很凶，余量不足时先回收可再生的缓存。
if [ "$free_mb" -lt "$MIN_BUILD_FREE_MB" ]; then
  echo "[deploy] 磁盘剩余 ${free_mb}MB < ${MIN_BUILD_FREE_MB}MB，先回收 docker 构建缓存"
  docker builder prune -af >/dev/null 2>&1 || true
  free_mb=$(df -Pm / | awk 'NR==2 {print $4}')
  echo "[deploy] 回收后剩余 ${free_mb}MB"
  if [ "$free_mb" -lt "$MIN_BUILD_FREE_MB" ]; then
    die "磁盘剩余 ${free_mb}MB 仍不足 ${MIN_BUILD_FREE_MB}MB，拒绝构建"
  fi
fi

# 带资源上限的构建：优先用 systemd scope（CPU/内存双限，超限只杀构建），
# 没有 systemd-run / sudo 时退回 nice 降优先级（只能缓解 CPU，不能兜住内存）。
build_limited() {
  if command -v systemd-run >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
    echo "[deploy] BUILD_LIMIT cpu=${BUILD_CPU_QUOTA} mem=${BUILD_MEMORY_MAX} swap=${BUILD_MEMORY_SWAP_MAX}"
    sudo systemd-run --scope --collect -q \
      -p "CPUQuota=${BUILD_CPU_QUOTA}" \
      -p "MemoryMax=${BUILD_MEMORY_MAX}" \
      -p "MemorySwapMax=${BUILD_MEMORY_SWAP_MAX}" \
      -- docker build -f Dockerfile.deploy -t new-api-custom:latest .
  else
    echo "[deploy] BUILD_LIMIT=fallback(nice 19)，未限制内存"
    nice -n 19 docker build -f Dockerfile.deploy -t new-api-custom:latest .
  fi
}

# 构建日志落盘：构建失败或写盘失败（no space left on device）必须中止，
# 不能让 `| tail -1` 把退出码吃掉。
if ! build_limited > "$BUILD_LOG" 2>&1; then
  tail -20 "$BUILD_LOG" >&2
  die "docker build 失败"
fi
if grep -q "no space left on device" "$BUILD_LOG"; then
  tail -20 "$BUILD_LOG" >&2
  die "构建过程磁盘写满（no space left on device）"
fi
tail -1 "$BUILD_LOG"

# 构建缓存是可再生的，但吃盘很凶（2026-10-22 磁盘 99% 就是它撑爆的，
# 紧接着 env 快照写空 → 容器丢 SQL_DSN → 回落空 SQLite）。
# 构建完先看一眼剩余空间，不够就先把构建缓存回收掉再往下走。
free_after=$(df -Pm / | awk 'NR==2 {print $4}')
if [ "$free_after" -lt "$MIN_FREE_MB" ]; then
  echo "[deploy] 构建后磁盘仅剩 ${free_after}MB，回收 docker 构建缓存"
  docker builder prune -af >/dev/null 2>&1 || true
  free_after=$(df -Pm / | awk 'NR==2 {print $4}')
  echo "[deploy] 回收后剩余 ${free_after}MB"
fi
[[ "$free_after" =~ ^[0-9]+$ ]] || die "无法读取磁盘剩余空间"
[ "$free_after" -ge 1024 ] || die "构建后磁盘只剩 ${free_after}MB，中止发版（先人工清理）"

# ---------------------------------------------------------------------------
# 1. 环境变量快照：容器必须拿到 SQL_DSN / SESSION_SECRET / CRYPTO_SECRET，
#    否则 new-api 会静默回落到 SQLite。快照为空或缺关键项 → 立刻中止。
# ---------------------------------------------------------------------------
ENVFILE="/tmp/newapi-$TS.env"
if ! docker inspect new-api --format '{{range .Config.Env}}{{println .}}{{end}}' > "$ENVFILE" 2>"$ENVFILE.err"; then
  cat "$ENVFILE.err" >&2
  die "docker inspect 取 env 失败"
fi
chmod 600 "$ENVFILE"
env_bytes=$(wc -c < "$ENVFILE")
if [ "$env_bytes" -lt 100 ]; then
  cat "$ENVFILE.err" >&2
  die "env 快照只有 ${env_bytes} 字节（写盘失败？），中止发版——绝不用空 env 起容器"
fi
for k in SQL_DSN SESSION_SECRET CRYPTO_SECRET; do
  grep -q "^$k=" "$ENVFILE" || die "env 快照缺少 $k，中止发版"
done

# 节点 agent 的共享令牌只存在服务器本地文件里（600），不进仓库、不进 compose。
# 首次部署时补进 env 快照；之后快照会自动带上，文件仍作为唯一可信来源。
AGENT_TOKEN_FILE="${VPN_AGENT_TOKEN_FILE:-/home/ubuntu/new-api/.vpn-agent.token}"
if [ -f "$AGENT_TOKEN_FILE" ]; then
  agent_token=$(tr -d ' \t\r\n' < "$AGENT_TOKEN_FILE")
  [ -n "$agent_token" ] || die "节点 agent 令牌文件为空：$AGENT_TOKEN_FILE"
  if ! grep -q '^VPN_NODE_AGENT_TOKEN=' "$ENVFILE"; then
    printf 'VPN_NODE_AGENT_TOKEN=%s\n' "$agent_token" >> "$ENVFILE"
    echo "ENV_AGENT_TOKEN: appended from $AGENT_TOKEN_FILE"
  fi
  # 快照里的旧值与文件不一致时以文件为准，避免换了令牌却还用旧的启动
  if ! grep -qx "VPN_NODE_AGENT_TOKEN=$agent_token" "$ENVFILE"; then
    sed -i "s|^VPN_NODE_AGENT_TOKEN=.*|VPN_NODE_AGENT_TOKEN=$agent_token|" "$ENVFILE"
    echo "ENV_AGENT_TOKEN: refreshed from $AGENT_TOKEN_FILE"
  fi
fi
echo "ENV_OK: $(wc -c < "$ENVFILE") bytes"

docker stop new-api >/dev/null
docker rename new-api "new-api-prev-$TS"
OLD_NAME="new-api-prev-$TS"
echo "OLD_KEPT: $OLD_NAME"

# 兜底：脚本以任何非零码退出（含被 kill / 断线 SIGHUP）时，
# 如果 new-api 容器没起来，就把旧容器恢复成 new-api 并拉起，
# 避免留下「旧容器已改名、新容器未起」的空窗（= 站点停机）。
on_exit_guard() {
  rc=$?
  if [ "$rc" -ne 0 ] && [ -n "${OLD_NAME:-}" ] \
     && ! docker ps --filter name='^/new-api$' --format '{{.Status}}' | grep -q 'Up'; then
    echo "[deploy] 脚本异常退出（rc=$rc），回滚 $OLD_NAME -> new-api" >&2
    docker rm -f new-api >/dev/null 2>&1 || true
    docker rename "$OLD_NAME" new-api >/dev/null 2>&1 || true
    docker start new-api >/dev/null 2>&1 || true
    echo "[deploy] 已回滚并拉起旧容器" >&2
  fi
}
trap on_exit_guard EXIT

docker run -d --name new-api --restart always -p 127.0.0.1:3000:3000 \
  -v /home/ubuntu/new-api/data:/data -v /home/ubuntu/new-api/logs:/app/logs \
  --network new-api_new-api-network --env-file "$ENVFILE" \
  new-api-custom:latest --log-dir /app/logs >/dev/null

rollback() {
  echo "[deploy] 回滚：把 $OLD_NAME 恢复为 new-api"
  docker rm -f new-api >/dev/null 2>&1 || true
  docker rename "$OLD_NAME" new-api >/dev/null 2>&1 || true
  docker start new-api >/dev/null 2>&1 || true
  echo "[deploy] 已回滚到旧容器"
}

# ---------------------------------------------------------------------------
# 2. 健康检查：光看 "success":true 不够（空 SQLite 也 success）。
#    必须同时满足：/api/status 的 setup=true、日志里没有回落到 SQLite、
#    新容器仍带 SQL_DSN；任一不满足 → 自动回滚到旧容器。
# ---------------------------------------------------------------------------
for i in $(seq 1 24); do
  status=$(wget -q -O - http://127.0.0.1:3000/api/status 2>/dev/null || true)
  if grep -q '"success": *true' <<<"$status" && grep -q '"setup": *true' <<<"$status"; then
    if docker logs new-api 2>&1 | grep -q "using SQLite as database"; then
      docker logs new-api --tail 15 >&2
      rollback
      die "新容器回落到 SQLite（env 丢失）"
    fi
    if ! docker inspect new-api --format '{{range .Config.Env}}{{println .}}{{end}}' | grep -q '^SQL_DSN='; then
      rollback
      die "新容器缺少 SQL_DSN"
    fi
    echo "HEALTH_OK ${i}x5s (setup=true, PostgreSQL)"
    break
  fi
  if [ "$i" = 24 ]; then
    docker logs new-api --tail 15 >&2
    rollback
    die "健康检查失败"
  fi
  sleep 5
done

echo "FINAL_SHA: $(git rev-parse --short HEAD)  (requested $TARGET)"
docker ps --filter name=^/new-api$ --format "container: {{.Status}}"

# 保留最近 3 个旧容器，更早的删掉，避免磁盘堆积
mapfile -t OLD < <(docker ps -a --filter 'name=new-api-prev-' --format '{{.Names}}' | sort -r)
if [ "${#OLD[@]}" -gt 3 ]; then
  for n in "${OLD[@]:3}"; do echo "prune old container: $n"; docker rm -f "$n" >/dev/null; done
fi
echo "kept old containers: ${OLD[*]:0:3}"
