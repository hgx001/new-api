# 图片模型：两轨协议与实测边界

涉及 `Nano Banana Pro` / `Seedream 4.5` / `Seedream 5.0 Flash` / `tk-seedream-4.5` / 官方图片线（`gpt-image-2.6-flare`、`gpt-image-2.6-sunburst`）、
`relay/channel/task/manwu` 的图片形态、或 m3only 沙箱组时必读。
价格与当前路由查实际配置（`/api/pricing`、`abilities`），本文只记**协议差异**与**昂贵反证**。

## 两轨协议，不可混用

| 模型 | 协议 | 实测耗时 | 客户侧成本（2026-11-07 口径） |
|---|---|---|---|
| gpt-image-2.6-flare | 同步 `POST /v1/images/generations`，**只回 b64_json、无 url** | ~14s | ¥0.1 |
| gpt-image-2.6-sunburst | 同上 | ~24s | ¥0.15 |
| Nano Banana Pro | 任务协议 `POST /v1/videos` → 轮询 `GET /v1/videos/{id}` → `GET /v1/videos/{id}/content` 取 PNG | ~110s | ¥0.30 |
| Seedream 4.5 | 同上（轮询约 160s，客户端 timeout 至少 300s） | ~160s | ¥0.20 |
| Seedream 5.0 Flash | 同上 | ~50s | ¥0.20 |
| tk-seedream-4.5（TikTok 图片） | 同上（任务协议；官网固定出 4 张，对外只交付 1 张） | ~20s | ¥0.20/张 |

- 后三档走 `/v1/images/generations` 一律 **404** —— 别指望「统一成 images 接口」。
- 成本随价目变动，改价看 `options.ModelPrice`，不看本表。

## manwu（type=66）图片形态硬约束

- 参考图只收**公网 http(s) URL**：data URI → 400 `invalid_input_reference`，不建单不扣费。
- 比例白名单随模型形态：`kindImage` 六档（缺省 16:9）、`kindSeedreamImage` 八档（含「自动」，缺省不下发）。
- 图片形态**拒收** `seconds` / `duration` / `resolution` / `negative_prompt`。
- 张数上限：`kindImage` 10 张、`kindSeedreamImage` 4 张、`kindTikTokImage` 仅 1 张（n>1 → 400 `invalid_count`）。
- `tk-seedream-4.5`（`kindTikTokImage`）：**只做文生图**（任何参考图片/视频/音频一律 400
  `invalid_input_reference`），**没有比例/分辨率/时长/尺寸控件**（传 `ratio`/`aspect_ratio`/
  `resolution`/`seconds`/`size` 均 400 `invalid_request`）。上游 `tiktok-seedream-4-5`。
  官网一次固定出 4 张，但**产品口径只交付 1 张**（`maxTikTokImageCount = 1`）——不要放开 n 倍率。
- 公开名 `tk-seedream-4.5` 进广场白名单（`model/pricing.go`），上游名 `tiktok-seedream-4-5` 不进。
- 消费侧兜底链在 `ArcReelLocalDesktop/scripts/cloud_image_fallback.py`（双协议自动分派，单模型失败一次即切换），配置 `ARCREEL_CLOUD_IMAGE_*`（arcreel 机 `/opt/arcreel/gateway.env`）。

## 参数矩阵实测（2026-11-07，台账 `scripts/prod-ledger-img4-paramatrix-20261107.sql`，¥6.40）

结论仍适用，**未复测**；改动对应渠道前先按本条预期验一次。

- **Seedream 4.5**（dola）：8 档比例 + `count=2` + 参考图全过；**部分档交付低清预览**
  （9:16 216×384/134KB、3:4 288×384、4:3 384×288、ref 384×384），同档其它次为 5–6MB 全清 ——
  疑取图节点抓到站点预览图，未定位。
- **Seedream 5.0 Flash**（doubao）：8 档比例 + `count=2` 全过（1536×1536 ~ 2848×1600）；
  **参考图当时不可用** —— 豆包官网无 `input[type=file]` 上传入口，Worker 硬闸门拒单、
  未提交不扣费，换号无效（页面结构变更后需重新确认）。
- **Nano Banana Pro**（gemini）：比例**只有 3:4 / 16:9 生效**，9:16 与 1:1 都实出 1024×559（16:9 缺省）——
  Worker `buildFillImageParamsScript` 找不到宽高比控件时按设计跳过（`image-params-skipped:aspect-ratio-unavailable`），
  **不报错**。唯一 gemini 账号掉登录后整链排队/取消，须重登。
- new-api 侧负向校验 3/3 通过（免费）：非法比例、`seconds` 字段、data URI 参考图均 400。

## m3only 沙箱组（视频优先级饿死图片时的服务器侧兜底）

用户 id=53 `m3only_user` / token id=166 `m3only受限令牌`（key 前缀 `FOd34WzRQY`），
`model_limits` = `MiniMax-M3.1,Seedream 4.5,Nano Banana Pro,Seedream 5.0 Flash,gpt-image-2.6-flare,gpt-image-2.6-sunburst`，
`unlimited_quota=t`、`cross_group_retry=f`。

专属通道：ch26 MiniMax-M3.1(type 35)、ch29 GPT-Pool-image(type 1，克隆 ch13)、
ch30 漫屋ArcReel-image(type 66，克隆 ch20)。
改动前先备份：`bak_20261107_img_channels` / `bak_20261107_img_abilities`。

## 官方图片线现状（2026-11-29）

- 在售只有 2.6 双变体：`gpt-image-2.6-flare`（¥0.1/张）、`gpt-image-2.6-sunburst`（¥0.15/张）。
  2.5 变体与旧名 `gpt-image-2.5-官方` **已下架**（渠道 models、abilities、目录 status=0、价表条目、令牌白名单同步清）。
- 上游账号已恢复：sub2api group 4 的 `codex-plus-snehitoge828`（account 4）`schedulable=true / status=active`，
  2026-11-29 19:24–20:00 连续出图成功（13–24s/张）；旧名 `gpt-image-2.5-官方`（映射 `gpt-image-2`）的
  503「No available compatible accounts」已不复存在。
- 老机 `api.heibaidao.cn`：ch13（default 组）已启用并挂 4 个 gpt-6 文本档 + 2.6 图片双变体，default 组可直接下单。
- default 组（ch13 `GPT-Pool`）已通；若 ch13 被 `status=2` 手动禁用，广场仍展示但调不通 —— 排查先看 `status`。
- 上游对 size 不严格：请求 `1024x1024` 实收 1536×1024，日志仍记「大小 1024x1024」，按张固定价不受影响。

## h3-image（同步图片）的真实边界（2026-11-29 真机）

- 端点：`image-generation,openai` → 只能走 `POST /v1/images/generations`。走 `POST /v1/videos`
  也能出图，但回执是 `textGenerate` 任务、上游 `qwen_image_21`，响应语义是 video.generation，
  不该当图片链路用。
- 参考图（图生图）走同一个端点，`images: [data URI]` 即可（1×1 PNG 也受理）；文生图与
  图生图是同一模型。
- **`n > 1` 上游只返回 1 张**，按次价也只扣 1 次 → 已改为本地 400
  （`relay/h3_image_size_billing.go` 的 `validateH3ImageRequest`），错误文案要求改成 n=1 重复调用。
  这是「静默少给」，不能让调用方按 n 张处理。
- **尺寸上限 4096×4096**：`size=5000x5000` 曾被受理并真出 4992×4992（27MB），
  越过文档上限且不在价表内 → 同处 400。`1k/2k/4k` token 与 `4096x4096`/`3840x2160`
  的 4K 计费档仍是原口径；认不出的写法不改写、交给上游。
- 校验只作用于 `h3-image`，别的图片模型尺寸语义各不相同，不共用。
