# 无限画布（infinite-canvas）接入

上游：`basketikun/infinite-canvas`（MIT）。本地 fork 与构建目录：`C:/work/infinite-canvas`（本机构建后把静态产物放进老机 nginx 的 `/canvas-app/` 目录；老机不在此编译）。

定位：new-api **顶部导航**的一个入口（`/canvas`），用户用自己的平台令牌在画布里创作，额度/分组/限流全部沿用平台规则；画布本身**没有登录页**，身份完全由 new-api 会话决定。

页面是**整页全屏**：只保留顶部导航，没有首页 hero、没有第二排标签、没有页脚。

## 部署形态

| 项 | 值 |
|---|---|
| 画布容器 | `infinite-canvas:newapi`，`127.0.0.1:3102 -> 3000`，`--restart always` |
| 页面路由 | new-api 的 `/canvas`（前端 `routes/canvas/index.tsx` → `features/canvas`） |
| 静态资源 | 两台 nginx 的 **443 server 块**内 `location /canvas-app/` → `127.0.0.1:3102/` |
| 前端构建 | `ENV VITE_BASE=/canvas-app/`，路由 `basename: import.meta.env.BASE_URL` |
| 源码 | 纯静态站点，无数据库、无登录；作品与渠道凭据都存在**浏览器**里 |

**两个路径必须分开**（踩过）：画布静态站与前端页面路由不能都叫 `/canvas`。nginx 的 `location /canvas/` 会把整个前缀代理给画布容器，前端 `/canvas` 路由就再也进不去（表现：打开 `/canvas` 直接是画布应用，没有页头）。现在页面走 `/canvas`，资源走 `/canvas-app/`。

老机发版：本机交叉编译 / 本机 `docker build` 导出镜像 → 老机 `docker load` 或「`FROM 现有镜像` + `COPY`」重建，**不在老机编译**。

⚠️ Windows Git Bash 构建务必带 `MSYS_NO_PATHCONV=1`（例：`MSYS_NO_PATHCONV=1 VITE_BASE=/canvas-app/ ./node_modules/.bin/vite build`）：不加的话 MSYS 会把 `VITE_BASE` 改写成 `/Program Files/Git/canvas-app/`，产出的 `index.html` 引用 `/Program Files/Git/canvas-app/assets/…` → 浏览器加载 JS 404 →「画布打不开」（2026-12-20 实踩）。验收：`curl -s https://<域名>/canvas-app/ | grep -o 'src="[^"]*"'` 必须是 `/canvas-app/...`。

## 凭据注入（关键契约）

画布原生只有「地址栏 `?baseUrl=&apiKey=`」一条导入通道，密钥会进浏览器历史和访问日志。fork 里改成同源 iframe 调用：

```js
// 画布启动时挂到 window 上；宿主按分组循环调用，一个分组一条渠道
window.__infiniteCanvasApplyChannel({
  baseUrl: 'https://api.heibaidao.cn/v1',
  apiKey: 'sk-…',                     // 当前登录用户的令牌明文
  models: [{ name, capability, scriptId }],
  channelId: 'newapi-<分组>',          // 按分组名固定，重复注入覆盖同一条，不堆重复渠道
  channelName: 'new-api · <分组>',
  groupName: '<分组>',
})
```

- 宿主侧实现：`web/default/src/features/canvas/index.tsx`（取令牌 → `/api/token/` 列表 → `fetchTokenKey` 取明文 → `GET /v1/models` 拿模型清单 → 轮询注入，直到画布挂上入口）。
- **按分组注入，不是一个令牌打天下**：本站文本 / 图片 / 视频模型分在不同分组，只注入「最合用的那一个」会让其它创作标签页是空的。分组内令牌逐个试，某个令牌的分组被判 403 就换同组下一个；`channelId` 固定成 `newapi-<分组>`，每次都覆盖同一渠道，模型清单变了也能刷新。
- 令牌分组为空表示「跟随用户自己的分组」。
- 画布侧实现：`packages/workbench/src/services/channels/injected.ts` + `startup/browser.ts`。
- iframe 必须 `sandbox='allow-scripts allow-same-origin'`（同源注入的前提，oxlint 会对这条规则报错，已就地禁用并注释原因）。
- 顶部导航项由 `hooks/use-top-nav-links.ts` 生成，开关在 `lib/nav-modules.ts` 的 `canvas`（默认显示，后端 `HeaderNavModules` 可置 false 隐藏）。
- `injected.ts` 里对配置 store 用**动态 import**：静态导入会形成 store → channels runtime → 启动流程的循环，运行时拿到 `undefined`（实测白屏，`Cannot read properties of undefined (reading 'state')`）。
- `/v1/models` 必须用裸 `fetch` + `credentials: 'omit'`：走共享 `api` 实例会被换成浏览器会话令牌，服务端收到 web 令牌而不是 API Key（401）。

## 用户零密钥也能用（自动补建）

普通用户不先去「API 密钥」页建令牌，画布进去就该能用。宿主按下面三步补齐，全部在前端完成，注册流程**不**预建令牌（`GENERATE_DEFAULT_TOKEN` 默认关）：

1. 后台「画布模型」清单（选项 `canvas_models`，面板在 `系统设置 → 模型 → 画布模型`）经 `/api/status` 的 `CanvasModels` 下发，形如 `[{model, capability}]`，顺序即展示顺序；只保留模型广场在售的模型，空清单表示「不筛选，全部模型都能选」。
2. 清单里每个模型在哪些分组，由**用户维度**的 `/api/pricing` 决定（`enable_groups` 已按用户可用分组过滤，`all` 映射到用户自己的分组）。`/api/status` 故意不带分组：那是管理员的全量分组表，不该公开，也不代表该用户可用。
3. 用户一条令牌都没有的分组，进画布时自动建一条 `画布 · <分组>`（`unlimited_quota`，不限模型，只绑该分组），建完重新拉清单并注入。保护：同分组 10 分钟冷却（`sessionStorage`）、单次最多补 3 条、建不出来就退回顶部提示让用户自己建。

额度仍是用户余额在扣，自动建的密钥只是「不额外设上限」；哪些模型能用由后台清单决定，不写在这条密钥上。

## 浏览器存储按账号隔离

画布的 IndexedDB / localStorage 按 **origin** 隔离、不按账号隔离：同一浏览器换账号登录会看到上一个人的作品，还能读出他渠道里的 API Key。

- 宿主打开画布时带 `?ns=<用户ID>&v=<时间戳>`（`features/canvas/storage.ts`），画布侧 `utils/storage-namespace.ts` 把它拼进每个存储键（`name@<ns>`）。
- 上线命名空间前的那份共享存储由 `purgeLegacyCanvasStorage()` 清一次（只删没有 `@账号` 后缀的老键）。
- `v` 是一次性缓存号：画布是独立镜像的静态站，只靠缓存头救不了已经缓存的旧 `index.html`。


## 协议脚本（fork 内置）

`packages/model-runtime/src/call-scripts/newapi.ts`，在 `builtin.ts` 里注册：

| 脚本 id | 用途 | 调用 |
|---|---|---|
| `newapi-video` | 视频 | `POST /v1/videos`（JSON：`model/prompt/duration/resolution/ratio/images/media[]`）→ `GET /v1/videos/{id}` 轮询 → 完成后取 `metadata.url`，缺失才 `GET /v1/videos/{id}/content` |
| `newapi-image` | 图片（同步） | `POST /v1/images/generations`，返回 `data[].url` 或 `b64_json` |
| `newapi-image-task` | 图片（任务） | 同提交/轮询，脚本内 `utils.poll` 等到完成返回图片地址 |

**图片有两条互不兼容的协议，选错会 404 或拿到非图片语义的回执**（2026-11-29 生产实测）：

| 模型 | `/v1/models` 声明 | 脚本 |
|---|---|---|
| `h3-image`、`gpt-image-2.6-*` | `image-generation,openai` | `newapi-image`（同步） |
| `Nano Banana Pro`、`Seedream 4.5`、`Seedream 5.0 Flash` | `openai-video` | `newapi-image-task`（任务） |

⚠️ **端点只决定协议，模态必须看名字**。平台把任务协议的图片模型也声明成 `openai-video`，所以「有 openai-video 端点就判视频」会把 Seedream / Nano Banana 绑成视频模型。判定顺序是：`image-generation` 端点 → image；否则名字正则（图片先判）；名字认不出且走任务协议才回落 video（`wan-3.0-yz` 属于这种）。宿主实现见 `web/default/src/features/canvas/capability.ts`（有 node:test 回归）。

⚠️ **首尾帧别塞进 `images`**：metadata 型模型（`minimax_h3_omni`）的 `images` 是**设定参考**（`ref_image_N`），首帧/尾帧必须走 `metadata.first_frame/last_frame`。画布的「首尾帧模式」(`options.mode === "frames"`) 对这类模型改发 metadata，其它模型仍用 `images`。

⚠️ **分辨率不带宽高方向**：画布只发 `480p/720p/1080p`，H3 上游要 `480p横 / 768p竖 / 1080p(1:1)`。网关 `seeta.resolveResolution` 负责补方向（`720p` 即 `768p` 档，按 `ratio`/`size` 推方向），未知档位仍 400。

为什么不能直接用内置 `openai-video`：它按 OpenAI 官方约定发 **multipart**（`input_reference` 传文件），而 new-api 任务接口按 **JSON** 解析，提交阶段就会失败。状态值 `queued/in_progress/completed/failed` 两边一致，可直接映射。

参考图/参考音视频必须**公网 http(s) URL**（走 `utils.toPublicUrl`）：new-api 的渠道拒收 data URI，返回 400 `invalid_input_reference`。

- 浏览器未手填对象存储（设置 → 对象存储）时，`toPublicMediaUrl` 自动回落宿主注入渠道的
  `{baseUrl}/uploads`（new-api `POST /v1/uploads`）：浏览器发裸字节 + `Authorization: Bearer <用户令牌>`，
  网关转投 ArcReel 暂存图床后回公网 URL。用户不填 S3 密钥也能传参考图。
  实现：`packages/shared/src/object-storage.ts` 的 `gatewayObjectStorage`（纯函数，单测 `tests/object-storage.test.ts`）。
- 该接口只有**图片**分支（ArcReel staging 按魔数收 png/jpg/webp，≤ 25MB）；参考视频/参考音频走同一协议会被拒，
  要支持需另开直传（`/v1/files` 预签名）或其它的 COS 通道。
- api2（hh 版）没有 `/v1/uploads` 路由，那边画布传参考图仍不可用（除非另补）。

## 未决 / 注意

- 画布默认模型按 `guessCapability` 猜，可能把视频模型（如 `wan-3.0-yz`）选成默认；不影响功能，真要固定得改 `pickDefaultModel`。
- 图片走任务协议时 `gpt-image-2.5-官方` 不可用（ch13 已禁、OAuth 未恢复），只能用 Seedream / Nano Banana 系列。
- 画布数据在**浏览器本地**：换浏览器/清缓存会丢作品和渠道配置，注入会在下次进入时重新做。
- 演示站 `canvas.best` 会在 2026-12-01 升 1.0 且数据结构不兼容，不要拿演示站当长期入口。

## 画布 Agent 的技能（2026-12-20 上线）

画布原生没有「技能」概念（系统提示词是写死的一段 `instructions` + 用户「偏好设置 → 系统提示词」），
现在补了一层技能机制：

| 部件 | 位置 | 作用 |
| --- | --- | --- |
| 注册表 | `packages/workbench/src/lib/agent/skills/registry.ts` | 技能定义（id / 工具名 / 斜杠 / 适用场景 / 三册规范加载器） |
| 规范正文 | `packages/workbench/src/lib/agent/skills/h3/{core,base,ref}.md` | 由 `?raw` **动态 import**，构建成独立 chunk，不调用就不进主包、也不进上下文 |
| 工具 | `packages/workbench/src/lib/agent/skill-tools.ts`（并入 `canvas-tools.ts`） | `skill_h3_prompt({guide})`：模型按需取 core/base/ref |
| 开关 | `stores/use-skill-store.ts`（localStorage 持久化） | 用户逐个启停；关掉后该技能既不出工具也不出斜杠菜单 |
| 斜杠调用（画布） | `components/agent/agent-chat.tsx` | 输入 `/` 弹菜单、选中后显示技能条；发送时把规范正文注入**本轮**系统消息，保证不跑偏 |
| 斜杠调用（创作页） | `pages/create/components/create-prompt-editor.tsx` | 同一套注册表；斜杠菜单与方向键/回车/Esc **收在编辑器内部**（选中走 `onChange`，与键盘输入同一条链路），创作页 agent 的 `/h3` 由 `use-create-agent.ts` 注入规范 |
| 创作页工具 | `pages/create/create-agent-tools.ts` | `createCreateAgentTools` 合并 skill 工具，系统提示词追加技能一行 |
| 创作页开关 | `pages/create/components/create-agent-settings.tsx` | 与画布共用 `useSkillStore`，关掉即从工具/菜单消失 |
| 选中后收起菜单 | `skills/registry.ts` `skillMenuQuery()` | 命令后**必须保留一个空格**（`/h3 `）：过滤词只认「整段就是 /前缀」，带空格即收起菜单；创作页选中改写回 contenteditable 并派发 `input`，与键盘输入同链路 |

口径：常驻上下文只多一行「可用技能 + 工具名」，规范正文 42KB 一律按需加载；
`/h3` 命令与自动调用走同一份注册表，新增技能只加定义 + 三册 md，不改 agent 主流程。
API 版（api2）与老机共用同一份前端产物，两台都已发（镜像 `infinite-canvas:skill1`）。

## 提示词库内置电商带货来源（2026-12-20 上线）

提示词库（画布节点面板与创作页的「提示词库」按钮）除 GitHub 上的内置图片提示词来源外，新增了一个随画布产物同源的本地来源 `ecommerce-video-prompts`：

| 部件 | 位置 | 说明 |
| --- | --- | --- |
| 数据 | `packages/workbench/public/prompts/ecommerce-video-prompts.json`（构建到 `/canvas-app/prompts/…`） | 285 条 9:16 带货短视频模板：39 个电商品类 × 7 种爆款结构 + 6 类通用模板，源自 Yf040528/ecommerce-video-prompts（MIT） |
| 来源注册 | `packages/workbench/src/services/api/prompt-source-presets.ts` `localSource()` | `builtIn: true`，相对 URL 同源拉取；用户已保存的来源列表合并时按 id 取 enabled，默认 true |
| 增强 | 电商类提示词末尾追加「产品外观与参考图一致、无变形、不闪烁」句 | 通用类（情节/口播/测评/风景/教程/萌宠）保持原文；标签按 电商带货/品类/结构/9:16 可筛 |

更新时机：上游 `templates.json` 版本变了要重跑生成并放回 `packages/workbench/public/prompts/`（`publicDir` 是 `packages/workbench/public`，不是 `apps/web/public`）。

## Wan 3.0 视频提示词技能（2026-12-20 上线）

第二个画布技能，与 h3 同一套注册表 / 开关 / 斜杠菜单 / 按需工具：

| 项 | 值 |
| --- | --- |
| id / 工具名 / 斜杠 | `wan-prompt` / `skill_wan_prompt` / `/wan` |
| 三册 | `core`=工作流；`base`=五段式公式（主体/风格/时间线/BGM/限制，默认册）；`ref`=优化规则 + 参考素材读取 + 10 个真实案例 |
| 目录 | `packages/workbench/src/lib/agent/skills/wan/{core,base,ref}.md` |
| 与 H3 的差别 | `guideLabels` 改为按技能自定义（不再把 base/ref 的 H3 范式名写进通用工具描述）；素材读取按画布能力适配（图片可读；视频/音频/文档读不了，以用户文字为准，不虚构素材内容） |
