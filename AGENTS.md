# new-api 项目约束

DO NOT send optional commentary

Go/Gin/GORM API网关，前端为 `web/default/`（React/TypeScript/Rsbuild）。根文件只放全局硬约束和按需索引；渠道、定价、支付、运维契约分到 `docs/agent-guides/`，命中主题后必读，不全量加载。

## 费用与生产安全

- **未经用户明确允许，禁止任何真实视频生成测试**，包括连通性/计费探针、真实e2e或重复采样。默认用mock单测、历史产物、日志/DB。
- 获准真测也须明确次数/费用，默认最多1条；重跑/扩量另确认。客户端退款、HTTP400/402不保证上游零成本；不能以“探针”名义绕过授权。
- **测豆包（及任何按额度计费的渠道）只要确认任务已送达该渠道即收工**：以渠道任务号/受理回执/日志改派记录为准，不必等视频生成出来。确认送达后立即在燃境 Ai App 的任务管理取消该任务（`src/components/task/TaskManagementTable.vue` → `cancelQueuedTask` → `window.electronAPI.cancelTask`），避免把当天刷新额度耗在等待产物上。
  - 取消只对**本站调度侧**生效：排队中彻底移除；已提交上游的只能释放本地槽位，**上游已受理的生成成本不可撤销**。所以「省额度」省的是**后续/重复生成**，不是已派发那一单。
  - 网关侧无视频任务取消接口（`router/video-router.go` 只有提交/查询/取片），取消只能在 App 端做；跨端验证时先确认受理再决定要不要等。
- 真实付款、改余额、退款、删数据、渠道上下架/调价、发版均须明确范围并最小操作；不能顺手改同渠道其它公开模型。
- 保留工作区他人改动、未跟踪文件与当前分支；不擅自切分支、清理、改Git身份、改写历史或把WIP带上生产。
- 不输出/提交API Key、OAuth票据、密码、私钥、完整env/DSN或含凭据的探针结果。只读排查不自动触发OAuth恢复/真实调用。
- 官网/上游已受理不能因客户端超时就盲重提；交付、计费、生成状态分别验证，防重复扣费和误退款。

## 三项目关系链路

三仓均属本团队，"漫屋"就是 ArcReel（不是第三方供应商）：燃境 Ai App `C:/work/即梦网站/cron_video_brach`（Electron Worker，执行官网）→ ArcReel `C:/work/即梦网站/ArcReel`（建单/派单/钱包/产物托管，gitee 镜像 manwu-agent）→ 本仓库 `C:/work/new-api-src`（维护目录 `C:/work/维护newapi`，对外网关与计费）。链路图与逐层契约见 [远端生成](docs/agent-guides/remote-generation.md)。

- 改链路、模型公开名、参数/参考图覆盖度需同步三端实现及各自说明，不单改一个白名单。
- 开发与生产的token/地址配对；客户端令牌、OpenAPI service token、Worker token不可互用。
- 供应商联调可能还经自家sub2api；按请求ID、模型、时间联合取证，不以自动选渠道/降级成功证明目标渠道可用。

### 新机 api2.heibaidao.cn 的代码在哪（2026-12-18 用户拍板）

**本仓库子目录 `api2-hh-src/` 就是新机线上正在跑的源码快照**（`api2-hh-src/README-source.md` 有完整出处与差异清单）。

- 内容 = hh 版（`gitee.com/singularity-sek/newapi-hh` @ `dafa53485`，2026-12-17）+ 汇付统一收银台移植；线上镜像 `new-api:heibaidao-20261217-huifu`，PG 库 `newapi_hh`。
- **它是独立产品线**：目录内有自己的 `go.mod`，不参与本仓库的构建/测试（`go list ./...` 看不到它）；**绝不能与老机代码互相合并或.cherry-pick**——两台的渠道、模型公开名、定价口径、options 结构都不同。
- 改 api2 只改这份副本（原工作副本仍是 `C:/work/new-api-hh-api2`），发版走自有流程：本地交叉编译 → `scp` 到 api2 `/home/ubuntu/huifu-build/` → api2 上 `docker build`（`FROM` 现有本地镜像，**不在服务器构建前端/不从外网拉 base**）→ 旧容器改名保留后换新容器。**不走 `deploy/README.md` 那套老机流程。**
- 反向约束：**不要**把 api2 的改动写回 `C:/work/new-api-hh`（上游仓库，里面有他人未提交改动）；不要用 hh 的 options/渠道数据反推老机。
- 目录被 `.gitignore` 忽略（未跟踪的本地快照），**勿 `git clean -fdx`**；要不要提交进历史另议。
- 迁移历史（把老用户并入 hh 库、`new-api` → `newapi_hh`、回滚点）存档在 [docs/api2-switch-to-newapi-hh-migration.md](docs/api2-switch-to-newapi-hh-migration.md)，**仅作历史**：其中「双机同镜像」「用 `deploy-backend.sh` 发新机」「两台同一个 compose subnet / COS 桶 / 腾讯云子账户」等口径**一律已失效**，别再照做。
- 本仓库（老机 `api.heibaidao.cn`）的服务器 / 库 / 渠道 / 页面口径见下文「自家生产实例」节；两套数据与部署互不覆盖。
- api2 的服务器 / 域名 / 腾讯云子账户 / COS 桶等**运维事实**仍记在 [docs/new-server-migration-plan.md](docs/new-server-migration-plan.md)（迁移期写的方案，按现状自行复核；本文件不再复述）。

## 后端工程约束

- 业务代码JSON编解码使用 `common/json.go` 包装，不能直接调用encoding/json的marshal/unmarshal；RawMessage/Number等类型引用允许。
- 数据库同时兼容 SQLite、MySQL≥5.7.8、PostgreSQL≥9.6；优先GORM，raw SQL要处理引号/保留列名/布尔值/主库与日志库分支，不引入无回退的专用类型/函数/迁移。
- 不用数据库专属AUTO_INCREMENT/SERIAL代替GORM主键；SQLite迁移不能照搬ALTER COLUMN。业务已决定的布尔默认值不要靠可能跨库漂移的default:true标签反复触发AutoMigrate。
- 客户请求反序列化后再转上游的可选scalar用**指针+omitempty**：未传nil，显式0/false必须保留；不让JSON零值丢弃改变用户请求或计费。
- 代码直接可读、早返回，避免深层控制流；单调用者的机械helper不为缩短函数而抽象，真正领域概念/复杂可测行为/接口或回调可独立成函数。
- 新渠道核对StreamOptions并同步支持列表；未知模型/规格默认明确失败，不悄悄换档。历史兼容例外按渠道契约，不借归档改产品语义。
- 后端测试保护真实行为/协议/资金/兼容性，用确定性表测；不堆随机循环、sleep、只看日志/性能假测试或私有常量/布局断言。
- 新增/重写Go测试使用testify的require（setup/fatal）与assert（非fatal）；fixture显式初始化DB/context/group/settings/cache。清理测试保留有效回归，不为迎合错误fixture改协议。

## 前端与国际化

- 前端使用Bun；具体规则必读 [web/default/AGENTS.md](web/default/AGENTS.md)。classic不是默认工作目录。
- 用户文案使用i18next/react-i18next，English源串作flat JSON key；维护en基准、zh回退及既有fr/ru/ja/vi翻译，不硬编码UI文本。
- 后端i18n保留en/zh。显示-only修改与真实扣费分开，前端不能成为价格唯一来源。

## 自家生产实例 api.heibaidao.cn 调试速查（2026-11-07 用户确认：自家上游，不是第三方）

| 项 | 值 |
|---|---|
| 生产入口 | `https://api.heibaidao.cn`（本仓库代码的生产实例） |
| 服务器 | `ssh -p 877 ubuntu@119.29.253.97`；应用容器 `new-api`（镜像 `new-api-custom:latest`） |
| 数据库 | 容器 `postgres`（库 `new-api`，用户 root）：`sudo docker exec -i postgres psql -U root -d new-api` |
| 维护目录 | `C:/work/维护newapi` |
| 账号池上游 | GPT-Pool = 容器 `sub2api`（`172.18.0.1:8080`，库容器 `sub2api-postgres`，psql 用户/库均 `sub2api`） |

- 路由 = `channels` × `abilities`（group×model×channel_id 笛卡尔积）。**直接改 channels.models 不会同步 abilities**，须手动 INSERT abilities 行；`MEMORY_CACHE_ENABLED=true` 下 SyncChannelCache 每 60s 重建路由，改完等 60s 生效、无需重启。key 一律库内 INSERT...SELECT 复制，不走终端明文。
- **真机测试统一令牌（2026-11-16 用户拍板）**：所有真机视频测试一律用 token **id=144**（user 28 `admin`，非无限额度）。key 从生产库 `SELECT key FROM tokens WHERE id=144` 取、拼 `sk-` 前缀使用，不落仓库、不各脚本自建；提交前查 `users.quota`。
- **图片模型与 m3only 沙箱组**：`Nano Banana Pro` / `Seedream 4.5` / `Seedream 5.0 Flash` 走 `POST /v1/videos` 任务协议（`/v1/images/generations` 一律 404）；官方图片线只留 `gpt-image-2.6-flare`（¥0.1/张）/ `gpt-image-2.6-sunburst`（¥0.15/张），走同步 images 且只回 b64_json（2.5 变体与旧名 `gpt-image-2.5-官方` 已下架）。**default 组已通（ch13 `GPT-Pool`）**。m3only 兜底组 = user 53 / token 166 / ch26·ch29·ch30，改动前备份 `bak_20261107_img_*`。协议差异、参数矩阵反证与未决项见 [image-models.md](docs/agent-guides/image-models.md)。
- **SeetaCloud（ch28，type 70）**：上游=自建 ArcReel-H3 ComfyUI 实例，对外只留 `minimax_h3_omni`（`minimax_h3_v2` 已于 2026-11-08 退役）；参考视频按秒并入计费，输入模式三档由 payload 派生。协议/计费/脱敏细节见 [channel-contracts.md](docs/agent-guides/channel-contracts.md) SeetaCloud 节。
- **部署链路（2026-12-18 起只有老机一家）**：本地提交 → `git push fork main`（远端只有 `fork`，没有 `origin`；api2 不跟随本仓库发版）→ **本机交叉编译 linux 二进制**（`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w"`）→ 老机用「`FROM 现有镜像` + `COPY` 二进制」重建并换容器（**老机不做 go 编译、不做前端 bun build**，见下文硬约束）。老机连不上 github：push 后服务器 fetch 不到会 ABORT，须本地 `git bundle create x.bundle refs/heads/main ^<服务器HEAD>` 经 ssh 管道传入、服务器 `git fetch x.bundle main:refs/remotes/bundle/main` 后再 checkout。⚠️ ssh 管道写文件与后台化组合会把文件截断成 0 字节——传完必须 `wc -c` 验字节数。⚠️ `git bundle` 的正端**必须是引用名**（`main ^<sha>`），裸 SHA 当正端会报「Refusing to create empty bundle」（2026-11-14 实踩）。
- **素材直传 COS（`POST /v1/files`，2026-11-14 上线）**：预签名直传腾讯云，字节不过网关（老机出口 3Mbps，代下载 60s 预算下单图 >4MB 必 400）。流程、路由位置与扩展名白名单同步要求见 [remote-generation.md](docs/agent-guides/remote-generation.md)「素材直传 COS」节。


## 按需必读索引

| 任务 | 先读 |
|---|---|
| 漫屋/ArcReel/Worker、参考图、模型名、文本/产物代理 | [remote-generation.md](docs/agent-guides/remote-generation.md) |
| MiniMax/H3、MegaAI/SD/CapCut/有赞各档、三元巡狩、Wan3规格/计费差异 | [channel-contracts.md](docs/agent-guides/channel-contracts.md) |
| 图片模型（Nano Banana Pro / Seedream / gpt-image）、m3only 兜底组、图片参数反证 | [image-models.md](docs/agent-guides/image-models.md) |
| 模型改名/调价、目录/能力/缓存、上下架、AutoBan恢复 | [pricing-catalog.md](docs/agent-guides/pricing-catalog.md) |
| 支付/回调、补单、额度缓存、兑换码/订阅并发安全 | [payments.md](docs/agent-guides/payments.md) |
| 发布护栏、安全探针、误建撤销、sub2api/OAuth | [production-operations.md](docs/agent-guides/production-operations.md) |
| 无限画布（首页标签页）、iframe 凭据注入、new-api 任务协议脚本 | [infinite-canvas.md](docs/agent-guides/infinite-canvas.md) |
| 实际发布/回滚步骤（单机执行体） | [deploy/README.md](deploy/README.md)（唯一权威流程）；老机按本仓库发版，api2 独立维护 |
| api2 现役源码位置与发版口径（**不属本仓库**） | [api2-hh-src/README-source.md](api2-hh-src/README-source.md)；历史迁移记录 [api2-switch-to-newapi-hh-migration.md](docs/api2-switch-to-newapi-hh-migration.md)（仅存档，其中「双机同镜像」等口径已失效） |
| 有赞上游余额对账、怀疑异常扣款 | `bash scripts/audit-youzan-balance.sh <人工抄的余额>`（在生产服务器执行；节点与用法见脚本头注释） |
| 表达式/动态分层计费 | [pkg/billingexpr/expr.md](pkg/billingexpr/expr.md) |

## 部署与计费硬约束

- **两台各自维护、独立版本（2026-12-17 用户拍板，取代原「双机严格同版本」约束）**：老机 `api.heibaidao.cn`（`ubuntu@119.29.253.97:877`）继续跑本仓库版本；新机 `api2.heibaidao.cn`（ssh 别名 `newapi`）自 2026-12-17 起改跑 **new-api-hh 生产版本**（另一套产品：渠道/价格/前端/后端均为 hh 体系），**不跟随本仓库发版**。
  - 两台版本允许且预期分叉：不再要求同一 commit SHA、不再要求 `md5sum /new-api` 一致、不再有「只发一台＝发版未完成」。
  - 老机发版仍按本仓库 [deploy/README.md](deploy/README.md)；api2 的 hh 版本源码与发版口径见 [api2-hh-src/README-source.md](api2-hh-src/README-source.md)（在 api2 本地 `docker build` FROM 现有镜像，**绝不跑 `deploy-backend.sh`**——那会把它刷回本仓库镜像、毁掉 hh 版）。
  - 数据同样各自独立：两台 DB/options/渠道/COS 凭据/sub2api 账号状态互不同步；不得为「对齐版本」覆盖另一台的数据。
- **老机禁止远程编译（2026-11-27 拍板，2026-12-18 按现状收敛）**：老机根分区 40G、业务数据已占 33G，`docker build` 里跑 `go build`/`bun build` 必把磁盘写满——实测构建到 96% 后 11:00 全机写失败停摆、22 分钟才重启，`new-api` 反复 `Exited (255)`，靠旧容器顶端口才没中断。
  现行流程：**本机交叉编译**（或本机 `docker build` 导出整镜像）→ 二进制 `scp` 到老机 `/home/ubuntu/backup/` → 老机 `docker build`「`FROM new-api-custom:latest` + `COPY <二进制> /new-api`」重建（只写本地层，不跑 go/bun）或 `docker load` 整镜像 → 从**在跑的**容器取 env 快照 → stop/rename 成 `new-api-prev-<ts>` → `docker run` 同参数 → 轮询 `/api/status`。
  验收硬标准：老机 `docker exec new-api md5sum /new-api` 与本次构建产物一致（2026-12-17 起不再与另一台比对，两台已独立维护）。老机动手前 `df -h /` 需 ≥ 5G，不足先清构建残留（builder prune / 旧 prev 容器 / 旧 tag），不许靠重启腾空间。前端脚本也在目标机 `bun build`（临时占约 1G），两者同受此限。命令与回滚序列见 [deploy/README.md](deploy/README.md) 的「老机只 load 镜像」节；`/home/ubuntu/deploy-new-api.sh` 里那条 `docker build` 即事故根源，不再使用。
- **执行体只在 [deploy/README.md](deploy/README.md)**：env 快照完整性、60s 未回落 SQLite、容器替换与自动回滚的判定都在脚本里，本文不复制。禁止临时脚本绕过 canonical 流程，前后端发布路径独立。
- 模型变更**先发版、再改渠道/价表数据**；生产ModelPrice覆盖代码默认，价格与档位倍率/前端单位/最终结算一起核对。
- 下架同步channels.models与abilities，AutoBan恢复同步status与enabled；缓存/目录/卡片是不同链路，不能只改一个字段宣布完成。
- 别名对普通用户所有响应/DTO/日志/产物URL出口遮上游，数据库/管理员原文保留；不在写入层/重试分类前脱敏。
- **内部改派线路代号（T3/T5/kivo 线路、改派线路、原线路、班车）也要遮**，客户可见文案换成中性表述，管理员日志页与统计排除「内部令牌 + 内部线路模型」的记录。但**禁止按模型名单独过滤**：`T3-seedance-2.5-flash` 等名字是客户请求的源模型名，生产上 192 条里 169 条是真实客户单，按模型名筛会藏掉客户账目。文案脱敏的判据必须是「线路代号 + 紧跟失败外壳词」，不能无差别替换。详见 [channel-contracts.md](docs/agent-guides/channel-contracts.md) 的「内部改派线路代号也要遮」节。
- **网络层错误码也要遮**（`net::ERR_*`、`HTTP2_PROTOCOL_ERROR`、裸 Node 错误码、`socket hang up`），客户可见文案换成「网络异常」。只摘线路代号不够 —— 摘完剩下的错误码仍在暴露传输层实现（`net::` 前缀 = Chromium 内核，HTTP2 错误 = 传输层协议）。管理员排障面保留原文。判据只匹配明确错误码形态，**不许泛化**：`logs.id=19457` 的「本线路提示词长度须为…」里那个「本线路」指商品线路，不能误伤。
- 支付入账必须行锁/CAS/同事务幂等；金额十进制算一次，**先入账再回success**，不让合法回调重放重复加额度。

## Project Governance

- 页脚归属必须保留：`footer.newapi.projectAttributionSuffix`及翻译、`Designed and developed by New API`（或其译文）。
- 所有源码版权头 `Copyright (C) 2023-2026 QuantumNous` 与AGPL-3.0要求保留，不为品牌/文档整理删除。
- 创建PR前核对当前git身份与历史主要作者，不改git config；非历史主要作者在PR说明AI生成/辅助，使用 `.github/PULL_REQUEST_TEMPLATE.md`，不另造结构。

## 文档维护

根文件只放全局约束与索引；专题仅保留用户决定、真实协议、昂贵反证、资金/权限/交付风险及未决项。普通已修故障、静态实现清单、过期价格/账号状态、任务号、日志时序与重复复盘直接删除，不改名继续堆。历史追溯用Git；同机制只保留现行口径，配置现查、未验证明确标注。纯文档整理只做静态校验，不启动真实生成/付款/部署。

## 代码探索：先 codegraph（CLI），再 grep

本仓库有 codegraph 索引（`.codegraph/`，2,628 文件 / 4.2 万符号 / 12.7 万边；**索引不会自动跟进** —— 改完代码要能在图里查到，先 `codegraph sync`（增量，实测 1~2s））。**「这块怎么走 / 谁调谁 / 这个符号在哪被用」先问图**，再 grep：

```bash
codegraph explore "<关键词或符号名>"   # 相关符号源码 + 调用路径，一次到位
codegraph query <符号>                # 符号定位（文件:行 + 引用点）
codegraph node <符号>                 # 单符号：源码 + 上游调用者 + 下游依赖
```

- **走 CLI，不走 MCP**：本机实测 MCP 版 `codegraph_explore` 的返回会被 pi 上下文压缩层吃掉（只剩行号/空行），CLI 输出完整。
- 反过来：构建体积 / 耗时 / 接口实测 / 日志 / 线上状态 codegraph 给不了 → 照旧 `bash` 与真机验证。
- **先 sync 再查**：`codegraph sync` 是增量的（实测 1~2s），换分支、批量重构、新加文件之后不 sync 就查不到新符号；怀疑图不对用 `codegraph status`。
