# 生产运维与安全验证

修改部署、渠道恢复、真实探针或OAuth运维前读。发布与回滚唯一流程仍是 [deploy/README.md](../../deploy/README.md)，本文件只补安全边界，不复刻另一套部署命令。

## 发布前后

- 后端用 `deploy/deploy-backend.sh <sha>`，在生产机以精确已提交SHA远程构建Dockerfile.deploy并重建容器；本地Docker不是前提，不要求用户开Docker Desktop。
- 前端静态发布与后端分开，不拿前端脚本替代后端发版；不临时脚本绕过仓库的fetch fallback/SHA断言/回滚分支。
- 服务器无法fetch时可按现有流程传bundle，再让canonical脚本继续，不手工拼另一套docker run遗漏原参数。
- 不把未提交WIP随发版上线，不改无关文件；生产容器不是compose管理，不执行compose破坏性命令。
- 发版前检查磁盘；env快照必须完整、受保护、含SQL_DSN/SESSION_SECRET/CRYPTO_SECRET，空文件/缺项在停旧实例前拒绝。
- 健康检查不仅看success:true，还需setup:true、正确数据库后端、SQL_DSN仍在；SQLite回落空库也可能返回success，不能把空壳当健康。失败回滚。
- 实际数据库类型与容器env现查；旧one-api.db不能冒充生产PostgreSQL。备份须匹配真实数据库，不打印DSN或完整env。

## 零成本探针不靠猜参数

- 视频先单测、历史产物、日志/DB；真实提交只在用户明确授权次数/费用后进行，默认最多1条，扩量/重跑另行确认。
- 最小 `{model,prompt:"x"}` 可能完全合法并建单；有些Seedance分支不校验n，传一个怪n不保证拒单。探针必须证明本地校验先拒，而不是猜“上游应该失败”。
- 本地400探针也要核对quota差值0、无新增任务、ArcReel建单数无变化；某些上游402拒绝仍可能实际生成扣费，HTTP失败不证明免费。
- 确定性计费/浮点/顺序问题用单测复现，概率采样用go test -count，不重复花上游额度“看抖动”。
- 交付用历史ready产物与已授权读取身份验证，不新建视频。
- 如误建，必须两端处理：new-api退款/失败留痕及ArcReel取消；本站没有通用 `/v1/videos/{id}/cancel` 可替代两端操作。先确认真实状态，不能取消已交付任务引发退款错账。
- 客户退款不等于上游退款，付费探针按既有OPERATOR-COST-ACCOUNTING记录净成本；具体台账规则见 [定价与目录](pricing-catalog.md)。

## nginx 中间层与模型目录

- **`/v1/models` 若出现「本不该有的模型」，先怀疑 nginx 中间层，别急着翻 new-api 业务代码**（2026-11-04 实测：受限账号下游看到满屏 gpt，根因是 nginx `location = /v1/models` 指向自建 merge shim，绕过了 TokenAuth/分组/白名单；new-api 侧代码完全正确）。
- 排查固定手法：**直连后端端口 vs 经 nginx 各打一次**（`curl http://127.0.0.1:3000/v1/models` 对比 `curl https://<域名>/v1/models`）。直连对、经 nginx 错 ⇒ 问题在 nginx 或其后面的中间进程。`ss -lntp` 找端口归属进程，`cat /proc/<pid>/cmdline` 看真实启动命令。
- 站点专属日志在 `/var/log/nginx/<站点>_error.log`；**全局 `error.log` 是所有 server 的噪音**，别拿它判断本站点问题。用 `nginx -T` 看**实际生效**的配置。
- **nginx 在本机有两份配置且都生效**：`sites-enabled/api.heibaidao.cn.conf` 是**独立实体文件、不是** `sites-available/` 的软链，两份内容本就不同（enabled 版另有 `= /v1/videos`、`= /v1/images`，`location /v1/` 的 timeout 也不同）。改配置必须两份都改，否则 `nginx -t` 通过、reload 成功但**行为完全没变**。下线某个 location 后若请求变成 502，说明还有另一份配置仍指向已停进程。
- 自建 shim/补丁进程用 `crontab -l` 查 `@reboot` 自启条目并一并清除，否则**重启即复活**；下线时优先 `mv` 归档而非删除，保留回滚可能。

## 渠道与OAuth恢复

- AutoBan恢复优先 `scripts/restore-channel.sh`，同时改channels.status与abilities.enabled；不要只见status正常就宣称全模型可用。
- 上游key的实际格式/编码要检查，但不输出key全文；恢复后区分未授权、套餐限制与短时限流，不能每种故障都重导OAuth。
- sub2api是自家账号池服务，按new-api渠道→sub2api路由/账号日志→上游响应关联，不只看status=active或/v1/models=200。

### sub2api 账号池出口代理（2026-11-30 改造）

账号池的 `proxies` 表只支持 `http/https/socks5`，**不认 vless**。原来唯一在用的「日本代理」
（`43.167.248.149:1080` socks5）在 2026-11-30 故障：TCP 可连但 SOCKS 握手不回包（`curl` 卡在
`Connected` 后超时，连 baidu 也 000），同机 8445/8446 同症状 —— 整台代理机的 socks 服务坏了。

现改走自建首尔出口，两台 sub2api 主机各跑一个 xray 客户端旁车：

| 项 | 值 |
|---|---|
| 容器 | `xray-seoul`，镜像 `ghcr.io/xtls/xray-core:latest`，`--restart always --user 0:0` |
| 网络 | 加入 `sub2api_sub2api-network`，**不发布端口**，只在容器网络内可达 |
| 配置 | 宿主机 `/opt/xray-seoul/config.json`（700/600 root，挂载为 ro） |
| 出口 | vless+reality → `8.220.223.209:8443`（首尔，SNI `www.apple.com`，flow `xtls-rprx-vision`） |
| sub2api 侧 | `proxies` 行 `韩国代理(首尔)` socks5 `xray-seoul:10808`，账号 `proxy_id` 指向它；`日本代理` 置 inactive |

- 为什么要旁车而不是在首尔机开 socks：首尔机是 hh 生产，开公网 socks 等于对外暴露代理端口；
  旁车复用同一条 vless 节点，不新增任何公网监听。
- 为什么用容器名而不是容器 IP：`xray-seoul` 在 sub2api 同一 docker 网络里可由 embedded DNS 解析，
  重建/重启换 IP 也不影响；实测 `getent hosts xray-seoul` 在 sub2api 容器内可解析。
- sub2api 会把 `socks5://` 自动升级成 `socks5h://`（代理解 DNS，避免泄漏），所以 host 写容器名是安全的。
- 验证（不花上游钱）：在同网络临时起 `curlimages/curl` 跑
  `-x socks5h://xray-seoul:10808 https://ifconfig.me/ip` → 必须返回 `8.220.223.209`，
  `https://chatgpt.com/` → 200。
- 注意：`proxies` 表的 id 序列曾经落后于实际行（历史显式 id 插入），新增行要显式
  `MAX(id)+1` 并 `setval('proxies_id_seq', MAX(id))`，否则报 `proxies_pkey` 重复。
- 本机历史恢复脚本为 `deploy-vpn/sub2api_autocheck_task.py`，该目录不入Git，**先确认本机文件与计划任务存在且现行**；不能把机器私有脚本当所有源码副本都具备。
- OAuth重导需明确授权；读取本机凭据时不打印/转存明文，expires_at按实际新JWT exp更新，不能沿用旧过期时间。
- 模型rate_limited等待既定冷却，plan_gated不能靠重导解决；Token revoked才走对应凭据恢复。
- 状态字段不等于真实可用，但真实探活也不是天然免费。按费用规则用已授权最小文本验证，不用图片/视频或可能触发refresh的/test接口盲测。
- Windows交互式计划任务在用户注销后可能不运行；调整登录方式需权限/用户确认，不为保活把凭据写入脚本或关闭安全边界。

## 任务排障入口

- 异步任务在**提交成功、每次提交失败（含重试）、状态迁移、后处理阶段**各写一行 `task_logs`（`stage/level/message/payload`），保留30天，由轮询入口每天清一次；不记每轮轮询原文，避免表失控。
- 查法：`GET /api/task/logs?task_id=...`（或 `upstream_task_id=...`），仅管理员；也可直接查库。`payload.media` 存客户端原始URL，用来回答“参考图到底有没有随请求发出去”。
- `payload.media_fields` 记请求里**出现过哪些**媒体字段（`media`/`images`/`image`/`input_reference`，各几条），`payload.media_types` 按类型汇总。判断“图没发出去”时必须看 `media_fields`：只看 `media` 分不清“客户端没传图”和“传了但被另一个字段挡住”。（2026-11-02 的丢图故障就是靠这两个字段之外的旁证才定性的。）
- `media` 与 legacy 字段（`images`/`image`/`input_reference`）现在是**合并**关系，不再是“media 非空就跳过 legacy”。首帧/尾帧与参考类素材仍然互斥，矛盾入参返回 400 而不是静默择一。
- 参考图在**建单前**做可达性探测（HEAD→Range GET，判 content-type 与图片魔数），失败直接400 `invalid_input_reference`，不建单不预扣。
- **图片 URL 在建单前会被代下载转存**（2026-11-01）：网关把公网图片拉下来转存到自家 staging 暂存图床，再把自家地址交给上游。上游是“直传URL、生成时下载”模式，探测只证明“**网关**能打开”，不证明“**上游机房**能打开”——客户用境外图床时探测能过、上游却拉不到，任务会在生成阶段以 `Failed to download` 失败。转存后上游不再碰客户的图床。
  - 转存在**预扣费之前**完成，失败即拒单，不会出现「先扣后退」的抖动。
  - 暂存图床本身不可用（未配置漫屋渠道）时**降级放行**原 URL，不阻断用户请求。
  - data URL（base64 内联）不转存，数据已随请求体到达。

## 云服务器售卖闸门（`/servers`，2026-12-06）

- 机器是人工排期装机，**卖完一批就整体停售**：目录、报价、挑配置全部照常（客户仍能看到型号与价格），只有点「支付」时才回 `code=purchase_paused` + 「暂无此型号服务器可以使用」。停售期不拦续费与已下单的支付。
- 存储：`options['server_purchase.paused']`（`setting/server_purchase.go` 注册为 `server_purchase` 模块）。**默认值 true**——新部署、漏配、option 行被删都落到「卖不出去」，不接没人能交付的单。
- 切换入口（二选一，都即时生效、不需要发版）：
  - 后台 `/servers` 页面管理员可见的横幅按钮（`Resume sales` / `Pause sales`）；
  - `POST /api/server/provisioning/purchase-switch`，body `{"paused":true|false}`，`AdminAuth`；**空 body / `paused:null` 会被拒**，不许把停售打开。
- 前端同时看 `GET /api/server/catalog` 的 `purchase_paused` 字段做前置拦截，后端仍硬拦（前端只是省掉一次注定失败的请求）。两边文案同源，不会出现两套说法。
- 停售期间给客户唯一的出口是「联系管理员」（复用微信弹窗），不要把页面锁死：客户要先知道「我要的那台多少钱」才好去问库存。

## arcmedia 参考素材域名证书（2026-12-08 换证事故）

`arcmedia.heibaidao.cn` 是 ArcReel 参考素材的 CDN 域名（回源 COS），用 **TrustAsia C1 DV Free 免费证书，有效期只有 3 个月**。证书一过期，**所有带参考图的视频单全挂**：上游（H3/SeetaCloud 网关、new-api `downloadMedia`）拉图时 TLS 校验失败，报 `x509: certificate has expired`，new-api 侧表现为 400 `invalid_reference_image`，整单不建单。

**判断是不是这个故障**：worker 日志里出现 `invalid_reference_image ... tls: failed to verify certificate` 且时间点与证书过期时间吻合 → 就是它。**与 GPU 租约无关**（`REQUIRE_GPU_LEASE=0` + `GPU_LEASE_SHADOW=1`，缺租约只写影子日志）。

### 两个账号、两个密钥，别搞混

| 归属 | 账号 UIN | 持有什么 | 用途 |
|---|---|---|---|
| DNS / SSL | `100046072329` | `heibaidao.cn` 的 DNSPod 解析、SSL 证书服务 | **申请**证书（免费 DV 的 `DNS_AUTO` 要求域名解析与证书同账号） |
| CDN | `100052386731` | `arcmedia.heibaidao.cn` 这个 CDN 域名、COS 桶 | **托管并部署**证书到 CDN |

密钥来源：DNS 账号密钥属主另行提供（不入仓库）；CDN 账号密钥在 ArcReel 的 `.env`（`ARCREEL_COS_SECRET_ID/KEY`）。**仓库与聊天里都不存明文**，用环境变量传给脚本。

### 换证流程（脚本已就绪）

```bash
export TC_DNS_SECRET_ID=... TC_DNS_SECRET_KEY=...   # DNS/SSL 账号
export TC_CDN_SECRET_ID=... TC_CDN_SECRET_KEY=...   # CDN 账号
python3 scripts/rotate-arcmedia-cert.py --status    # 只读，先看现状
python3 scripts/rotate-arcmedia-cert.py             # 申请→签发→上传→部署→公网验证
```

原理链：DNS 账号 `ApplyCertificate`（`DNS_AUTO`，腾讯云自动写 `_dnsauth.arcmedia` TXT）→ 等 CA 签发（1~5 分钟）→ 下载 nginx 包拼 fullchain PEM → **上传到 CDN 账号**拿 `CertId` → `UpdateDomainConfig` 部署到域名（其余开关保持原值：`Http2=on`、`TLSv1.2/1.3`、`Hsts=off`）。

### 两个必须避开的坑

- **别拿在用证书做续费试验**：`ApplyCertificate` 传 `OldCertificateId` 会真的签出**重复证书**并占用账号免费额度。2026-12-08 实测踩到：误对 `heibaidao.cn` 在用证书发起续费，删 TXT 后它反而验证通过变成「已颁发」且**无法取消**（`CertificateNotFoundOrCantCancel`），最后只能确认 `BoundResource` 为空后 `DeleteCertificate` 手动删掉。脚本刻意不传该参数。
- **托管续期跨账号不通**：`DescribeHostCdnInstanceList` 在 DNS 账号下返回空列表（证书和 CDN 域名不在同一账号），且托管要主账号去控制台授权 `SSL_QCSLinkedRoleInReplaceLoadCertificate`。**结论：这个域名无法靠托管自动续期**，只能到期前手动跑脚本。到期时间盯 `certExpireTime`：2026-12-08 换的这张到期 **2027-03-08 19:59:59**。

### 兜底：不要只靠 HEAD 判可达

ArcReel 的 `lib/media_cdn.py::_ref_media_reachable_url` 目前**只按 HTTP 状态码**判断可达；TLS 失败时拿不到状态码，函数会保留原 CDN URL（不换键），坏地址照样流入上游。**TLS 层故障必须靠换证书解决**，HEAD 探测救不了。

## 模型改名/新上架：代码就绪 ≠ 客户能调（2026-12-08 实踩）

新增或改名一个对外模型名，要**三处同时**到位，缺一处客户就是调不通：

| 层 | 位置 | 漏了会怎样 |
|---|---|---|
| 代码 | `megabyaiUpstreamModels` 映射 / 能力表 / `constant.TaskPerCallModels` / `model/pricing.go` 广场白名单 | 映射漏了 → 上游 404；能力表漏了 → 素材超限被上游拒；计费名单漏了 → 按次价被再乘秒数 |
| 数据面 | `models` 目录行 / `abilities` 路由 / `channels.models` 公开清单 / `options.ModelPrice` | **客户调了直接被拒**：`分组 default 下模型 X 无可用渠道（distributor）` |
| 文档 | `docs/agent-guides/channel-contracts.md` 的能力表 | 下一个接手的人按旧契约判断 |

2026-12-08 实例：`T3-seedance-2.5-特惠` 的代码侧在 2026-12-05（提交 `3e0a05021`）就全做完了，但两台生产机的 `models` / `abilities` / `ModelPrice` 里一直没有这个名字 —— 客户调它会直接吃「无可用渠道」，而代码侧测试全绿、看不出问题。补上架走 `scripts/prod-onboard-t3-seedance25-tehui-20261208.sql`（幂等，渠道号自动定位）+ `scripts/prod-price-t3-tehui-20261208.py`。

**为什么容易漏**：`abilities` 是 `channels.models` × group 的笛卡尔积，改 `channels.models` 不会自动同步路由行；`ModelPrice` 存在 `options` 里且进程内有缓存，直改 DB 不刷缓存、要重启才生效（所以定价一律走 admin 接口 `PUT /api/option/`）。

**验证口径**：别用「代码跑通」当验收。用**必然被本地闸门拦下**的非法参数做零成本探针 —— 1080p（该模型只支持 720p）、3 秒（只支持 4–30）、11 张图（只收 10 张）。返回 `invalid_resolution` / `invalid_duration` / `invalid_input_reference` 就证明路由选中目标渠道、且能力边界生效，同时**不触达上游、不扣费**。

## 运维记录边界

固定渠道ID、某日账号数/余额/Token时间、支付订单号、容器磁盘快照和逐秒复盘不再放入口文档。日志、DB与脚本可直接定位的普通故障不另存一份“永久经验”；保留的是会丢数据、重复扣费、错误结算或泄露凭据的条件与护栏。
