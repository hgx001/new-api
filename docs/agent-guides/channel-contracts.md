# 视频渠道的高风险协议差异

涉及渠道适配、规格、计费、结果解析或别名脱敏时必读；漫屋独立见 [远端生成](remote-generation.md)，价格操作见 [定价与目录](pricing-catalog.md)。档位以当前代码/官方协议核对，本文不复制现价和生产账号清单。

## 通用边界

- 同名家族不等于同协议：按 endpoint、payload、返回形状和计费维度分流，不能只按“视频模型”复用一份载荷。
- 参数先验证并持久到 context，再由构造/计费共用；未知模型/无法表达的规格默认 fail-loud，不静默换档。既有明确兼容例外不能在归档中偷偷收紧。
- 公网 http(s) 素材与 data/blob/本地路径不是一回事，上游要自己取资源的接口不能收到不可达地址。
- 新渠道核对 StreamOptions 支持并更新 streamSupportedChannels；请求可选 scalar 用指针+omitempty 保留显式0/false。
- 明确上游余额不足仍是上游错误，保留触发换渠道/AutoBan的原始语义；对外脱敏不污染内部重试分类。

## MiniMax / Hailuo：v1 与 v2

| | v1 | H3 v2 |
|---|---|---|
| 提交 | `/v1/video_generation`，扁平字段 | `/v2/video_generation`，`content[]` 多模态数组与 role |
| 轮询 | query `task_id` | `/v2/query/video_generation/{task_id}` 路径参数 |
| 成片 | 再 `/v1/files/retrieve?file_id=...` | 直接 `task.content.url` |
| 失败 | v1 base_resp | `type:error` + error 的 type/message/http_code，不含 base_resp |

- 轮询阶段可能没有 RelayInfo/model，按报文特征分流，不靠猜模型名。
- H3 / H3-Max 的分辨率和时长能力不同；首/尾帧与参考素材互斥，数量上限由 V2ModelSpec 校验，不静默降档。
- 纯文生须显式 ratio，不能传 adaptive；素材只收可被上游访问的公网 URL。
- Context-IR 端点 `/v2/h3_context_ir`，载荷 model 仍为 `MiniMax-H3`；返回 `content.prompt`，按文本结果交付，移除预置空 url。
- v2按有效时长与分辨率倍率计费，基础价是该模型最低档；Context-IR按次。不同模型基准档不能混用。
- Validate 阶段必须 `StoreTaskRequest`，否则构造拿不到参数，计费也可能静默只收1秒。
- `insufficient_balance_error/http_code=402` 保持上游失败身份，不包装成本端参数错误。

### 语音：ASR 与 TTS（2026-11-28 上架，官方直连 type=35）

| | 语音识别 | 同步 TTS |
|---|---|---|
| 对外模型 | `asr-1.0` | `speech-2.8-hd` / `speech-2.8-turbo` |
| 客户入口 | `POST /v1/audio/transcriptions` | `POST /v1/audio/speech` |
| 上游端点 | `/v1/speech_to_text`（multipart） | `/v1/t2a_v2`（JSON） |
| 上游计费 | ¥2.50/小时（按 `duration`） | ¥3.5 / ¥2.0 每万字符 |
| 本站计费 | ¥0.5/小时 | ¥3.5 / ¥2.0 每万字符 |

- ASR 表单必须**白名单重建**（model / response_format / timestamp_level + file）：`temperature`、`prompt` 等 OpenAI 参数会被上游判非法。
- **`language` 是请求头**（BCP-47），不是表单字段；写进表单不会报错但也不生效。
- ASR 必须走 `channel.DoFormRequest`：`DoApiRequest` 不转发客户请求的 Content-Type，
  multipart 的 boundary 丢失后上游把 body 当空表单，报 `invalid params ... missing required parameter model`。
- `response_format` 的 `text` 上游没有，归一到 `json`；`srt` / `vtt` 原样透传。
- 上游回执 `{text,duration,segments,n_speakers,trace_id}` 要转成 OpenAI 形状；**`trace_id` 不外泄**。
- 客户侧参数错误（缺 `file`）必须回 **400 invalid_request**，不能用普通 error —— 那会被上层归成 `convert_request_failed` + 500，既错状态码也可能计入 AutoBan。
- TTS 的 **`output_format` 只接受 `hex` / `url`**，不是音频格式：把 OpenAI 的 `response_format=mp3`
  透传上去直接 400。现在固定取 `hex` 直回二进制（`url` 会把客户 302 到上游 CDN，既泄露货源又过期）。
  音频格式走 `audio_setting.format`（mp3/wav/flac/pcm），Content-Type 跟着格式走。
- **voice 兜底**：OpenAI 的预置音色（alloy/nova/...）MiniMax 不认识，回 `2013 empty field`；
  现在空值或预置名一律落 `male-qn-qingse`，客户自建 voice_id 原样透传。
- 计费单位：转录沿用 `service/token_counter.go` 的时长口径（**1 分钟 = 1000 token**，1 小时 = 60000 token）；
  `¥ = token × ratio ÷ 500000 × 7.3`，所以 ¥0.5/小时 → `ratio = 0.5707762557077626`。
- TTS 用我们的文本 token（= 输入 rune 数）计费，`ratio × 14.6 = ¥/1M token`；
  ⚠️ 上游「1 个汉字算 2 个字符」，所以纯中文时我们只收上游成本的一半。
  **用户 2026-11-28 拍板：就这样，不加倍**（保持 hd `23.972602739726027` / turbo `13.698630136986301`）。
  若将来要成本对齐，把 ratio 加倍即可（hd `47.945205479452055`、turbo `27.397260273972602`）。
- 广场单位显示：ASR 卡片按 token 显示成 `¥8.3333/1M`，TTS 显示成 `¥350/1M`，
  与客户心智的「/小时」「/万字符」不一致 —— 已在 `models.description` 里写明换算与真实单价，
  是否改成单位显示**待定**。

**真机实测（2026-11-28，token id=144，共 4 次成功调用 ≈ ¥0.0048）**

| 调用 | 输入 | token | quota | 折合 |
|---|---|---|---|---|
| ASR json | 2.06 秒静音 mp3 | 50 | 29 | ¥0.00042 |
| ASR json | 4.5 秒语音 mp3 | 83 | 47 | ¥0.00069 |
| ASR verbose_json | 同上 | 83 | 47 | ¥0.00069 |
| TTS turbo | 17 个汉字 | 17 | 233 | ¥0.0034 |

- 转录 token = `ceil(秒数)/60×1000`：2.06 秒 → 3 秒 → 50 token；4.5 秒 → 5 秒 → 83 token。
- 折回小时价：60000 token × 0.5707762 = 34247 quota = **¥0.5/小时**，与牌价一致。
- TTS 17 token × 13.69863 = 233 quota，输出 73KB mp3、Content-Type `audio/mpeg`。
- 预扣费是实际值的 10 倍（如 285 vs 29），结算后回冲；查余额要看结算后，不要看调用瞬间。

## 号池（sub2api）与 GPT 官方图片模型

- 号池 sub2api 2026-11-28 从 0.2.3 升到 **0.2.21**：图片桥接主模型已上游化（`SUB2API_IMAGES_MAIN_MODEL`，compose 里设 `gpt-5.6-luna`），
  DefaultModels 已含 2.5/2.6 四变体 —— 旧的三段自定义补丁**全部不再需要**。
- 图片驱动模型被上游 plan-gated 是常态：基础名先挂（gpt-5.4-mini → 5.5 → 写死 5.6-luna），带 `-sol/-luna/-terra` 后缀的存活更久。
  出问题时先看号池日志里的 `model_not_found`，改 env 重启即可，不要重建镜像。
- 构建（本机无 docker → 本地出二进制，服务器套最小层）：
  `pnpm build`（前端产出 `backend/internal/web/dist`）→ `CGO_ENABLED=0 GOOS=linux go build -tags embed -trimpath`
  → 服务器 `FROM <上一版镜像>` + `COPY sub2api /app/sub2api` + `chmod 755` → compose 改 tag `up -d --no-deps sub2api`。
  品牌（天幕号池 + logo）已在源码里，重建不会丢；合规文本仍写 Sub2API 属正常。

| 模型 | 官网真名 = 本站公开名 | 本站价 |
|---|---|---|
| 2.6 写实 | `gpt-image-2.6-flare` | ¥0.1/张 |
| 2.6 插画 | `gpt-image-2.6-sunburst` | ¥0.15/张 |

- **只留 2.6 双变体（用户 2026-11-29 决定）**：官方图片线只卖 `gpt-image-2.6-flare` + `gpt-image-2.6-sunburst`；2.5 变体（`gpt-image-2.5-flare` / `gpt-image-2.5-sunburst`）下架 —— 渠道 models、abilities、目录 status、价表条目、m3only 令牌白名单**同步清**，不留残行。
- 价目口径：flare ¥0.1/张（quota 6849）、sunburst ¥0.15/张（quota 10274）；价在 `ModelPrice`（USD 口径，¥÷7.3）+ `setting/ratio_setting/model_ratio.go` 默认值两处同源。
- 上游对 `image_generation` 工具里的模型名**不做校验**（假名也出图），所以验证真实性必须靠 `/v1/models` 清单 + 实际出图，不能只看 200。
- 旧名 `gpt-image-2.5-官方`（映射 `gpt-image-2`）已失效并清理；它的失败根因是 Codex 链路驱动模型被写死且账号不支持，与模型名无关。
- 客户侧入口仍是 `POST /v1/images/generations`，返回 `b64_json`（PNG，约 1.8-2 MB/张），按张固定价结算。
- ⚠️ 上游对 size 不严格：请求 `1024x1024` 实收 1536x1024，日志仍记「大小 1024x1024」，按张固定计价不因此变化。
- **路由现状（仅老机，2026-12-18）**：`api.heibaidao.cn` default 组已恢复（ch13 `GPT-Pool` 带 4 个 gpt-6 文本档 + 2.6 图片双变体）；m3only 组走 ch29 `GPT-Pool-image(m3only)`。api2 已换 hh 产品线，本仓库这套渠道口径不适用于它。

已下架（用户 2026-11-28 决定「GPT 文本只留 6.x」）：`gpt-5.2/5.3-codex-spark/5.4/5.4-mini/5.5/5.6*`。

## GPT-6 文本档位（2026-11-28 上线）

| 模型 | 官网 in/out per 1M | ratio | 号池实测 |
|---|---|---|---|
| `gpt-6` | 官网无单独条目，按 sol 档 $2/$10 | 1.0 | ✓ |
| `gpt-6-sol` | $2 / $10 | 1.0 | ✓ |
| `gpt-6-luna` | $0.10 / $0.50 | 0.04 | ✓ |
| `gpt-6-astra` | $10 / $50 | 5.0 | ✓ |
| `gpt-6.1-sol` | $2 / $10 | 0.8 | ✓ |
| `gpt-6.1-terra` | $1.00 / $5.00 | 0.4 | ✓ |
| `gpt-6.2-sol` | $2 / $10 | 0.8 | ✓ |
| `gpt-6.2-astra` | $8 / $40 | 4.0 | ✓ |

- ⚠️ **ratio 列是「官网价 × 0.8」后的本站价**（2026-12-12 用户决定：所有在售文本模型按官网价打 8 折；
  完整口径与官网价快照见 [定价目录](pricing-catalog.md) 的「文本模型统一口径」节）。
  上表的官网价**会变**：2026-11-28 实查时 luna 还是 $0.05/$0.25、terra $0.50/$2.50，
  2026-12-10 官网已翻倍为 luna **$0.10/$0.50**、terra **$1.00/$5.00**（sol/astra 未变）。
  改价前必须重新实查官网，不能沿用本表旧值。
- ⚠️ **判档必须逐个后缀实测**：裸名 `gpt-6.2` 返回 `model_not_found`，但 `gpt-6.2-sol`/`-astra` 都正常；
  同理 `gpt-6.1` 不支持而 `gpt-6.1-sol`/`-terra` 支持。裸名不代表整档。
- 官网有价但号池不供（禁止上架，挂了必 503）：`gpt-6-cyber` $20/$100、`gpt-6-rosalind` $10/$50。
- 未登记 ratio 的名字会回落 37.5（$75/1M）—— 上架前必须确认 `ModelRatio` 有值。

## MegaAI（type=64）/ wan-3.0、T3 / T1-seedance-2.5 与 m5 / m1 两档

时间线：2026-10-26 wan-3.0 与别名 seedance2.5-特惠 停售；2026-11-10 按「广场零卡片渠道全删」**退役 type=64**（删注册分支/端点声明/取件代理/前端下拉，并加建渠道闸门）；**2026-11-23 重新接入**同一上游 `newapi.megabyai.cc`，上架 `T3-seedance-2.5`；**2026-11-24 下架 T3**，同渠道换成按秒计费的 `seedance-2.0-fast-m5` / `seedance-2.0-m5`；**2026-11-30 重新上架 T3**（上游规格已变：只剩 720p、¥3.8/次 → 对外 ¥4.8/次）；**2026-12-02 同渠道接入 `T1-seedance-2.5-720`**（同上游另一档商品，720p 单档、按次 → 对外 ¥4.5/次）、**同日接入 `T5-seedance-2.5`**（上游 ¥5.5/次、支持全比例 → 对外 ¥7/次）；**2026-12-04 接入 `T3-seedance-2.5-flash`**（母本同价同上游的新档，720p、素材上限 10/5/5 → 对外 ¥4.8/次；母本 12-03 起上游返回 409「模型维护中」）；**2026-12-05 改名/双挂**：新增对外壳 `T3-seedance-2.5-特惠`（上游映射到 flash），并把旧名 `T3-seedance-2.5` 也改成落 flash（三个名字都对外可用，能力统一 10/5/5、同价 ¥4.8/次）；**2026-12-19 接入 `seedance-2.6-m3`**（按秒 + 分辨率档 + 参考视频加价）；**2026-12-20 接入 `T1-seedance-2.6-flash`**（按条 ¥4/次，720p 单档、4–30 秒、图 ≤10 / 音 ≤5、**不支持参考视频**）；**2026-12-22 接入 `seedance-2.0-fast-m1` / `seedance-2.0-m1`**（按秒 + 480p/720p 两档，上游 0.07/0.14 与 0.09/0.19 元每秒 → 对外各档 +¥0.04/秒，**参考视频总秒数按同价并入计费时长**）。**2026-12-23 新增聚合商品 `seedance-2.6-flash`**（优先便宜 m1、失败兜底贵 m3，定价按 m3）、**同日接入 `seedance-2.6-flash-m1`**（对外名**保留 flash**，480p/720p/1080p 三档按秒，上游 0.09/0.15/0.40 → 对外各档 +¥0.05/秒）、**同日 `seedance-2.6-m3` 随上游改价重算**（720p 0.10/0.19 → 0.16/0.32，1080p 未变；对外改为各档 +¥0.05/秒：720p 0.21/0.37、1080p 0.45/0.83）。适配器包 `relay/channel/task/megabyai` 不得整体删：youkou（type=59）靠它拿「按次计费」。

现行能力（`megabyaiCapabilities`，按模型区分，不再用全局常量）：

| 模型 | 分辨率 | 时长 | 素材上限 | 计价 |
|---|---|---|---|---|
| `seedance-2.0-fast-m5`（在售） | 480p / 720p | 4–15 秒，**必填**（缺则 400） | 图 ≤9 / 视频 ≤3 / 音频 ≤3 | **按秒 + 分辨率档**：对外 480p ¥0.20/秒、720p ¥0.39/秒（倍率 1.95） |
| `seedance-2.0-m5`（在售） | 480p / 720p | 4–15 秒，**必填**（缺则 400） | 图 ≤9 / 视频 ≤3 / 音频 ≤3 | **按秒 + 分辨率档**：对外 480p ¥0.25/秒、720p ¥0.48/秒（倍率 1.92） |
| `seedance-2.0-fast-m1`（2026-12-22 接入） | 480p / 720p | 4–15 秒，**必填** | 9 / 3 / 3 | **按秒 + 分辨率档 + 参考视频秒数并入**：对外 480p ¥0.11/秒、720p ¥0.18/秒（倍率 1.6364）；上游 0.07 / 0.14 元每秒 |
| `seedance-2.0-m1`（2026-12-22 接入） | 480p / 720p | 4–15 秒，**必填** | 9 / 3 / 3 | **按秒 + 分辨率档 + 参考视频秒数并入**：对外 480p ¥0.13/秒、720p ¥0.23/秒（倍率 1.7692）；上游 0.09 / 0.19 元每秒 |
| `T3-seedance-2.5`（2026-11-30 重新上架；**2026-12-05 起执行落 flash**） | **720p 单档** | 4–30 秒 | **10 / 5 / 5**（随执行侧收窄，原母本口径 30/10/10） | **按次一口价 ¥4.8/次**；不进 `megabyaiResolutionTierModels`，`EstimateBilling` 返回 nil。母本上游自 12-03 起 409「模型维护中」，旧名映射到 flash |
| `T1-seedance-2.5-720`（2026-12-02 接入） | **720p 单档** | 4–30 秒 | 30 / 10 / 10 | **按次一口价 ¥4.5/次**（用户口径「定价 4.5 一条」）；不进分辨率档/按秒集合，`EstimateBilling` 返回 nil |
| `T1-seedance-2.6-flash`（2026-12-20 接入） | **720p 单档** | 4–30 秒 | **10 / 0 / 5**（不支持参考视频；图音参考） | **按次一口价 ¥4.00/次**（用户 2026-12-20 口径「定价 4 块一条」）；不进分辨率档/按秒集合，`EstimateBilling` 返回 nil；参考视频本地 400（`ForbidReferenceVideo`） |
| `T3-seedance-2.5-flash`（2026-12-04 接入） | **720p 单档** | 4–30 秒 | **10 / 5 / 5** | **按次一口价 ¥4.8/次**（与母本同价）；不进分辨率档/按秒集合，`EstimateBilling` 返回 nil |
| `T3-seedance-2.5-特惠`（2026-12-05 改名/新增） | **720p 单档** | 4–30 秒 | **10 / 5 / 5** | **按次一口价 ¥4.8/次**；对客「特惠」壳，`megabyaiUpstreamModels` 显式映射到 flash（上游无同名商品，不配映射会 404）；三个名字（旧名 / 特惠 / flash）执行侧全部落 flash |
| `T5-seedance-2.5`（2026-12-02 接入） | **720p 单档** | 4–30 秒 | 30 / 10 / 10 | **按次一口价 ¥7.00/次**（上游 ¥5.5；用户口径「定价 7 元一条」）；上游写明**支持全比例**（T3 只有 16:9/9:16/1:1），本站不拦画幅；不进分辨率档/按秒集合 |
| `seedance-2.6-m3`（2026-12-19 接入；**2026-12-23 随上游改价**） | 720p / 1080p | 4–30 秒，**必填** | 10 / 5 / 5 | **按输出秒 + 分辨率档 + 参考视频加成**：对外 720p ¥0.21（无参考）/¥0.37（带参考）、1080p ¥0.45 / ¥0.83 元/秒；上游（12-23）0.16/0.32、0.40/0.78，各档 **+¥0.05**（旧口径 +¥0.10 已作废；旧价 720p 带参考 0.29 已低于上游 0.32） |
| `seedance-2.6-flash-m1`（2026-12-23 接入） | 480p / 720p / 1080p（缺省 480p） | 4–30 秒，**必填** | 10 / 5 / 5 | **按秒 + 分辨率档**，参考视频只并入计费秒数、**不改单价**：对外 480p ¥0.14、720p ¥0.20、1080p ¥0.45 元/秒（上游 0.09/0.15/0.40，各档 +¥0.05）。**对外名保留 flash**：上游另有同族更贵商品 `seedance-2.6-m1`（0.58/秒、支持 4K），去 flash 会撞名 |
| `seedance-2.6-flash`（2026-12-23 新增**聚合商品**） | 480p / 720p / 1080p（缺省 480p） | 4–30 秒，**必填** | 10 / 5 / 5 | **优先便宜的 m1**（`seedance-2.6-flash-m1`，适配器内显式映射，不走恒等映射 —— 上游同名的 `seedance-2.6-flash` 是 0.1852/秒 的贵档）；确定未受理的失败（4xx/5xx，排除 408/425/429/499/504/524）**兜底一次贵的 m3**（`seedance-2.6-m3`），计费仍按商品口径。对客定价按**贵的 m3**：720p ¥0.21（带参考 ¥0.37）、1080p ¥0.45（带参考 ¥0.83），480p 只有 m1 能跑、沿用 ¥0.14。**480p 不兜底**（m3 目录无 480p 档）。计费秒数跟 m1 口径（参考视频总时长并入），只算输出秒会在长参考视频单上倒挂 |
| `wan-3.0-megabyai-retired` | 480p / 720p / 1080p | 不校验 | 10 / 5 / 5 | 归档，无路由 |

- 定价口径（2.0 的 m5 / m1 四档）：上游各分辨率价 **+¥0.04/秒**（m1 同 m5，用户 2026-12-22 口径）；2.6 的 m3 / flash-m1 是 **+¥0.05/秒**（用户 2026-12-23 口径「每个档位加价 0.05」，m3 也改成 0.05）；基准价写 480p 秒单价（`defaultModelPrice`），720p 倍率在适配器（`m5*` / `m1*ResolutionSizeRatio`），两处成对改。MegaAI 的 m5 两档已于上游下架（2026-12-22 实查 /api/pricing 已无），但价格与代码保留，便于旧订单对账。
- 协议：`POST /v1/videos` 提交、`GET /v1/videos/{id}` 轮询、`GET /v1/videos/{id}/content` + Bearer 渠道密钥取片。参数统一用 duration/ratio/resolution/referenceImages|Videos|Audios，不与 seconds/size/image/input_reference 混用。
- **成片地址与响应体一律对客口径**（2026-11-23 首次修正，2026-11-24 补齐）：上游轮询回执里的 video_url / url / result_url / metadata.final_video_url 指向它自己的对象存储（R2，路径里带 `hailuo-video`），还带 `billing_amount`（**上游成本**）与 `upstream_task_id`。两次拦截：adaptor 的 `ParseTaskResult` 留空 Url（轮询层落成 `/v1/videos/{本站ID}/content`），`ConvertToOpenAIVideo` **按白名单重建** `GET /v1/videos/{id}` 的响应（只留 status/progress/seconds/size/created_at/completed_at + metadata.url 代理），不"修补"上游回执。原直链在库里/管理员视图仍可见。
- 按次模型只能带 size 倍率，**不能带 seconds**；按秒模型（m5 / m1）**必须同时给 seconds 与 size** —— 只给 size 会按 1 秒收钱（少收 3/4）。
- **m1 两档 + `seedance-2.6-flash-m1` 的参考视频秒数要计费，m5 两档与 `seedance-2.6-m3` 不计秒数**（2.6-m3 是参考视频改**单价**，见上表；2026-12-22/12-23 实查上游价目）：m1 上游口径原文是「带参考视频：按单价计费，计费时长 = 生成时长 + 全部参考视频的实际总时长」，所以这两档在 `megabyaiRefVideoSecondsBilledModels` 里，validate 阶段走 `probeMegabyaiReferenceVideoBillingSeconds`（探测失败 **fail-loud 400**，因为计费依赖秒数），context 键 `wan30ReferenceVideoSecondsContextKey` 由 `EstimateBilling` 并入 `seconds`。m5 上游写明参考视频不计费，继续走 `checkWan30ReferenceVideoSeconds` 那条「探测失败放行」的纯限长门控 —— 两条口径不可互换：给不计费的档做 fail-loud 探测会误拒合法请求，给计费档放行则是每单按秒白送成本。
  - 可预期的客户可见差异（刻意保留）：m1 带参考视频时，素材地址必须满足生产 FetchSetting（公网 http(s)、默认只许 80/443），且必须能解出 MP4/MOV 的 mvhd 时长；否则本地 400（不扣费、不 AutoBan）。m5 同一地址会放行。不得为了“别拒单”改成探测失败计 0 秒 —— 那就是少收。
### seedance-2.0fast：豆包 Fast 优先、失败兜底 m1（2026-12-22 用户口径）

- **改名 + 换口径**：公开名 `seedance-2-0-fast` → **`seedance-2.0fast`**，旧名**立即停用**
  （从 spec 表、广场白名单、价表与生产库删除）。这不是「同一批规格换名字」：
  旧名跑 4–30 秒、卖 1080p、不分档计价；新名只跑 **4–15 秒**、只卖 **480p / 720p**
  （未指定显式下发 480p）、只收参考图（≤9 张），1080p / 16 秒起 / 参考视频音频一律本地 400。
  所以旧名不能当兼容别名放行（等于用新价卖旧规格）。
- **价目**：480p ¥0.11/秒、720p ¥0.18/秒（ModelPrice 只写 480p 基准 `0.11/7.3`，
  720p 由 manwu `doubaoFast720PRatio = 0.18/0.11` 乘回；改价两处成对改）。
  `EstimateBilling` 必须同时给 `seconds` 与 `size`（漏 size = 720p 按 480p 收，每单少收 ¥0.07/秒）。
- **两条链路同价同档**：主链路豆包官网 Fast（manwu ch20，上游真名不变
  `doubao-seedance-2-0-fast-260128`），兜底链路 `seedance-2.0-fast-m1`（MegaAI ch33，
  480p ¥0.11 / 720p ¥0.18，与 m1 自身价表同值）。所以兜底不改客户账单，任务/日志/计费原点
  仍是 `seedance-2.0fast`（`RouteOriginModel`）。
- **兜底规则**（`controller/relay_task_fallback.go`）：执行模型是 `seedance-2.0fast` 时，
  上游报错（4xx 拒绝 / 5xx 错误，均视为未受理，2026-12-23 用户拍板）→ 重选 m1 渠道、整轮重提**一次**；
  仅 408/425/429/499/504/524（提交结果未知/限流/客户端断开）不兜底；本地校验 400 不兜底；
  拿不到源口径 `seconds`/`size` 不兜底（否则按 m1 价表扣）。兜底轮用源口径覆写
  `ContextKeyRouteBillingSeconds` / `ContextKeyRouteBillingSizeRatio`。
- **后台开关** `seedance_20_fast_doubao_enabled`（`/api/video-route/policy/seedance-20-fast-doubao`，
  管理后台「豆包优先」卡，两个渠道抽屉都渲染）：**nil = 默认开**（豆包优先）；
  显式 false 时 `middleware/seedance20fast_doubao_route.go`（挂在所有规则之后、`Distribute` 之前）
  把执行模型直接改成 m1，豆包一个请求都不发。用指针而不是 bool：bool 零值会让
  升级当天「没配过」被读成「豆包已关闭」。
- **路由层能力闸门**：所有豆包改派最终走 `rewriteBodyForDoubaoWithDuration`，
  目标为 `seedance-2.0fast` 时先验 4–15 秒 / 480P/720P / 参考图 ≤9，
  超出的请求**放弃改派**（留在源链路），而不是改写到会本地 400 的链路。
- 生产库（老机）用 `scripts/prod-rename-seedance20fast-20261222.sql`：channels 20 模型清单逐
  token 换名、abilities 删旧插新（default 组）、models 卡片改名+新描述、ModelPrice 换 key；
  备份表 `bak_20261222_fast_*`。
- **标准版参考图上限 9 张**（2026-12-23 补齐）：官网 Video 档上限 9，第 10 张会被静默丢弃；
  而且兜底目标 `seedance-2.0-m1` 也只收 9 张 —— 之前标准版落在「全局 10 张」之外，
  10 张的单在豆包侧丢图、在兜底轮还会被 m1 本地 400。现在两档都按 9 张显式拒绝。
- **2.0 标准版同一套设计**（2026-12-22 用户口径「同样的」）：`seedance-2-0` 也改成
  「豆包官网标准版优先、失败兜底 `seedance-2.0-m1`」，并且**放开 480p**：
  480p ¥0.13/秒（ModelPrice 基准 `0.13/7.3`）、720p ¥0.25/秒（`doubaoStandard720PRatio = 0.25/0.13`），
  4–15 秒、只收参考图（≤9）、1080p 本地 400、未指定显式下发 480p。
  旧口径是「固定 720p、¥0.25/秒」（显式 480p 直接 400），已废弃。
  兜底与 fast 档走同一条回路的同一套守卫（上游报错 4xx/5xx、源口径 seconds/size 覆写、
  `RouteOriginModel` 同步 context key），只是目标换成 `seedance-2.0-m1`。
- **两个后台开关互相独立**：`seedance_20_fast_doubao_enabled` /
  `seedance_20_std_doubao_enabled`（`/api/video-route/policy/seedance-20-fast-doubao`、
  `/api/video-route/policy/seedance-20-std-doubao`），两者均 **nil = 默认开**。
  两档上游成本不同（fast 0.07/0.14、标准 0.09/0.19），停一条不该连坐另一条；
  中间件 `middleware/seedance20doubao_route.go` 按「模型 → 开关」表逐条判定。
- 路由层能力闸门（`rewriteBodyForDoubaoWithDuration`）只对 `seedance-2.0fast` 收紧；
  标准版仍是 480P/720P 全量，但改派时长同样受 4–15 秒约束（源商品口径）。

- ⚠️ 交叉项目：ArcReel 的 CapCut 模型别名表里也有 `seedance-2-0-fast → cp-seedance-2.0fast`，
  那是 **CapCut 平台路径**的归一（不同商品、不同上游）；本仓库的 `seedance-2.0fast` 走
  doubao 平台，两者不能互相顶替。

- **T3 只有 720p**（2026-11-30 上游口径，480p 档已取消）：传 480p/1080p 本地 400；客户不传分辨率时用能力表的 `DefaultResolution` 显式下发 720p（不能落回 wan-3.0 的 480p 兜底）。比例上游现收窄到 16:9/9:16/1:1，本站仍透传不拦截。
- **T1 与 T3 是同一上游的两个独立商品，不是别名**：上游名都是自己的名字（T1 带 `-720` 后缀，与对外名一致，渠道无需 model_mapping），能力表各自一份、价格不同（¥4.5 vs ¥4.8）。两者都只有 720p、都按次一口价，`megabyaiUpstreamModels` 里各映射到自己 —— 不要合并成一个键，否则改价/改档会互相带偏。T1 的比例上游收 21:9/16:9/9:16/1:1/4:3/3:4、提示词 ≤15000 字符、默认出声音且**不允许关闭**，本站一律透传不拦。
- **T1-seedance-2.6-flash（2026-12-20）**：上游原文「仅支持 720p，时长 4–30 秒，按条计费。支持文生视频、首帧、首尾帧和图音参考，最多 10 张图片、5 段音频。不支持参考视频、视频编辑和延长。支持 16:9、9:16、4:3、3:4、1:1、21:9。」按次 ¥4.00/次；能力表另设 `ForbidReferenceVideo`，带参考视频本地 400；顶层 `videos` 也纳入收集，避免被静默丢弃后绕过门控。与 T1 2.5 / T3 不是别名，不互相映射。
- **T3-flash 与母本 T3 同价同上游，但既不是别名、能力也不同**：flash 素材上限 10 图 / 5 视频 / 5 音频（母本 30/10/10），各自一份能力表，照抄母本会让 11 张图的请求本地放行、上游拒单。flash **必须**在 `megabyaiUnifiedContractModels` 里：不在就会退化成 Sora 原样透传（客户的 size/seconds/images 不会被翻译成 resolution/duration/referenceImages，参考图丢失、档位语义失效，且没有任何本地门控）。
- 按秒档缺时长直接 400：上游用自己的默认值而我们按 1 秒计费、或我们编一个默认值，两种都是静默错价。
- 能力门控 fail-loud：不存在的档位/越界时长一律 400，不静默降档或截断。
- 客户可见文案（模型描述、错误消息）不得出现上游平台名/域名；`megabyai`/`megaai` 在 `upstreamVendorLiterals` 里。公开模型名里的 `-m5` / `-m1` 是上游商品名（老板口径沿用），不属渠道名。

### seedance-2.6-m3：对外名去掉 flash（2026-12-19）

- **对外名** `seedance-2.6-m3`，**上游真实商品名** `seedance-2.6-flash-m3`
  （用户 2026-12-19 口径「命名把 flash 去掉」）。渠道 33 的 `model_mapping` 与代码兜底表
  `megabyaiUpstreamModels` 都必须配；漏配时对外名会原样发给上游 → 404。
- 上游目录（`/api/pricing`，2026-12-23 实查）：720p / 1080p、4–30 秒、10 图 / 5 视频 / 5 音频、
  按输出秒计费，**参考视频只影响单价**（720p 0.16 / 0.32、1080p 0.40 / 0.78 元/秒；
  2026-12-19 时是 0.10 / 0.19，720p 两档涨过）。
- **计费四档**（用户 2026-12-23 口径「各档加 0.05」）：对外 720p 0.21 / 0.37、
  1080p 0.45 / 0.83 元/秒。基准价（720p 无参考 0.21）在 `defaultModelPrice`，其余三档由
  `seedance26M3SizeRatios` / `seedance26M3RefVideoSizeRatios` 乘上去（`EstimateBilling`
  返回 `size = 目标价 ÷ 基准价` 与 `seconds`）。
  ⚠️ 上游「带参考视频溢价」在两个分辨率下比例不同（1.9 vs 1.95），所以倍率必须按分辨率各配一份，
  不能用单一「参考视频倍率 × 分辨率倍率」相乘 —— 1080p 带参考会少收。
- **参考视频有无的判定在 `ValidateRequestAndSetAction` 写 context**，`EstimateBilling` 复用同一份结果，
  保证「计费档位」与「实际下发的参考视频」同源。
- **只接常规生成**（文生 / 首帧 / 首尾帧 / 多素材参考）。上游写的「视频编辑 / 延长（只计新增秒数）」
  没有对应入参语义，不接、也不在对客文案里承诺。
- **对客日志与报错里的 flash 一律摘掉**：客户买的名字不含 flash，`RedactUserLogFlash` 的
  带版本规则已从写死 `2.5` 放宽到 `2.x`（覆盖上游 `2.6flash` 连写形态），版本号用捕获组原样保留。
- 回滚：老机库 `bak_20261219_seedance26_*`（channels / abilities / models / options 四张表各一份）。
- 历史契约见 [历史接入记录](../channel/megabyai-wan3-integration.md)；其中价格/上线状态是带日期记录，当前业务以代码、已授权配置和本指南为准。

- 旧（已归档）：`wan-3.0` 与 `wan3.0-video` / `wan3.0-video-官网` 是不同公开名，不互相覆盖。别名 `seedance2.5-特惠` 实际上游仍是 wan-3.0，必须经 model_mapping 或兜底表翻译。
- 参数契约集合、分辨率分层计价集合、锁档集合使用**精确模型名**，不前缀匹配相近 Seedance 名。
- wan-3.0 **按次+分辨率档**，不是按秒；EstimateBilling只有size，没有seconds。归一失败400，未指定时用明确480p并显式下发，避免账实档位不同。
- 别名固定按次、无倍率，锁720p/30s；请求其它档位明确400，不静默降清晰度/拉时长。锁档只作用别名，不能带偏 wan-3.0。
- 参数翻译成上游 duration/ratio/resolution/referenceImages/referenceVideos/referenceAudios，不与 seconds/size/image/input_reference 混用，不透传原始JSON。
- 同时有 input_reference 和 images 时须按该渠道多图语义合并；不能让通用Sora单图解析覆盖整组参考图。素材上限与数字/字符串seconds兼容看当前验证代码，校验与下发同源。
- 结果兼容多个URL/失败字段及 succeeded 等状态；未知非空状态保守继续轮询，不误报成功/失败，也不能解析失败后永远卡非终态。
- 取片先排除本站代理路径防自递归；外部CDN直链不带渠道密钥，需回源上游/content时才带key。
- 上游R2签名直链曾为24h有效，本站不缓存字节；代理地址不等于永久托管。需要长期留存须另做转存，不能承诺永久可下。
- 上游实际回执的 billing_amount/currency/status 是实扣凭据，不用价表独证；查上游任务保留 task_ 等真实前缀，不裁剪ID。
- 详细接入证据见 [历史接入记录](../channel/megabyai-wan3-integration.md)；其中价格/上线状态是带日期记录，当前业务以代码、已授权配置和本指南为准。

### 别名的所有普通用户出口都要遮上游

数据库及管理员保留原文，只在HTTP/DTO/用户日志出口处理：

- 提交 model 改对外名；提交失败、fail_reason、消费/错误日志不漏真实上游名、渠道名或地址。
- Task DTO 的 upstream_model_name 改别名，data 回执不暴露上游任务号/成本/地址。
- result_url 和 OpenAI `GET /v1/videos/{id}` 的 URL/metadata 重建为本站 `/content`，失败/未完成不造产物地址；不能只改DTO漏掉原始OpenAI回执。
- 上游URL应整体摘除，不留半遮半露域名，也不把URL区段当受保护区域跳过脱敏；短词如 ali 要词边界，避免误伤 invalid/validate。
- 不在 TaskErrorWrapper、写入层或重试分类前改原文；否则余额错误换渠道失效且管理员无证可查。
- 只对明确别名集合生效，其它模型原样；验收用合成任务/日志比对普通用户与管理员出口，不跑付费生成。
- 档位名也是身份：上游报错会点名真实的**执行档**（`prime`、`flash`）。`prime` 仅对别名模型摘（对客户公开售卖 prime 档）；`flash` 判据是**客户买的模型名里有没有 flash**（客户买 `cp-seedance-2.5flash`/`el-gemini-1.2flash`/`Seedream 5.0 Flash` 时保留，买 `seedance2.5-特惠`/`seedance-2-5`/`el-seedance-2.5` 时摘），因为非别名模型同样会被改派到 flash 档。分销商品牌词（`hooksai` 等）与渠道词同口径全局换成「上游」。

### 内部改派线路代号也要遮（2026-12-08）

站内三条手动改派线路（T3 flash / T5 / kivo）会写进 Worker 侧的失败文案外壳：

```
T3 线路生成失败：…      改派线路产物物化失败：…      原线路确认未受理，…
班车生成失败：…（旧代号）  kivo 线路提交失败：…      T5 线路生成失败：…
```

这些代号出现在**客户可见**的日志与任务失败原因里，等于告诉客户「你的单被改派到了哪条内部线路」，而线路代号反过来就是货源与调度策略。已在 `model/log_internal_route_redact.go` 处理：

- **文案出口**（`RedactInternalRouteShell`）：把线路代号换成中性表述「内部调度链路」，失败原因本身原样保留。覆盖客户日志（`formatUserLogs` 的 Content 与 `Other.reason`）、任务失败原因（`TaskModel2Dto` / OpenAI 视频 API / 提交失败 `TaskError`）。管理员任务 DTO（`TaskModel2DtoForAdmin`）保留原文。
- **记录出口**（`applyInternalRouteLogFilter`）：管理员「用量日志」页与统计里，排除「令牌属于 root/admin 账号 **且** 模型属于内部改派线路」的记录，避免截图外流时连模型名带渠道号一起外流。管理员要深挖仍可查库。

⚠️ **只摘代号不够** —— 摘完线路代号，同一条文案里剩下的网络层错误码仍然暴露实现细节：

```
改派线路产物物化失败：net::ERR_HTTP2_PROTOCOL_ERROR
```

`net::` 前缀直接说明我们跑在 Chromium 内核上，`ERR_HTTP2_PROTOCOL_ERROR` 直接说明传输层是 HTTP/2 且连接被重置。两样拼在一起 = 内部改派链路 + 我们的传输层实现，一起给了客户。

已在 `model/network_error_redact.go` 处理：

- **文案出口**（`RedactNetworkError`）：把网络层错误码换成中性表述「网络异常」。覆盖 `net::ERR_*`、`HTTP2_PROTOCOL_ERROR`（含 `HTTP-2-PROTOCOL-ERROR` 等分隔符变体）、裸 Node 错误码（`ECONNRESET`/`ETIMEDOUT`/`EPIPE` 等）、`socket hang up`。出口与 `RedactInternalRouteShell` 完全一致（客户日志 Content 与 `Other.reason`、任务 `fail_reason`、提交失败 `TaskError`）。
- ⚠️ **管理员排障面保留原文**：`GetAllLogs` 原始数据与 `TaskModel2DtoForAdmin` 不走这条 —— 排障时必须知道究竟是 HTTP2 协议错还是连接重置。
- ⚠️ **判据宁漏勿误伤**：只匹配明确的错误码形态，不做泛化。`net::` 前缀是 Chromium 的命名空间，一眼可辨；裸错误码必须全大写全词（正常英文句子里不会出现 `ECONNRESET`）；`socket hang up` 是 HTTP 客户端的固定短语。生产实测 `logs.id=19457` 的「本线路提示词长度须为 1 至 2000 字符」里那个「本线路」指**商品线路**（上游报错原文），**不能**被误伤 —— 脱敏判据因此要求线路代号后面必须紧跟失败外壳词。

⚠️ **不能按模型名单独过滤**（这是最容易踩的坑）：

| 口径 | 生产实测（近 30 天） |
|---|---|
| T3/T5/kivo 四个模型名的记录总数 | 192 |
| 其中令牌属于管理员账号的（内部记录） | 23 |
| 其中令牌属于真实客户的（**必须保留**） | **169** |

`T3-seedance-2.5-flash` 等名字**本身就是客户请求的源模型名**（客户下单的就是它，`route_origin_model` 为空时源模型即它本身），日志与计费都必须照实显示 —— 那是客户自己的订单。按模型名一刀切会把 169 条客户账目一起藏掉，客户对账会缺记录，比"多露一行文案"严重得多。

⚠️ **上游平台名按白标口径一律不出现在出口**（2026-12-09 老板口径「tk 平台的字眼过滤掉，别的不变」）：

```
TikTok 远端为图生视频链路，至少需要 1 张参考图，本次派单 0 张，任务未提交   ← 实测 logs.id=38253
远端为图生视频链路，至少需要 1 张参考图，本次派单 0 张，任务未提交          ← 过滤后
```

这条文案的源头在 Worker（`cron_video_brach/electron/remote/RemoteTaskAdapter.ts` 的
`_emitFailed`，另有 `tiktokSchedulerRunner.ts` / `DomPlatformScheduler.ts` 一批同形文案）。
两边分工：

- **Worker 源头**（`shared/publicErrorText.ts` 的 `BRAND_REPLACEMENTS`）：对外
  `userMessage` / 本地 `lastError` / 账号面板里直接删掉 `TikTok`；内部 `error` 字段、
  trace、`diagnosticLog` **一字不改** —— 排障时看那里就知道是哪个平台。
- **网关出口**（本节）：兜第二道 —— 历史数据（Worker 没改前写的）、其它渠道同形文案、
  客户日志 / 任务 DTO / OpenAI 视频响应 / 提交失败报错。

排查路径：Worker trace → ArcReel `remote_generation_jobs.error_message`（内部原文）→
网关库里 `tasks.fail_reason`（上游已删词时这里也是干净文案，平台身份不回传）。

实现：`model.RedactUpstreamPlatformWords`（词表 `upstreamPlatformWords`，扩白标就加
展示名）。**只在客户可见出口删词，数据库与管理员面保留原文**（2026-12-09 原则：
「开发排查要知道，只是用户看不到」）：

| 面 | 行为 |
|---|---|
| 客户日志（`formatUserLogs` 的 Content 与 `Other.reason`） | 删词 |
| 客户任务 DTO（`TaskModel2Dto` 的 `fail_reason`） | 删词 |
| OpenAI 视频 API 错误（`redactAliasOpenAIVideo` / `replaceOpenAIVideoModel`） | 删词 |
| 提交失败报错（`respondTaskError`） | 删词 |
| `tasks.fail_reason` / `logs.other.reason` / `task_logs`（库） | **原文** |
| `GetAllLogs`、`TaskModel2DtoForAdmin`（管理员） | **原文** |

⚠️ **不要写进 `NormalizeFailureReason`**：它产出的是 `tasks.fail_reason`，写在那里
等于连管理员一起删，排障时查不到到底是哪个平台失败的。

**只删平台展示名这个词**，其余文案（原因、动作、素材/时长限制）逐字保留；
没命中时原样返回（不动空白，也不改措辞）。

⚠️ **只删大写展示名 `TikTok`，不动小写 `tiktok`**：Worker 的 `platformDisplayName()`
返回的就是 `TikTok`；而小写 `tiktok` 是平台 id / 域名 / 上游模型名的一部分
（`ads.tiktok.com`、`tiktok-seedance-2.0`、`tiktok-symphony`），一刀切会把客户
看到的地址与模型名删成残句。这是与线路代号同一条「宁漏勿误伤」口径：将来若
Worker 改用小写写文案，宁可漏删，也不改坏标识符。

⚠️ 平台名与线路代号/网络错误码不同点在于：**管理员面保留原文**（它不是要给客户看
的字段，但排障需要），所以历史记录无需清洗 —— 老日志在客户出口读时就会被删词，
管理员查库仍是原文。

⚠️ **文案脱敏必须带失败外壳词**：判据是「线路代号 + 紧跟失败外壳词（生成失败/提交失败/改派失败/产物物化失败/失败/确认）」。无差别替换会把客户自己写的正常句子改成"这条 内部调度链路很快"。同理，「T3-seedance-2.5-flash」这类模型名在正文里**不跟**失败外壳词时一律不动 —— 客户的模型名必须原样保留（用于对账）。

⚠️ 实现注意：Go 的 regexp 走 RE2，**不支持前瞻 `(?=)`**（`MustCompile` 会直接 panic）。失败外壳词用**唯一**捕获组 `${1}` 带回 —— 不能各分支各带一个捕获组，否则非首个分支匹配时 `${1}` 为空串，失败外壳词会被整个吞掉。

## 三元巡狩：实时与拼车工作流不同

- 工作流名需与上游精确匹配（全角括号/空格等也有意义）；按模型选择工作流，不默认回落到拼车档。
- 实时 prime 不换成次日发车的 offline 工作流；慢速档是另一公开契约。不能为便宜上游把实时货交成次日货。
- 开放API不含参考视频/首尾帧字段时，卡片/教程不能继续承诺支持；存在于别家协议不等于此API能表达。
- prime历史契约固定30s/1080p、方向由ratio/size确定；其越界时长/分辨率原有兼容行为为忽略，不在归档中擅自改成400。其它模型分别按各自profile处理。
- 上游可售目录与本地更严的合并素材限制都要核对；搬渠道保留 group/priority/weight，自动同步不保证替你重建 abilities。

## Wan3 官网：参考视频参与计费

- 有参考视频时计费秒数 = 输出秒数 + 每段参考视频时长分别四舍五入后的和，不向上取整，音频不按这条相加。
- 视频时长探测在 validate 阶段，失败明确400；不能拖到无错误返回值的 EstimateBilling 后默默只收输出秒数。
- 参考视频最多5段，单段1–15s、总长≤15s；输入视频总时长+输出≤30s。参考音频数量/大小有上限，但本地目前不探音频时长，不把“上游会校验”写成“本地已覆盖”。

## 有赞 Wan3：标准版仅收参考图 + 规则九音视频改派（2026-11-15/16）

- 有赞上游 2026-11-15 切换后，标准版 wan3.0-video 的 media 仅接受 reference_image（上游文档原话）；促销族（seedance2.5-特惠/活动）落标准版执行，同样受限。**prime 直连不受此限**（有赞 prime 路由仍收音视频）。首尾帧更早（2026-10-28）已取消。
- youzanwan3 adaptor 对 prime 外的所有模型主动拦参考视频/音频，报错文案明确指向「去掉素材或改用支持的模型」——这是设计内拒单，不是缺陷。
- 2026-11-16 起规则九把这类请求改派 cp-seedance-2.5（CapCut 链路 2026-11-15 起音视频可透传；促销族三个 CapCut 出口统一 2.5 满血档，豆包 seedance-2-5 的备胎仍是 2.5flash）：触发面 = 促销族源模型 + wan3.0-video 直连；准入与改写复用 prepareCapcutRoute（1080P / 2–3 秒 / 首尾帧 / data URI 素材仍留源链路吃 400，原因准确）；三态开关 ref_av_capcut_enabled 默认开、不受规则总开关连坐（IsAnyRouteEnabled 单独判定）。

## 有赞 wan-3.0-pro：按条计价 + 分辨率分档（2026-11-18）

上游文档 https://api.youzan666.vip/docs/ （2026-11-17 版）契约，与标准版
wan3.0-video **不是同一套**，adaptor 里按模型名分支处理（`isWan30ProModel`）：

- 时长 4–30 整数秒，不传默认 5；显式越界本地 400（不吸附、不改派）。
- 分辨率 720P / 1080P；size 只有 `1280x720 / 720x1280 / 1920x1080 / 1080x1920`。
  客户照抄文档只传 `size` 时用 `resolutionFromWan30ProSize` 反推档位，
  **不能**让它落到 `normalizeResolution` 的默认 720P —— 那是「收 720P 的钱给 1080P」。
- 画幅仅 16:9 / 9:16，缺省 16:9（不是 standard 的 adaptive，上游不认）。
- 素材走顶层 `images` / `videos` / `audios` 数组（旧字段 `image`/`videos`/`audios`
  也会并入）。上限 10 / 5 / 5、合计 20，与 `maxReference*` 常量一致。
  参考视频、参考音频**放行** —— 不要套用标准版「仅 reference_image」那道闸。
- 计费：按条 ¥5.0（720P）/ ¥7.0（1080P），与时长无关。`EstimateBilling`
  只返 `{"size": ratio}`，**绝不能带 seconds**（带了就是 ¥5 × 30 = ¥150）。

⚠️ **最容易踩的坑：按条计价 ≠ 按次免倍率。**
本项目里这是两个概念：前者看是否配了 `ModelPrice`（`quota_type=1`），
后者看 `constant.IsTaskPerCallModel`。`relay_task.go` 对按次档会**清空全部倍率**
（`mergeEstimatedRatios` / `applyBillingRatios` / `resolveSubmitQuota` 三处），
而 pro 的 1080P 售价靠的正是 size 倍率。把 pro 加进按次名单 → 1080P 静默
按 ¥5.0 收（¥7 少收 ¥2，约 28.6%，无报错）。`TestWan30ProNotInPerCallSuppressionList`
钉住这条前提。

上架台账：`scripts/prod-wan30pro-20261118.sql`（渠道 17 `models`、`abilities`、
`ModelPrice` 基准价、`models` 卡片描述）；调价台账
`scripts/prod-wan30pro-price-20261118.sql`（2026-11-18 由 ¥4.5/¥5.5 调为
¥5.0/¥7.0，只改 `ModelPrice` 与卡片描述）。改完等 `SyncChannelCache` /
`SyncOptions` 的 60 秒周期生效，不用重启容器。

## 有赞 hk-wan3：有声成片默认开、参考视频不计费（2026-11-19/20）

上游 https://api.youzan666.vip/docs/ 的 `hk-wan3`（WAN3 官渠）。

- 参数形态 `resolution`(小写) + `ratio`，**不是** size；时长 4–30 整数秒，缺省 5；
  画幅 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / auto；素材走 `media`（顶层三数组也并进去）。
- **成片音轨必须显式开**：上游 `audio` 布尔值**默认 false**，不传就交付无声片
  （2026-11-19 实测：同参数 1,733,466 B 纯视频 vs 1,795,562 B 带 AAC 44.1k 双声道）。
  `buildHkWan3RequestBody` 无条件下发 `"audio": true`；只有 metadata 里
  `with_audio=false` / `audio_output=false` 才关。注意本站 `TaskSubmitReq.Audio`
  是**参考音频 URL 字符串**，接不了上游文档里那个布尔 `audio` —— 客户传
  `"audio": true` 会在解码阶段 400，别把两个字段混为一谈。
- **参考视频不额外收费**（2026-11-20 老板口径）：`EstimateBilling` 对 hk-wan3
  只取生成秒数，**不并入** `refVideoSecondsContextKey`。参考视频仍在 validate
  阶段探测时长（上游能力约束：单条/合计 ≤15 秒、带参考视频时生成 ≤15 秒），
  只是不进售价。同渠道其它按秒模型（wan-3.0-yz 等）仍是「生成 + 参考视频」。
- 售价：**480P ¥0.168/秒**（基准档，ModelPrice=0.0230136986）/ 720P ¥0.25 / 1080P ¥0.48。
  ⚠️ 2026-12-03 用户把 480P 由 ¥0.18 下调到 ¥0.168，**其它两档绝对价不变**。
  480P 是基准档（最低价档）→ 改它必须同步改 720P/1080P 的相对倍率
  （0.25÷0.168=1.488、0.48÷0.168=2.857），否则那两档会跟着涨/跌。
  售价钉在 `youzanwan3_setting.FixedPrices`（同步任务只告警不改价），
  ModelPrice 与 `Ratios` 每次同步按 FixedPrices 重算，三处必须同改。
- 上架/描述台账：`scripts/prod-hk-wan3-square-20261120.sql`（双机各跑一次，
  幂等；含 `channels.models` / `abilities` / `ModelPrice` / `YouzanWan3Pricing`
  / `models` 卡片与描述）。广场展示还需 `model/pricing.go` 的
  `isAllowedPricingModel` 与前端 `isPerSecondModel` 同时放行，否则要么不显示、
  要么把 ¥/秒 挂成「/次」。

## 有赞 wan3.0-video-px：按条计费，促销族常驻新目标（2026-12-05）

> **2026-12-06 更新：已上架为独立商品——固定 720P、¥4.5/条**（老板口径）。
> 变更点（其余条目仍有效）：
> - **ModelPrice** `0.6164383561643836`（= 4.5/7.3）；`youzanwan3_setting.FixedPrices`
>   钉死 `{"wan3.0-video-px": {"720P": 4.5}}`——同步任务的 FixedPriceModels 分支
>   每次都会用这个价覆盖上游成本，上游改价改不动对外报价。
>   `Markup` 保底键 `{"720P": 1.0}`（上游 720P 成本 3.5 + 1.0 = 4.5，拿掉
>   FixedPrices 也不跳档）、默认 `Ratios` `{"720P": 1.0}`。
> - **分辨率固定 720P 单档**：`wan30PxResolutions` 收窄为 `["720P"]`、
>   `wan30PxResolutionSizeRatio` 收窄为 `{"720P": 1.0}`（基准档从 480P 换成 720P）。
>   直连显式 480P / 1080P → 400（`validateWan30PxExplicitResolution`：480P 卖
>   4.5 亏 1.5、1080P 毛利归零，两档都不卖）。**改派来的请求不拦**——特惠的
>   1080P 拒单与 480P 升档语义在源模型层已经处理。
> - **已登记 models 表上广场**（双机）：描述写明固定 720P / ¥4.5/条 / 2-30 秒 /
>   画幅 6 档 / 素材 10 图 5 视频 5 音频 / 成片带音轨。
> - 促销族常驻改派路径不受影响：对客仍按源模型 ¥0.20/秒 结算，
>   `EstimateBilling` 改派分支照旧回源补 `seconds`。

公开名 == 上游 ID `wan3.0-video-px`，上游卡片名「WAN3限量（额度每天 9 点刷新）」。

- **按条 + 分辨率档计价**：480P ¥3 / 720P ¥3.5 / 1080P ¥4.5 **每条，与时长无关**，
  参考视频不额外收费。上游 `/api/pricing` 的计费式就是
  `requests*3 / *3.5 / *4.5`（2026-12-05 实查）。
- 请求体与 hk-wan3 同形：`seconds` + `resolution`(**小写**) + `ratio` + `media`；
  时长 **2–30 整数秒**（缺省 5）、画幅 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / **adaptive**
  （认 adaptive，**不认** hk-wan3 那套 `auto`）；素材 10 图 / 5 视频 / 5 音频（合计 ≤20）；
  **支持首帧、不支持尾帧**；`audio` 上游默认 **true**（与 hk-wan3 相反，仍显式下发）。
- **用途：只做促销族母本 `seedance2.5-特惠` 的常驻执行链路**（原 hk-wan3）。
  对客仍按源模型 ¥0.20/秒 结算，所以 `EstimateBilling` 在「路由改派」时回源模型
  口径补 `seconds`；直连（无 `RouteOriginModel`）只报 size 倍率，**不乘秒数**。
- 未配 `ModelPrice`（不上架/不单卖）：`ListModels` 会按 `HasModelBillingConfig`
  过滤，普通客户看不到；直接调用在价格阶段 400。⚠️ 只有 `admin`（id 28，
  `accept_unset_model_ratio_model=true`）能看到它 —— 别用 144 号令牌直连 px
  做测试，那会按 37.5 倍率的 token 口径计费，等于白拿。
- 常驻改派的配套闸门（换目标必须一起换）：画幅具体比例白名单 + **档位名白名单**
  （`auto` 请求必须留在源链路，否则会被 px 回落成 16:9）、尾帧闸（px 不收尾帧）、
  时长下限 2 秒（`promoResidentTargetMinSeconds`）。
- **额度每天 9 点刷新**（不是豆包/hk 系的凌晨 2 点），用完即拒单、无自动恢复：
  它是保可用性的兜底链路，成本上限由老板接受（17.5 秒以下的长单会亏，用户
  2026-12-05 明确「不设盈亏下限，全部改派」）。
- 上架/切常驻台账：`scripts/prod-wan3px-resident-20261205.sql`（双机各跑一次，
  幂等；含 `channels.models` / `abilities` / `Seedance25TeHuiRoute30s.promo_resident_model`）。

## 有赞 z-seedance-2.6：SD2.6 按秒 + 参考秒并入（2026-12-19，2026-12-20 对外名去 flash）

- **对外名 `z-seedance-2.6`，上游真实商品 ID `o-seedance-2.6-flash`**（用户 2026-12-20 口径「把 flash 去掉」；2026-12-23 替换：旧上游 ID `z-seedance-2.6-flash` 已从有赞目录下架，提交报 503 no available channel）。
  渠道 17 的 `model_mapping` 与 `relay/channel/task/youzanwan3/constants.go` 的兜底映射
  （`upstreamModelFor(zSeedance26Model) → zSeedance26UpstreamModel`）都必须配到位；
  漏配时对外名会原样发给上游 → 404。报错/日志里的 flash 由 `RedactUpstreamText` /
  `RedactUserLogFlash` 统一摘除（模型名改成不含 flash 后即时文案也会自动过滤）。
- 上游目录（`/api/pricing`）：「Kivo Seedance 2.6 Flash，720P、1080P，4–30 秒。
  最多 10 张图、5 段视频、5 段音频。按成片与参考视频合计秒数计费。」
  `billing_expr`：720p `0.079 × (output_seconds + input_video_seconds)`、
  1080p `0.354 × (…同上…)` 元/秒（none 时不加参考秒）。
- 对外定价与 `seedance-2.6-m3` **相同**（用户 2026-12-19 口径「定价一样」）：
  720P ¥0.20/秒、1080P ¥0.50/秒；**参考视频秒数并入 `seconds`**（与上游 present 同构）。
  `EstimateBilling` 走通用「seconds + size」路径，**不能**加进「参考视频不另计时长」白名单
  （hk-wan3 / kivo / happywan-orbi / z-happywan-prime 那一组）。
- 能力：只有 720P / 1080P 两档（显式 480P / 4K 由
  `validateZSeedance26FlashExplicitResolution` 本地 400）；4–30 秒、不传默认 5 秒；
  素材 10 图 / 5 视频 / 5 音频（分类型与合计 20 都与站内默认一致，无需特判）；
  参考视频合计 ≤30 秒（SD2.5 家族口径）。
- ⚠️ 上游 `/v1/models` **没有** `unitPrice / resolutionPrices`（价格只在 `/api/pricing` 的
  `billing_expr` 里），所以动态调价同步会把它当「缺价」跳过；售价只认
  `defaultModelPrice["z-seedance-2.6"]` + `zSeedance26ResolutionSizeRatio`（2.5），
  改价两处必须成对改。
- 渠道 `model_mapping` 保持 `{}`（映射由 adaptor 的 `upstreamModelFor` 负责，**不要**再配重复映射）。
- **请求体（2026-12-19 审查修正）**：与 `seedance-2.5-kivo` 同形（同 `kivo_seedance26_flash`
  profile）—— `duration`（整数）+ **小写** `resolution`（上游 enum 只有 `720p`/`1080p`）
  + `ratio`（SD 六档、缺省 16:9，不落 `adaptive`）+ `media` 数组；顶层 `videos`/`audios`
  同 kivo 一并并入 `media`；参考音频合计上限同 kivo 取 30 秒。之前漏登记 body 分支会落到
  `wan3.0-video` 的 `seconds`（字符串）+ 大写 `"720P"`，上游对不上档位枚举。
- 回滚：老机库 `bak_20261219_zseedance26_*`（channels / abilities / models / options）。

### 促销族母本 seedance2.5-特惠 全量改派 z-seedance-2.6（2026-12-20 用户口径）

- 用户口径：「把 2.5 特惠全部路由到 z-seedance-2.6，不路由豆包了，兜底也不要选客美和有赞 hk-wan3」。
- 落地（生产 `options.Seedance25TeHuiRoute30s` 的 `source_overrides["seedance2.5-特惠"]`）：
  - `seconds_rule_enabled=false` 停规则一（豆包 2.5）；
  - `short_rule_enabled=false` 同时停规则六豆包 Fast 与促销族自营短档（两条都要过该源闸门），
    `promo_short_own_enabled=false` 同步关闭；
  - `promo_resident_model="z-seedance-2.6"`（原客美 tj `wan3.0-video-tj`）；规则八总兜底保持关闭。
  - 规则二/三/七/九按源覆盖已是 false，不改。
- 中间件对 `z-seedance-2.6` 常驻目标的契约（`middleware/seedance_route_promo_resident.go`）：
  - 画幅白名单为 SD 家族六档（含 21:9，**不含** `auto` / `adaptive`）；
  - 素材校验走 `youzanwan3.ValidateIncomingMedia(req, "z-seedance-2.6")`（10 图 / 5 视频 / 5 音频 / 合计 20）；
  - 首尾帧不收（留在源链路）；时长下限按源商品售卖口径 5 秒；交付档钉 720P。
- 接不住的请求留在源链路（不再落豆包 / 客美 / hk-wan3）：显式 1080P（源商品本来 400）、
  `auto`/`adaptive` 画幅、带 `first_frame`/`last_frame`、素材超限、目标无可用渠道。
- 计费仍按源模型 `seedance2.5-特惠`（720P ¥0.20/秒，参考视频秒数并入），`RouteOriginModel` 记源模型，改派不改对客价。
- 需先发布二进制再改库（旧二进制的常驻目标校验走客美默认分支）。执行脚本
  `scripts/prod-tehui-route-zsd26-20261220.sql`（仅老机库），回滚表 `bak_20261220_tehui_zsd26_option`。

### z-seedance-2.6 提交失败兜底 seedance-2.6-m3（2026-12-20 用户口径）

- 口径：`seedance2.5-特惠 → z-seedance-2.6` 的请求失败后，再重新发一次到
  `seedance-2.6-m3` 提高成功率；不新增配置开关，只在 controller 重试回路的
  `tryTaskSubmitFallback` 实现（`controller/relay_task_fallback.go`）。
- 触发边界：
  - 执行模型 = `z-seedance-2.6` **且** `RouteOriginModel = seedance2.5-特惠`；
    直连 `z-seedance-2.6` 不兜底（m3 是另一套单价，会把对客价打歪）。
  - 上游报错（4xx 拒单 / 5xx 错误）都兜底（2026-12-23 用户拍板：报错即未受理）；
    仅 `408`（结果未知）/`425`/`429`/`499`/`504`/`524` 不兜底，防重复扣费与绕过限流。
    此前只认 4xx，导致 503「No available channel」这类上游明确拒单没有触发兜底。
  - 兜底只发一次：整轮重选渠道（ch33 MegaAI）+ 换 adaptor（type 64）重跑
    `RelayTaskSubmit`；失败会恢复首轮 body / model / context，保留原错误继续原有
    重试判定，不叠加重试。
- 参数差异与适配：m3 走 MegaAI 统一参数合同，body 里的 `model` 换成
  `seedance-2.6-m3`、`resolution` 归一小写（`720P`→`720p`）；`duration` / `ratio`
  六档（含 21:9）/ `media` / `metadata.input.media` / `videos` / `audios` 原样带给
  m3 adaptor 翻译成 `referenceImages/Videos/Audios`。素材上限同为 10/5/5、时长
  4–30 秒。差异：m3 单条参考视频 ≤15 秒（z-seedance 单条/合计 ≤30 秒），超长时
  m3 本地 400 → 兜底失败保留原错误。
- 计费仍按源模型 `seedance2.5-特惠`：用失败前源口径的 `seconds`
  （输出秒数 + 参考视频秒数）经 `ContextKeyRouteBillingSecondsOverride` 强制覆盖
  m3 自己的 seconds；`size` 仍用源倍率 1.0 覆盖 m3 带参考视频的 1.45；首轮预扣
  与结算金额不变。m3 上游成本高于特惠，兜底是用成本换成功率。
- 日志：对客日志 `content`/`other.reason` 继续由 `RedactUserLogFlash` 过滤
  flash；新增应用日志与兜底流水条目只用公开名 `z-seedance-2.6` /
  `seedance-2.6-m3`，不写上游 `seedance-2.6-flash-m3`（管理员 `task_logs`
  提交快照的 `upstream_model` 仍按管理员原文留档）。
- 回滚：仅需回退该提交并发布二进制即可；不涉及生产 option / 渠道数据。

## 有赞 seedance-2.5-kivo：SD2.5 按秒稳定线路（2026-11-30）

公开名 == 上游 ID `seedance-2.5-kivo`（上游卡片名「SD2.5特价渠道」）。

- **计费 = 按秒 × 分辨率档**：上游 480p ¥0.20 / 720p ¥0.35 / 1080p ¥1.00 / 4k ¥1.80（元/秒），
  参考视频 none/present **同价**（不额外收费，但仍受 30 秒累计上限约束）。
  对外（用户 2026-11-30 口径「每档 +¥0.05/秒」）：480P ¥0.25 / 720P ¥0.40 / 1080P ¥1.05，
  **4K 不开卖**（显式要 4K 本地 400，不静默降档）。
- 基准档 = **720P**（= 缺省分辨率 = 广场徽标）：ModelPrice 0.40/7.3；
  倍率 480P 0.625（低于基准=便宜档打折）、720P 1.0、1080P 2.625。
- 请求体与 SD2.5 母本 `seedance-2.5` 同形态：`duration`（**整数**）+ `resolution`（**小写**）
  + `ratio` + **`media` 数组**（不是 `image_urls`，也不是 `images/videos/audios`）。
  与 `mw-sd2.5-flash` 共用一个构造函数（`buildKivoRequestBody`）。
- 时长 **4–30 整数秒**，不传按 **5 秒**（按秒计费，不能替客户多买秒数）；
  画幅 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / 21:9，缺省 16:9。
- 素材 **30 图 / 10 视频 / 10 音频**（合计 ≤50），参考视频/音频各累计 ≤30 秒；
  「有参考视频时生成 ≤15 秒」那条**不适用**（生成与素材是两条独立上限）。
- 参考视频秒数**不并入**计费秒数（上游不加价）—— 与标准版相反，
  所以 `EstimateBilling` 走 `isHkWan3Model || isKivoModel` 那条早返回。
- 定价三处成对：`defaultModelPrice["seedance-2.5-kivo"]`（720P 基准秒价）、
  `youzanwan3_setting`（Markup `{"*": 0.05}` + FixedPrices 对外价 + Ratios）
  、`kivoResolutionSizeRatio`（动态倍率读不到时的兜底）。

### 改派到豆包（ch20）与两个运营旋钮（2026-12-04 用户口径）

后台「seedance-2.5-kivo → seedance-2-5 改派」卡（只在承载 kivo 的 ch17 抽屉渲染）：

- **交付分辨率统一 720p**（用户：改派到豆包的都默认 720p，给他升级）：
  480P / 未传 → 下发 720p；**1080P 不降档**。计费仍按**客户原始档位**
  —— 480P 的请求交付 720p 仍收 ¥0.25/秒，这才是「免费升级」。
- **计费锚在源模型**：目标链路（漫屋）的 adaptor 只按它自己的模型报倍率
  （`seedance-2-5` 返回 nil、`seedance-2-0` 只给 seconds，都不含分辨率档），
  所以改派结束后由中间件按源商品口径补齐 —— kivo 补 `秒数 + 分辨率倍率`，
  T3/T5 打 `ContextKeyRouteSuppressTaskRatios`（按次一口价）。
  判据是**源商品自己**，不是 `constant.IsTaskPerCallModel`（T3/T5 不在那份名单里）。
  2026-12-04 台账实测：修前 15/23/30 秒的改派单一律 ¥0.25（应收 ¥3.75/5.75/7.50）。
- **每日条数上限** `seedance25_kivo_max_per_day`（0 = 不限）：本周期送满即停，
  后续请求留在有赞原链路。周期按**北京时间 02:00** 滚动（与豆包额度重置同刻）；
  手动重新打开开关 = 新一批额度、计数归零。
  计数打在**上游受理成功之后**（`controller/relay.go` → `service.ObserveKivoSeedance25Accepted`，
  与豆包链路接单计数同口径）：本地校验失败（空 prompt 400）、目标无渠道、
  被上游拒绝的单都不扣额度；路由层只打 `ContextKeyKivoSeedance25Rerouted` 标记。
- **时长窗口** `seedance25_kivo_min_seconds` / `max_seconds`（0 = 该侧不限，闭区间）：
  窗口外的 kivo 请求一律不改派。
- **第二个目标 `T3-seedance-2.5-flash`**（2026-12-04 用户需求，`seedance25_kivo_flash_enabled`）：
  与豆包那一路**互斥**（打开一个自动关掉另一个，写入口的 With 保证）。
  契约差异决定判定完全不同 —— 目标收参考音视频、只出 720p、按次 ¥4.8：
  - 客户显式要 **1080P → 不改派**（flash 只有 720p，静默降档等于收 1080P 的钱给 720p 的片）；
  - 480P / 未指定 → 下发 720p（免费升级），计费仍按**客户原始档位**；
  - 素材条数按 `megabyai.MaterialLimitsFor(target)` 挡（10 图 / 5 音频，
    与能力表同源）—— kivo 原链路放得下、flash 放不下的请求必须留在原链路；
  - **带参考视频的请求一律不改派**：目标单条参考视频上限 15 秒
    （`taskcommon.MaxReferenceVideoSeconds`），而 kivo 允许 2–30 秒 ——
    20 秒的素材原链路能跑、改派过去必被上游拒单，而路由层不碰网络、探测不了时长；
  - 自己一套窗口 `seedance25_kivo_flash_min_seconds` / `max_seconds`；
  - **不占**豆包那条每日配额，也不受「豆包链路已关闭」闸门约束（两条路互不连坐）；
  - 数据行（`media` / `duration` / `ratio`）原样透传：MegaAI 的 adaptor 从
    `CaptureTaskRequestParams` 捕获的那份请求里自己读，只需要换 `model` 与 `resolution`。
- 配额计数写在老机库的 options 里，按日重置；本仓库这套开关只对老机路由生效（api2 是 hh 产品线，不读这组开关）。

### MegaAI T3-flash / T5 改派到豆包（2026-12-06）

后台「MegaAI T3-flash / T5 改派去向」卡（只在承载源模型的 MegaAI 渠道抽屉渲染，
老机 ch33 / 新机 ch34）：`t3t5_seedance25_enabled` 一颗开关 + 与 kivo 同款的两个条件。

- **源模型只有两个**：`T3-seedance-2.5-flash` 与 `T5-seedance-2.5`（`T3T5SourceModels()`）。
  ⚠️ **T3 母本 `T3-seedance-2.5` 刻意不在集合里**（2026-12-06 用户口径「只接 flash」）：
  老机 ch33 的 `channels.models` 与 `abilities` 都没有母本，客户请求它就是
  「无可用渠道」；把它纳入改派等于让一个已下线的商品悄悄复活。
- 计费仍按源模型（两者都是 `ModelPrice` 的 `quota_type=1` 按次商品）：
  中间件写 `routeOriginModel` 并打 `ContextKeyRouteSuppressTaskRatios`，
  不补秒数/档位倍率 —— 补了会把 ¥4.8 乘成 ¥4.8×N。
- **每日条数上限** `t3t5_seedance25_max_per_day`（0 = 不限）：周期与豆包额度
  同口径（北京时间 02:00 滚动），手动重开开关 = 计数归零；
  计数打在受理成功之后（`service.ObserveT3T5Seedance25Accepted`），
  路由层只打 `ContextKeyT3T5Seedance25Rerouted`。
- **改派前在途占位**（2026-12-06 审查补丁，kivo 同款）：判定在路由层、+1 在受理
  之后，两者之间的窗口原本没有任何互斥 —— 同一瞬间的 N 条请求会一起读到
  「还没满」全部放行，闸门在批量提交下失效。现在改派前先
  `Reserve*Seedance25Slot`（进程内计数，不落库），请求结束一律
  `Release*Seedance25Slot`，闸门实际口径 = **routed + inflight >= max**。
  被挡板拦下（带参考音视频 / 参考图超限 / 目标无渠道 / 改写失败）的请求
  会**立即**释放，不占着额度。占位不参与计数，受理后仍照常 +1。
- **时长窗口** `t3t5_seedance25_min_seconds` / `max_seconds`（闭区间，0 = 不限）。
- 与 kivo 那组 `seedance25_kivo_*` **各自独立**（按次 vs 按秒，成本曲线不同）：
  一边满额不许连坐另一边；两颗开关也不互斥（不同商品，只是目标相同）。
- 与 kivo 相同的一跳仍然生效：改派到 `seedance-2-5` 后，≤15 秒的请求会继续
  落到 `seedance-2-0`（满血档开关统一控制），计费原点不变。
- 不满足条件的请求（窗口外 / 配额满 / 带参考音视频 / 参考图 >10 /
  目标无渠道 / 带首尾帧）一律留在 MegaAI 原链路 —— 所以**源模型必须自己有渠道**，
  否则这些请求会变成 503。老机现有 ch33 MegaAI（flash + T5）。

**落地状态（2026-12-06 生效，老机 ch33）**

| 项 | 老机 api.heibaidao.cn |
|---|---|
| 源商品渠道 | ch33 MegaAI（flash + T5） |
| 目标渠道 | ch20 漫屋 `seedance-2-5` |
| T3/T5 开关 | 开：每日 15 条 + ≥25 秒 |
| kivo 开关 | 开：每日 15 条 + ≥25 秒（12-04 起） |
| 按次价 `ModelPrice` | 0.6575342465753424（¥4.80/次） |

（api2 侧的同名开关属于 hh 那套产品，与本仓库无关。）

两条操作口径（踩过就别再踩）：

- **改开关只能走 admin 接口**（`POST /api/video-route/policy/{t3t5-seedance25,seedance25-kivo}`，
  请求体 `{enabled,max_per_day,min_seconds}`），**不要直改 `options` 表的 JSON**：
  进程内还有一份 Options 缓存，直改要等重启才生效。
- access token 鉴权**必须同时带 `New-Api-User: <用户 id>`**，少了它 token 再对也报
  401「New-Api-User header not provided」。
- 两组计数各自独立但**抢的是同一条豆包额度**（ch20）：kivo 15 + T3/T5 15，
  最坏一天 30 条打到同一批额度上；要收口先调 `max_per_day`，别指望一边满额连带拦住另一边。

## 有赞 magi-2：按分辨率按条计费、缺省 1080p（2026-11-25）

上游 `magi-2`（公开名 == 上游 ID）。文档 2026-11-25 版要点：

- `POST /v1/videos`；`duration`（**整数**，不是 seconds）+ `resolution`（**小写**）
  + `ratio`；素材走顶层 **`image_urls` / `video_urls` / `audio_urls`**
  （不是 `media`，也不是 wan-3.0 系那套 `images/videos/audios`）。
- 三档分辨率 480p / 720p / 1080p **各支持 4–30 整数秒**；
  `resolution` 缺省 **1080p**（不是最低档）、`ratio` 缺省 16:9，
  画幅 16:9 / 9:16 / 4:3 / 3:4 / 1:1 / **21:9**（无 adaptive / auto）。
- 素材：10 图 / 5 视频 / 5 音频，单段参考音视频 2–30 秒、**累计 ≤30 秒**，
  prompt ≤ 20,000 字符。
  ⚠️ 参考音视频的上限是 **30 秒**，不是标准版的 15 秒 —— 套 15 秒会把上游
  接受的 16–30 秒素材本地 400 掉；「有参考视频时生成 ≤15 秒」那条也不适用（它 4–30）。
- **计费 = 按条 × 分辨率档**：`EstimateBilling` 只返回 `{size: ratio}`，
  **绝不带 seconds**（带了 30 秒的请求会变成 ¥105）。
  基准档取 **1080P**（= 上游缺省 = 广场徽标）：¥3.9 → ModelPrice 0.5342465753；
  480P 倍率 3.5/3.9（折扣），720P/1080P 为 1。
  对外价 = 上游每档 + ¥1.0（上游 480p ⚡2.5 / 720p ⚡2.9 / 1080p ⚡2.9）。
- 上架脚本：`scripts/prod-upsert-magi2-20261125.sql`（双机各跑一次，幂等）。
  它按**条**计费，所以广场显示「/请求」是正确的 —— **不要**加进前端的
  `isPerSecondModel`。

## 有赞 happywan / -prime：多模态参考、按秒 + 分辨率档（2026-12-08）

公开名 == 上游 ID：`happywan`、`happywan-prime`（两个**独立商品**，不是别名关系）。

⚠️ 这两个模型当天经历过一次**改名 + 改计费**：早先是 `happy-horse-2.0` /
`happy-horse-2.0-prime`、按条（per_call）计费；现在上游 `/v1/models` 与
`/api/pricing` 里只有 `happywan` / `happywan-prime`，且改为
**按秒 + 分辨率档，参考视频秒数并入**：

    (seconds + input_video_seconds) × 0.13 / 0.26 / 0.52      （happywan）
    (seconds + input_video_seconds) × 0.208 / 0.416 / 0.819  （happywan-prime）

旧名已从上游目录消失 —— 代码、渠道、价表都不要再用 `happy-horse-*`。

- **售价（用户 2026-12-08：每档 +¥0.05/秒）**：
  happywan 480P ¥0.18 / 720P ¥0.31 / 1080P ¥0.57；
  prime 480P ¥0.258 / 720P ¥0.466 / 1080P ¥0.869（**元/秒**）。
  基准档取 **480P**（最低价档 = 广场徽标，与 hk-wan3 / kivo 同口径），
  ModelPrice = 0.18/7.3 与 0.258/7.3；720P/1080P 倍率 1.722222 / 3.166667
  与 1.806202 / 3.368217（adaptor 常量与 `YouzanWan3Pricing.ratios` 成对）。
- **计费必须带秒数、且并参考视频**：`EstimateBilling` 走通用路径
  `{seconds: 生成秒数 + 参考视频实测秒数, size: 分辨率倍率}`。
  ⚠️ 少了 seconds → 按一条固定价收；少了参考视频秒数 → 少收参考时长
  （上游 billing_expr 里就是 `seconds + input_video_seconds`）。
  ⚠️ 与 hk-wan3 / kivo 相反：那两个**不**把参考视频秒数并入售价，别套错分支。
- **请求体（上游 docs 的 HappyWan 专节）**：上游 docs 页在浏览器里按
  `/api/pricing` 动态生成专节（tags `HappyWan多模态`，要求 billing_expr 含
  `video-rate-v1:per_second:`），静态 HTML 搜不到。生成/给出的口径：
  `seconds`（整数）+ 小写 `resolution` + `ratio` + `media` 数组；
  **2–45 整秒、缺省 15 秒**；画幅 16:9 / 9:16 / 4:3 / 3:4 / 21:9 / 1:1 /
  **adaptive**（不是 auto）；素材用「服务可访问的 HTTPS 地址」；
  参考上限 50 图 / 10 视频 / 10 音频、合计 ≤70；**参考音频需配合图片或视频**。
  我们的实现：发 `seconds`（整数，不双发 duration）；参考素材走 `media`
  （reference_image / reference_video / reference_audio）。
- **首尾帧：本站不开放**（用户 2026-12-08 口径「不支持首尾帧就行，有全能参考就行」）。
  上游其实是支持的（顶层 `first_frame` / `last_frame`，与多参考分开提交），
  但产品上不做：`validateMedia` 直接 400 并指向全能参考。
- **参考视频上限 45 秒**（单条 / 合计）：上游专节 `max_reference_seconds` 默认 45，
  也就是它预扣用的参考视频总时长上限；参考视频**参与计费**，所以这个上限
  同时决定预扣规模。参考音频合计仍按 30 秒收口（不参与计费）。
- **调价**：售价钉在 `youzanwan3_setting.FixedPrices`（`Markup` 同口径
  `{"*":0.05}` 留一份，拿掉 FixedPrices 也不跳档）。上游 `/v1/models` 不返回
  这两个模型的按秒价，同步任务只会报「未提供按秒价格、本次跳过」，**不会**改价。
- 上架脚本：`scripts/prod-upsert-happywan-20261208.sql`（双机各跑一次，幂等）。
  广场显示「/秒」—— 前端 `isPerSecondModel` 已登记 `happywan` / `happywan-prime`。

## 有赞 happywan-orbi / z-happywan-prime：按输出秒数 + 分辨率档（2026-12-18；2026-12-20 起 api2 也直连）

上游 `/api/pricing` 2026-12-18 实查的两个新商品（tags「系列:happywan」，公开名 == 上游 ID）。
**2026-12-18 口径是「只接老机」；2026-12-20 用户改口要 api2 同价直连**，故两台都在售（api2 走 JS 插件，见下节）；售价 = 上游每档 +¥0.05/秒。

| 模型 | 时长（默认） | 默认分辨率 | 画幅（默认） | 参考上限 | 首尾帧 | 上游成本（480/720/1080P 元/秒） | 对外售价（元/秒） |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `happywan-orbi` | 10–45 整秒（10） | **480P** | 16:9/9:16/4:3/3:4/1:1/21:9/adaptive（16:9） | 50 图/1 视频/10 音频，合计 ≤61 | **支持**（顶层 `image_url`/`last_image_url`，可与参考素材同提交） | 0.116 / 0.185 / 0.277 | **0.166 / 0.235 / 0.327** |
| `z-happywan-prime` | **10–45 整秒（10）** | 720P | 仅 16:9/9:16（16:9） | 50 图/10 视频/10 音频，合计 ≤70 | **不支持** | 0.156 / 0.234 / 0.351 | **0.206 / 0.284 / 0.401** |

时长口径以**实测**为准，不以文档为准：上游对 `z-happywan-prime` 的时长校验发生在**受理之后** ——
5 秒提交照常回 200、建单、扣费，随后异步判失败，原文
`duration_sec 必须为10～45秒的整数；不支持低于10秒或超过45秒的视频请求。`
所以本地把下界硬钉在 **10 秒**（`zHappyWanPrimeMinDuration`）：直连 5–9 秒立即 400 不扣费；
`happywan-prime` 分流时 5–9 秒在准入阶段就判不合格，留在源链路（源模型下界 2 秒，5 秒合法）。
权衡：分流准入一旦漏判，损失是「客户拿到一次失败单 + 一次退款」，比省下的几分钱贵得多。

- **计费与旧 happywan 两档相反**：上游 billing_expr 只乘 `output_seconds`（无 `input_video_seconds`），
  即**参考视频不另计时长**；`EstimateBilling` 不并入 `refVideoSeconds`（同 hk-wan3 / kivo）。
  基准档 **480P**：`ModelPrice` = 0.166/7.3 与 0.206/7.3，720P/1080P 倍率见
  `happyWanOrbiResolutionSizeRatio` / `zHappyWanPrimeResolutionSizeRatio`，
  与 `YouzanWan3Pricing.ratios`、`FixedPrices` 成对。
- **请求体**：与 happywan 一致（`model`/`prompt`/`seconds`（整数）/ 小写 `resolution` / `ratio` / `media`）。
  `happywan-orbi` 的首帧/尾帧（media 里的 `first_frame`/`last_frame`）拆到顶层
  `image_url` / `last_image_url`，不进 `media` 数组；首尾帧不占参考图名额、可与参考素材同时提交。
  `z-happywan-prime` 传首尾帧本地 400。
- **素材差异**：orbi 参考视频最多 1 段；文档未要求参考音频必须配图/视频，本地不拦。
  旧 happywan 两档维持原口径（音频需配图/视频、不支持首尾帧、参考视频秒数并入计费）不变。
- **上架脚本**：`scripts/prod-upsert-happywan-new-20261218.sql`（**只在老机跑一次**，幂等）。
  广场显示「/秒」：前端 `isPerSecondModel` 已登记这两个名字。

### api2 直连接入 seedance 2.6 + happywan 家族（2026-12-20 用户口径）

api2（`api2.heibaidao.cn`，hh 版，库 `newapi_hh`）**不经老机中转**，按老机同价直连两家上游：

| 模型 | 渠道 | 上游商品名（`model_mapping` 留空，映射写在插件里） | 计费（api2 表达式单位 = 元） |
| --- | --- | --- | --- |
| `z-seedance-2.6` | ch175 有赞直连 | `z-seedance-2.6-flash` | 720P ¥0.20/秒、1080P ¥0.50/秒 |
| `happywan` | ch175 | 同名 | 480P ¥0.18、720P ¥0.31、1080P ¥0.57（元/秒） |
| `happywan-prime` | ch175 | 同名 | 0.258 / 0.466 / 0.869 |
| `happywan-orbi` | ch175 | 同名 | 0.166 / 0.235 / 0.327 |
| `z-happywan-prime` | ch175 | 同名 | 0.206 / 0.284 / 0.401 |
| `seedance-2.6-m3` | ch184 MegaAI 直连（新建，type=61） | `seedance-2.6-flash-m3` | 720P 0.20 / 1080P 0.50；**带参考视频** 0.29 / 0.88（⚠️ api2 未随老机 2026-12-23 改价，见下条） |
| `T1-seedance-2.6-flash` | ch184 | 同名 | 按次 ¥4.00（`tier("per_call", 4)`） |

- **落地件**：插件 `hbdvideo` **v1.2.1**（源 `C:/work/new-api-src/.pi/hbdvideo_plugin_v120.js`，生成器 `.pi/gen_hbdvideo_v120.cjs`、本地断言 `.pi/check_hbdvideo_v120.cjs`）；
  数据库 `task_plugins` 里 v1.2.1 active、v1.0.0/1.0.1/1.2.0 停用；插件热加载每 30s 一次，无需重启。
- **SQL 工件**：`.pi/a2_direct_plugin121.sql`（v1.2.1 安装；1.2.0 为 `a2_direct_plugin120.sql`）、`.pi/a2_onboard_sd26_happywan_20261220.sql`（备份表 `bak_20261220_a2_*`）。
- **ch184 的 key** 是从老机 ch33 直灌的（ssh 管道，不经终端明文）；渠道 `model_mapping` 必须留空 —— 映射在插件 `MEGABYAI_MODELS` 里，
  配成 channel mapping 会让 `ctx.upstreamModel` 变成带 flash 的上游名而插件认不出。
- **计费口径**：api2 的任务计费用 `billing_setting.billing_mode=tiered_expr` + `billing_expr`（表达式数字 = **元/单位**，结算时 ×`QuotaPerUnit`）；
  `ref_video` 是插件上报的 enum 事实（`none`/`present`），只给 `seedance-2.6-m3` 的「带参考视频加价」当开关，不参与秒数。
- **聚合商品与单卖档的价格重叠（刻意保留，但要知道）**：`seedance-2.6-flash` 定价按贵的 m3，
  所以 720p ¥0.21 比单卖的 `seedance-2.6-flash-m1`（¥0.20）**贵 1 分**、1080p 两边都是 ¥0.45；
  480p 两边都是 ¥0.14。也就是说懂行的客户会直接买 m1 省钱，聚合商品的价值在
  「一个名字 + 自动兜底」而不在价格。若要让它成为唯一入口，得把 m1 / m3 两个单卖档下架或提价。
- **2026-12-23 上游改价只在老机生效**：老机 `seedance-2.6-m3` 已改为 720P ¥0.21 / ¥0.37、
  1080P ¥0.45 / ¥0.83（各档 +¥0.05，见上文），api2 这条直连仍是 720P ¥0.20 / ¥0.29、
  1080P ¥0.50 / ¥0.88 —— **api2 是独立产品线，改它要在 api2 侧改插件 billing_expr 与卡片**，
  本仓库不动。⚠️ 上游 720p 已涨到 0.16 / 0.32，api2 的「带参考视频 0.29」现在**低于成本**
  （0.29 < 0.32），要卖就得改，不卖就下线这条档位。
- **参考视频秒数并入的差异（已知）**：`z-seedance-2.6` / `happywan` / `happywan-prime` 在老机是按「输出秒 + 参考视频秒」计费，
  而插件宿主**不能探测外部素材时长**（`utils.fetch` 只允许渠道域名），因此 api2 走 `extractUsageOnComplete` 尽力而为：
  上游回执带 `input_video_seconds` 才并入，不带就按输出秒结算。卡片文案暂与老机一致（同价、同口径），此处是**唯一未对齐项**。
- 参数口径与老机逐项对齐（`seconds`/`duration` 分族、小写 `resolution`、`ratio` 缺省、首尾帧与参考上限、
  `T1` 拒参考视频、`m3` 只收 720p/1080p），且**全部本地 400**，不会把参数错误打到上游触发 AutoBan。

### 成本分流：happywan / -prime 优先跑新模型（2026-12-18）

流量调度（不是产品变更）：客户请求 `happywan` → 上游执行 `happywan-orbi`；
请求 `happywan-prime` → 上游执行 `z-happywan-prime`。**对客模型/价格/广场卡片/账单不变**
（改写只写 `RouteOriginModel`，`BillingModelName()` 仍是客户请求的旧模型）。

- 收益：orbi 比 happywan 每档便宜 0.014 / 0.075 / 0.243 元/秒，
  z-prime 比 happywan-prime 便宜 0.052 / 0.182 / 0.468 元/秒；
  且新模型上游只乘 `output_seconds`，参考视频秒数照旧计费 → 毛利翻倍以上。
- 落地：`middleware/happywan_orbi_route.go`（准入 + 改写）+ `setting/happywanroute_setting`
  （开关/配对/熔断，option `HappyWanRoutePolicy`，**默认关闭**）+ `youzanwan3.DoRequest`
  的 `applyResidentFallback`（兜底重提）。
- **准入判据不在中间件新写**，全部走 `youzanwan3.ValidateHappyWanRouteTarget`
  （薄封装 `buildMedia`/`validateMedia` + 各模型的时长/分辨率/画幅边界）。
- **参数固化**：源缺省 15 秒 / 720P / adaptive 与目标缺省不同，分流时把三个值显式写进 body，
  否则就是「付 15 秒的钱拿到 10 秒的片」「付 720P 的钱拿到 480P」。
- **不分流的形态**（用户 2026-12-18 口径）：带参考音频（orbi 单段 ≤10 秒只能网络探测）、
  `happywan-prime` 没传画幅（源缺省 adaptive，z-prime 只支持 16:9/9:16）、
  带首尾帧（源链路本来 400，放过去会变成能跑＝悄悄放开产品口径）、
  orbi 参考视频 >1 段、时长越界、目标无可用渠道、熔断中。
- **兜底重提**：上游回包属「确定性未受理」（503 模型无可用渠道，或 400–422 去掉
  408/425/429、`asset_download_failed`）→ 用常驻模型重提 **1 次**，幂等键加 `-fb`。
  2xx / 5xx 其它 / 超时类**绝不重提**（可能已受理，重提＝重复建单 + 重复扣费）。
- **准入必须覆盖「上游受理后才校验」的边界**（2026-12-18 实踩）：`z-happywan-prime`
  的时长校验发生在回 200 之后 —— 5 秒提交照常建单扣费，随后异步判失败并回
  「duration_sec 必须为10～45秒的整数」。这类失败**兜底看不见**（2xx 之后才发生），
  客户拿到的是「一次失败单 + 一次自动退款」，回头再提一次。所以下界一律按实测钉死
  （z-prime = 10 秒，不是上游文档写的 5 秒），分流准入与直连 400 同时生效。
- **熔断**：只有「兜底重提成功」才计一次「便宜模型不可用」（重提也失败更像是客户参数问题）；
  10 分钟窗口内 2 次 → 暂停分流 10 分钟，期间不再先撞一次。状态在进程内存（不落库）。
- 接入验收：`HappyWanRoutePolicy` 写 `{"enabled":true,...}` 后看日志 `条件路由：happywan 分流到 happywan-orbi`
  与 `[SYS] happywan 分流兜底`；关掉 `enabled` 即 100% 回到原模型，无需发版。

## 促销族母本 mw-sd2.5-flash：上游线路间歇缺失 + 提交层重发（2026-11-21）

- `seedance2.5-特惠` 的母本（`promoResidentModel`）由有赞 `mw-sd2.5-flash`
  执行，该模型名**只发给上游**，不进 `channels.models` / `abilities` / 价表
  —— 它是内部执行模型，对客仍是特惠、按源模型计价。
- 上游会**间歇性**对 `mw-sd2.5-flash` 回 503
  `No available channel for model mw-sd2.5-flash … claimed by a task plugin,
  which has no enabled channel serving it (distributor)`。2026-11-21 一天内
  实测 10 个窗口，长度 0–68 秒（中位约 20 秒），窗口之间同样参数能正常出片。
  用非法分辨率探针直打上游可见可用线路在 `ccxm-video` /
  `hooksai-seedance-flash` / `xm-seedance25` 之间动态增减 —— **是对方渠道在
  掉线/恢复，与时长、参考图张数、我方参数无关**（30s 与 15s 探针结果一致）。
- 该 503 发生在**上游受理之前**：没有 task id、我方不建单不预扣费、上游也不
  计费，且提交带 `Idempotency-Key`，故重发零成本。youzanwan3 `DoRequest`
  因此对「503 + no available channel / model_not_found」重发 **4 次 × 5 秒
  ≈ 20 秒**（覆盖中位窗口，又不吃掉 ArcReel 侧 60 秒提交预算的一半以上）。
  其它 4xx / 与渠道缺失无关的 503 不重发。
- **不要**因为这条抖动把母本回退成整条兜底（规则八）：2026-11-20 实测那条
  无条件兜底到 `cp-seedance-2.5flash` 时「大量失败」，比等对方线路恢复更糟。

> **已下线，勿恢复**：`wan3.0-720p-特惠` 向心笔（ch25）的能力分流自 2026-11-16 起不再存在 ——
> `Wan3TehuiXinbiRoute`
> 中间件已从 video-router 摘除、ch25 停用，该模型全部走 Wan3 官网链路（480P 生成 + 超分交付 720P）。
> 代码里残留的 `wan3.0-720p-特惠-内链`、`Wan3TehuiXinbiRoute` 表项都是**旧口径**，不要据此恢复分流或重新上架。

## SeetaCloud：自建 ComfyUI 实例（2026-11-06）

新渠道 type=70「SeetaCloud」。上游是自建的 ArcReel-H3 ComfyUI 实例，
协议与 autodl.art 接近但**有三处不能照抄**，本节记录差异。

| | SeetaCloud | autodl.art |
|---|---|---|
| 提交响应 | `{"data":{"task_id":"..."}}`，**无 code/msg 外层** | `{"code":"Success","data":{...}}` |
| 失败响应 | `{"error":{"message":"...","type":"..."}}` | `code != "Success"` |
| 参考图 | **只收 data URI**，传 URL 直接 400 | 收 URL |

- 鉴权用**裸 token**（`Authorization: <token>`），与 autodl.art 一致；带 Bearer 也能过，
  但裸 token 是原生写法。
- 提交 `POST /api/v1/comfyui/comfyui_workflow/{workflow}`，
  轮询 `GET /api/v1/comfyui/comfyui_workflow/result/{id}`。
  轮询返回 `data.status` / `data.results[].url`，成片直链**下载不需要鉴权**。
- ⚠️ **上游不校验工作流名**：传一个根本不存在的 workflow 也照样建单、照样出片。
  所以模型→工作流的映射必须由网关本地白名单兜底，不能依赖上游报错。
- 分辨率 **480p / 768p × 横竖(1:1)** 全模型可用；**1080p 档仅 Omni 链支持**
  （768p 采样 + 潜空间放大）；时长 **1–15 秒**。
  分辨率 token 是「档位+方向」写法（`480p横` / `768p竖` / `1080p(1:1)`），
  裸 `480p` 虽然也返回 200，但那是服务端兜底，不是契约。
- **参考素材只收 data URI**：客户给 http(s) 链接时，网关要先下载再转成 data URI
  下发（本地做 SSRF 校验；图 10MB / 视频 50MB / 音频 30MB 上限）。这一步让建单变慢，
  所以素材下载要有独立超时，不能占着建单连接无限等。
- **对外模型（2026-11-07 改版）**：
  - `minimax_h3_v2` —— FastH3 V2 8 步蒸馏，文生/图生/首尾帧**三合一**：
    不带图=纯文生，1 张=首帧图生，2 张=首尾帧驱动（关键帧上限 2，传 3 本地 400）；
  - `minimax_h3_omni` —— FastH3-Omni ref2va 多模态参考：设定参考最多
    **9 图 + 3 视频 + 3 音频**（`ref_image_N` / `ref_video_N` / `ref_audio_N`），
    首尾帧走请求 `metadata.first_frame` / `metadata.last_frame`，可与设定参考同请求共存；
    prompt 里用 `<Picture i>` / `<Video k>` / `<Audio j>` 位置引用（按类型独立计数，1 基）；
  - 旧名 `minimax_h3-文生` / `minimax_h3-图生` 退役：不再出现在 ModelList 与模型广场，
    适配器保留**隐藏别名**继续路由（文生别名=V2 全语义；图生别名保留必填图契约）。
- 计费：**按秒**，两条链**基准价不同**，倍率也各自一套（2026-11-08 调价）：
  - `minimax_h3_v2`：480P **¥0.03**/秒（倍率 1.0）、768p（720P 档）**¥0.05**/秒（倍率 1.667）；
  - `minimax_h3_omni`：480P **¥0.02**/秒（1.0）、768p **¥0.04**/秒（2.0）、1080p **¥0.08**/秒（4.0，2026-12-03 由 ¥0.06 上调；上游成本不变，1080p 是 768p 采样 + 潜空间放大）。
  - 基准价在 `setting/ratio_setting/model_ratio.go`（`seetaVideoBasePrice` /
    `seetaOmniBasePrice`）与生产 `ModelPrice`（优先）；倍率在
    `relay/channel/task/seeta/constants.go`（`v2ResolutionRatios` / `omniResolutionRatios`）。
    **改价必须两边同时改** —— 只改基准会按旧倍率少收（768p ¥0.0333、1080p ¥0.04），
    只改倍率会按旧基准多收（¥0.06 / ¥0.09）。
  - **Omni 参考视频并入计费秒数**（2026-11-08，与 wan3 同口径）：
    `seconds = 生成时长 + 参考视频总秒数`（逐条解析 `mvhd` 实测时长、四舍五入到整秒后相加），
    再乘档位倍率，即参考视频与生成同价；参考图片/音频不额外计费，V2 不收参考视频。
    例：768p 生成 5 秒 + 11 秒参考视频 = ¥0.02 × 2.0 × 16 = **¥0.64**。
    探测在 `ValidateRequestAndSetAction`（预扣费之前）完成，值经 `gin.Context` 传给
    `EstimateBilling`；解析不出时长即 400 `invalid_reference_video`（LocalError，
    不建单不扣费、不 AutoBan）—— 计费依赖实测值，按 0 秒放行会少收。
    因此参考视频必须是能读出 `mvhd` 的 **MP4/MOV**；webm 等无 `mvhd` 容器会被拒。
    `http(s)` 素材会被下载两次（探测一次、`BuildRequestBody` 转 data URI 一次），
    这是为了保证计费与下发用的是同一份解析口径，勿擅自合并以免算错钱。
  - Omni 出片较快（768p 约 1–2 分钟），对客可按「3 分钟内交付」表述。
- **Omni 三种创作模式与素材硬约束**（2026-11-08 真机验证 + 本地收口）：
  上游 H3 网关 `derive_video_kind()` 按 payload 派生语义，网关下发的字段名决定走哪档：

  | 客户写法 | 网关下发 | 上游档 | 约束 |
  |---|---|---|---|
  | 只传 prompt | 无素材字段 | `text` | 0 张图，纯文生视频 |
  | `metadata.first_frame`（+`last_frame`） | `first_frame` / `last_frame` | `first_last` | 图生 / 首尾帧；不接参考视频/音频 |
  | `images`、media 里的视频音频 | `ref_image_N` / `ref_video_N` / `ref_audio_N` | `multi_reference` | **必须至少一张设定参考图** |

  - `images` 是**设定参考**（ref_blocks），不是首帧；做图生/首尾帧必须走 `metadata.first_frame`。
  - 带参考视频/音频却没有设定参考图 → 上游 400「多参考档需要至少一张参考图」，且报错里点名
    内部工作流 ID。真机：只带 11 秒参考视频 → 400（未建单未扣费）；补 1 张 `ref_image_0`
    → 200 出片（`task_VZmt1axVYojijSxZWNCzHLn4CXZaeTOj`，16 计费秒 ¥0.64）。
  - 只有 `metadata.last_frame` 没有 `first_frame` → 上游 400「首尾帧锚定要求首帧先给」。
  - 上述两类已由 `relay/channel/task/seeta/reference_inputs.go` 在
    `ValidateRequestAndSetAction` 本地 400（`invalid_reference_media` / `invalid_first_frame`），
    位于预扣费与参考视频探测之前：不建单、不扣费、不 AutoBan、不白下载素材。
  - 上游内部工作流 ID `minimax_h3_lightx2v*` 在 `model/upstream_redact.go` 的
    **全局**供应商词表遮蔽；不能放进 `upstreamModelLiterals`（那份只对别名模型生效，
    omni 不是别名模型），也不能遮 `minimax_h3_omni` / `_v2`（客户自己买的模型名）。
  - ✅ 2026-11-29 本站 omni 已补齐端到端真机验证（生产直连，chennel 28）：
    文生 480p/720p/1080p、首尾帧（`metadata.first_frame+last_frame`）、多参考 3 图、
    参考视频+1 设定参考图，共 6 条全部出片。计费秒/倍率均对得上：
    480p 5s = `6845`，768p = 2×，1080p = 3×，768p 5s + 5s 参考视频 = 10 计费秒（4×）。
  - 参考视频必须是**可读的公开 MP4/MOV**：指向本站 `/v1/videos/{id}/content` 这类需要鉴权的
    地址会 400（`duration unavailable for per-second billing`）。calendar 真机可用路径：
    `POST /v1/files` 取预签名 PUT → 客户端直传 COS → 用返回的 `object_url` 做参考视频。
- 脱敏：`seetacloud` 走字面量；`seeta` 短词走 `\bseeta\b` 词边界模式 ——
  字面量匹配没有词边界，裸 `seeta` 会误伤正常英文词。

### 实测口径（2026-11-06 生产直连 + 网关双路验证）

**上游参数行为**

| 输入 | 上游响应 |
|---|---|
| `resolution` = `480p横/竖/(1:1)`、`768p横/竖/(1:1)` | 200，出片；实际交付 832×480 / 1344×768 / 480×832 / 640×640 |
| `resolution` = `1080p横` | 400「不支持的分辨率 token」 |
| `resolution` = 裸 `480p` | 200（服务端兜底，非契约，**网关不放行**） |

**网关的裸档位别名展开**（2026-11-29）：通用客户端（无限画布、OpenAI 兼容 SDK）只有
`480p / 720p / 1080p` 三档、没有方向概念。`resolveResolution` 在枚举匹配失败后把裸档位补成
「档位+方向」：`720p → 768p`（768p 就是 720P 档的命名，同一档不是降档），方向按
`size`、再按 `ratio`/`aspect_ratio` 推，都没有时按横屏兜底。`540p / 2k / 4k / 720p横`
这类不在表里的写法仍然 400 `invalid_resolution`，不做静默替换。
| `duration` = 1 / 2 / 15 | 200，出片（15 秒约 63 秒算完） |
| `duration` = 16 | 400「时长必须是 1-15 秒」 |
| 缺 `prompt` 或空串 | 400「prompt 不能为空」 |
| `seed` | 200，接受 |
| 文生档带 `ref_image_*` | 400「文生视频档不接受 ref_image_*」 |
| 图生档缺图 | 400「图生视频/首尾帧工作流需要一张图」 |
| 参考图传 http(s) URL | 400「只接受 data URI」 |
| 传 3 张图 | 200 **且出片**，但第 3 张完全没生效（上游只认首帧+尾帧两个槽位） |

⚠️ **上游是「静默忽略」型**：不存在的 workflow 名、多余的尾帧字段名（`last_frame` /
`tail_frame` / `end_frame` 全都收）、超额的第 3 张图，都返回 200 并照常出片。
所以**「上游没报错」不等于「参数生效了」** —— 模型白名单、分辨率档位、参考图张数
都必须由网关本地兜住。

**网关侧必须自己拦的（本地 400，不触上游）**

- 分辨率不在 omni 白名单内（9 档含 1080p；`minimax_h3_v2` 6 档、不认 1080p —— 该模型已于 2026-11-08 退役，仅给在途任务回滚参考）；
- 图生别名缺参考图（正名缺图=文生，不拦）；
- 参考图超限（omni 设定参考 **9 张**上限）；
- 参考视频 > 3 个 / 参考音频 > 3 个；
- 参考素材格式非法（非 data URI / 非 http(s) / MIME 前缀不符 / 超体积）；
- ⚠️ 这些错误必须用 `taskcommon.NewUserError` 包起来 → relay_task 才降级成 400
  LocalError。裸 error 会变成 500，触发重试与 AutoBan —— 客户传错参数就能把渠道打掉。

**对客口径**

- 提交回执的 `size` 必须回显**实际解析出的**档位（不是工作流默认值）；
- 查询态 `status` 的基准是**本站任务状态**（`task.Status`），不是 `task.Data` 里的
  上游 status —— `task.Data` 在轮询前存的是提交回执（没有 status 字段），
  只看它会退化成 `status=unknown`，客户会以为任务挂了；
- `metadata.url` 一律给**站内代理路径** `/v1/videos/{task_id}/content`，
  不吐上游实例直链（直链里带 `u113...seetacloud.com:8443` 实例地址，
  且直链本身不鉴权，拿到就能下）。


## 客美 Kemeitv：OpenAI 兼容视频网关（2026-11-19）

新渠道 type=71「客美 Kemeitv」（ai.kemeitv.cn）。上游是统一 API 网关，
万相 wan3.0-video 走 **OpenAI 兼容视频协议**，与站内 wan3 系的
DashScope 原生协议**不是同一套**，不能照抄 wan3 adaptor。

**只接两个模型**（用户 2026-11-19 口径）：`wan3.0-video-tj`、`wan3.0-video-prime-tj`。
tj = 上游「特价」供应商档，与阿里云直连的 `wan3.0-video` / `wan3.0-video-prime`
是**两条独立货源**：上游给的 rate 档位结构相同，但**对外价不同** ——
客美是特价档（tj ¥0.138/秒、prime-tj ¥0.24/秒），比站内标准档
（¥0.27/秒、¥0.405/秒）便宜，不能按标准档推算。

| | Kemeitv | Wan3 官网（type 60） |
|---|---|---|
| 提交 | `POST {base}/v1/video/generations` | `POST {base}/api/v1/services/aigc/video-generation/video-synthesis` |
| 轮询 | `GET {base}/v1/video/generations/{id}` | `GET {base}/api/v1/tasks/{id}` |
| 提交响应 | `{"id","task_id","status"}`（平铺） | `{"output":{"task_id","task_status"}}` |
| 成片地址 | `data[0].url`（兼容顶层 `url`） | `output.video_url` |
| 素材写法 | `images[]/videos[]/audios[]/files[]/links[]`，元素为 URL 串或 `{url,role}` | `input.media[]` |

- 鉴权 `Authorization: Bearer sk-...`（上游另支持 `X-Goog-Api-Key` 与 `?key=`，
  本站统一用 Bearer）。
- ⚠️ **失败可能是 HTTP 200 + `status:"failed"`**（上游《WAN视频生成》第 5 节明确）。
  所以轮询解析必须先看 body 的 status，不能只看 HTTP 码。
- ⚠️ **场景互斥**：首尾帧（`first_frame`/`last_frame`）与参考类素材
  （`reference_*`/`file`/`link`）**不可混用**，混用上游 400。网关本地先拦。
- ⚠️ 上游的「按张数推断默认 role」（1 张=首帧、2 张=首尾帧、3+ 张=参考图）
  与本站语义可能冲突（客户传 2 张**参考图**本意是参考，上游会当首尾帧）。
  所以适配器**统一显式写 role**，不依赖上游的推断。
- 分辨率 480P / 720P / 1080P；画幅 16:9 / 9:16 / 4:3 / 3:4 / 1:1（**无 adaptive**，
  缺省 16:9）；时长 **5–30 秒**，缺省 5 秒。
  ⚠️ 下限 5 秒是 2026-11-24 拍的：上游对 `duration<5` 仍按 5 秒出片并按 5 秒计费，
  放行 2 秒等于「收 2 秒的钱、付 5 秒的货」，所以本地 400 拒单。
  同时 `resolveDuration` 必须认 OpenAI 协议的顶层 `seconds`（漫屋就是只在顶层传
  `seconds`，此前被静默丢弃 → 缺省 5 秒提交，客户传 2 秒却按 5 秒出片扣费）。
- 参考音频**不能单独作为唯一参考**（至少要有一张参考图或一段参考视频）。
- ⚠️ **素材按文件后缀判格式**（2026-11-19 真机实测）：参考图 jpg/jpeg/png/bmp/webp、
  参考视频 mp4/mov、参考音频**只收 wav/mp3**。传 `.m4a` 会被上游拒
  （原文 `format m4a is not supported. Supported formats: ['wav', 'mp3']`），
  且这个拒绝发生在**建单之后**（钱已预扣、客户要等退款）——
  所以网关在**校验阶段**按 URL 路径后缀前置拦截；取不到后缀时放行
  （无后缀的签名 URL 很常见，过度拦截会误杀合法素材）。
- 计费：按秒，`EstimateBilling` 返回 `{"seconds": N, "size": 分辨率倍率}`，
  分辨率倍率默认 1 : 2 : 4。对外价是**客美特价档**，比站内标准档便宜：
  tj ¥0.138/秒（480P 基准）、prime-tj ¥0.24/秒（480P 基准）。
  ⚠️ **参考视频按秒并入计费**（2026-11-20 用户口径）：
  `seconds = 生成秒数 + 各条参考视频四舍五入后的整秒之和`，再乘分辨率倍率。
  秒数在校验阶段探测（`ProbeAndEnforceReferenceVideos`，只算钱不限长），
  探测失败即 400 拒单 —— 拿不到时长就无法算钱，不能按 0 秒放行。
  全站模型广场里**只有 hk-wan3 对参考视频不额外收费**，其余按秒模型一律并入。
  ⚠️ **720P / 1080P 是人工定价，按绝对价锁死**（2026-11-20 起）：
  `kemeitv/constants.go` 的 `modelResolutionPriceCNY` 直接声明各档
  **CNY/秒 目标价**，运行时按「当前 480P 基准价」反推倍率
  （`size = 目标价 / (ModelPrice × USD2RMB)`）。
  原因：两台生产服务器共用一份代码、基准价却不同（老服务器 2026-11-20
  调价后 tj ¥0.15、prime-tj ¥0.25；新服务器仍是 ¥0.138 / ¥0.24），
  写死倍率会让改基准价把高档位一起带偏。
  完整档位价：
  - `wan3.0-video-tj`：老服务器 480P ¥0.15/秒（**2026-11-20 由 ¥0.138 上调**）、
    720P ¥0.25/秒、1080P ¥0.552/秒；新服务器 480P ¥0.138/秒，其余同价
  - `wan3.0-video-prime-tj`：老服务器 480P ¥0.25/秒（**2026-11-20 由 ¥0.24 上调**）、
    720P ¥0.48/秒、1080P ¥0.96/秒；新服务器 480P ¥0.24/秒，其余同价
  - 改基准价只动库里 `ModelPrice`（USD 等值 = CNY / 7.3），档位价无需跟改
- 上游域名与品牌词（`kemeitv`）已进脱敏全局供应商词表；
  地址由 `RedactUpstreamAddress` 一律摘除。

### 三个必须记住的实现要点（2026-11-19 真机踩坑）

1. **`DoResponse` 必须自己写响应体。** 渠道框架**不替适配器回写 body** ——
   漏掉 `c.JSON` 时客户端拿到 HTTP 200 但 body 为空，连 task id 都取不到，
   只能回数据库捞单。wan3 / manwu 都是在 `DoResponse` 里自己 `c.JSON`。
   回的是 OpenAI Video 形状，`id` 用**对外公开单号**（`info.PublicTaskIDOrEmpty()`），
   不暴露上游单号。
2. **必须实现 `ConvertToOpenAIVideo`。** `/v1/videos/{id}` 走 OpenAI Video 分支，
   适配器没实现 `channel.OpenAIVideoConverter` 就直接返回
   `not_implemented:71`（HTTP 501）—— 任务照跑照扣费，客户端**永远查不到结果**。
3. **客美没有 `/content` 端点。** 成片地址在 `GET /v1/video/generations/{id}`
   的 `data[0].url`，且是**带签名的临时直链**（会过期 404）。
   所以本站对外统一给 `/v1/videos/{id}/content` 代理地址，
   由 `controller/video_proxy.go` 带**渠道密钥**实时回查上游取当前有效地址，
   不把库里那份过期直链落库透传。

## 米粒 API（type=72）/ `ak-seedance2.5`（2026-12-03 接入）

上游 `https://api.miliapi.com`（文档 miliapi.com/docs，2026-12-03 实读），OpenAI 兼容视频协议。
适配器 `relay/channel/task/miliapi`。

- **提交** `POST {base}/v1/videos`，`Authorization: Bearer`，**必须带 `Idempotency-Key`**
  （同键同参重放：不重复建单、不重复计费；出现 409 `idempotency_in_progress` 表示原单在跑）。
  请求体：`model / prompt / seconds / resolution / ratio / files[]`。
- **轮询** `GET {base}/v1/videos/{id}`：`queued` / `in_progress` / `completed` / `failed`。
- **取片** `GET {base}/v1/videos/{id}/content`（带渠道密钥，302 到 HTTPS 签名地址；
  Go 跨 host 重定向会自动剥掉 `Authorization`，密钥不会漏给 CDN）。
  `controller/video_proxy.go` 与 OpenAI/Sora/MegaAI 共用同一分支。
- **`files[]` 是唯一素材入口**（不是 images/videos/audios 三段）：
  每项 `{url|data, name?, seconds?}`，`name` 的后缀决定素材类型。
  URL 路径带 `.png/.jpg/.jpeg/.webp/.mp4/.mov/.mp3/.wav` 时可以不给 `name`；
  无后缀或 Base64 必须补 `name` —— 上游**不会**读远端响应头猜格式。
  本站策略：URL 无后缀直接本地 400（不把必然失败的单送去上游先扣钱），
  data URI 从 MIME 推后缀自动补 `name`。
- **`ratio`**：`16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9 / auto`；省略 = auto，
  所以本站 `AllowEmptyRatio`（不把「没传」改写成 16:9）。
  `size` 写法按同一候选表推断（含 21:9）。
- **`seconds`**：省略时上游默认 **30 秒**，本站总是显式下发。
  区间：纯文字或 ≤9 张图 **4–30**；>9 张图或含任意音视频 **5–30**。
- **素材边界**：总计 ≤30，其中图 ≤30、视频 ≤10、音频 ≤10；
  每段音视频 **2–30 秒**，且**所有音视频合计 ≤30 秒**。
  时长在预扣费之前探测（失败即 400）——既用于本地限长，也用于填 `files[].seconds`。
- **首尾帧**：上游文档写明「图片是普通参考，不提供独立首尾帧参数」，
  本站按 megabyai 同口径把 `first_frame/last_frame` 当参考图提交。
- **计费**：`ak-seedance2.5` 按次一口价，`EstimateBilling` 返回 nil
  （不乘 size/seconds）；上游 720p ¥3/条 → 对外 **¥5.00/次**。
  缺 `options.ModelPrice` 键 = 静默按 ¥0 计费，上架必须写价。
- **成片地址不透传**：`ParseTaskResult` 刻意留空 `Url`，轮询落成站内 `/content` 代理，
  避免暴露上游存储域名与签名有效期。
- **失败语义**：`video_generation_failed` / `generation_capacity_unavailable` 是
  **资源不足**，不是内容违规 —— 文案必须说「稍后重试」，否则客户会去改提示词。
  未知状态按 `queued` 处理，不判失败（状态抖动不该白扣一单）。
- `ak-seedance2.5` 与站内 `T5-seedance-2.5` / `T3-seedance-2.5` / `seedance-2.5-kivo` /
  `el-seedance-2.5` 都是**不同商品**，价格与能力表各自独立，不互为别名。

## 有赞 sd2.5-yg：按条 + 分辨率分档（480P ¥4.50 / 720P ¥5.00，2026-12-13）

公开名 == 上游 ID `sd2.5-yg`（上游卡片名「SD2.5内卷专供」，tags「系列:SD2.5」）。
它是上游**独立商品**，不是 seedance2.5 促销族成员，也不参与任何改派。

- 分辨率只有 **480p / 720p** 两档。**上游两档同成本**（`billing_expr` 四个 tier
  ——480p/720p × 有无参考视频——全部 `per_call 3.0` = 成本 **¥3.0/条**），
  但**对外两档不同价**（用户 2026-12-13 口径）：**480P ¥4.50 / 720P ¥5.00**。
  1080P 上游没有这一档，显式要 **本地 400**（静默降档等于换档交付）。
- 时长 **4–30 整数秒**，不传按文档示例 **5 秒**（不取 30 秒：该模型夜间排队，
  替客户默认 30 秒只会拉长等待且不多收钱）。越界 400，不夹紧。
- 画幅 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9，缺省 16:9；**没有** adaptive / auto
  （两者都不在白名单，落缺省 16:9、不 400）。
- 请求体：**`seconds`（整数）+ 小写 `resolution` + `ratio` + `media`**（与 hk-wan3 同形）。
  不双发 `duration`，不无条件下发 `audio`（上游文档未声明音轨默认值，不替客户决定）。
- 素材：图片 / 视频 / 音频参考**合计 ≤50 项**，`media` 按提示词引用顺序排列，
  须可下载的 HTTPS 直链。文档**只给了合计这一个数**，所以本地只卡合计，
  不发明分类型上限（会把上游本可接受的材料本地 400 掉）。
  参考视频/音频**放行**（上游该模型支持三类参考），别套 wan3.0-video 的「仅参考图」闸门。
  参考视频单条与合计都按 30 秒收口（文档未声明，沿用 SD2.5 家族口径）。
- **首尾帧**：上游支持 `first_frame` / `last_frame`（各一张、尾帧需首帧、
  与普通参考素材互斥）。三条组合规则本地 400，不走「先预扣再让上游拒」。
- 生成时长与参考视频时长是**两条独立上限**：不套「有参考视频时生成 ≤15 秒」
  （那是 wan3.0-video 的约束）。
- **计费口径（最容易错的一处）**：本模型是「**按条 + 分辨率档**」，与 wan-3.0-pro /
  magi-2 同形态——`EstimateBilling` 只返 **{"size": ratio}**，**绝不带 seconds**
  （带了就是 ¥4.5 × 30 = ¥135）；720P 的溢价靠 size 倍率 **5.00/4.50 ≈ 1.111111** 表达。
  ⚠️ **绝对不能**登记进 `constant.TaskPerCallModels`：那份名单会在
  `mergeEstimatedRatios` / `applyBillingRatios` / `resolveSubmitQuota` 三处
  **清空全部倍率**（按次一口价语义），登进去 720P 就只收 ¥4.50，**每单少收 ¥0.50**，
  而日志仍写「按次计费」看不出异常。2026-12-12 首版曾按「两档同价」登进该名单，
  12-13 改成分档定价时**必须**同步摘出来。
  ⚠️ 它**也不进** `Seedance25PerCallModels`：那是「同货源两售价」的能力组，
  带一整套档位锁定（固定 30 秒 / 固定 720P），套到本模型就是错档拒单。
- 定价四处成对（改一处必须全改）：
  `defaultModelPrice["sd2.5-yg"] = 4.5/7.3`（**基准档 = 480P**，最低价档，广场徽标显示它）、
  `sd25YgResolutionSizeRatio{"480P":1.0,"720P":5.0/4.5}`、
  `youzanwan3_setting.FixedPrices{"480P":4.5,"720P":5.0}`（+ `Ratios` 同步 + `Markup` 1.5/2.0）。
  测试 `TestSd25YgPriceMath` 锁住「基准价 × 720P 倍率 == ¥5.00」。
- **交付时段**：上游该商品「正常生成时间 9:30–23:30，其余时段的任务统一排队到
  正常时间处理」。卡片描述里如实写明（不写渠道/上游字样），避免客户半夜下单
  以为卡单。这一点与计费无关，不要写进价格口径。
- **只给 `size` 不给 `resolution`**：按尺寸**短边**推档（≤480 → 480P、≤720 → 720P）；
  短边 ≥1080 的尺寸上游没有对应档位，校验阶段 400（不静默落 720P）。
  两个都给时以 `resolution` 为准。



### `sd-seedance-2.0` 家族的手动改派（2026-12-19 用户口径）

同一渠道（漫屋 ch20）三个档：`sd-seedance-2.0fast`（TikTok Fast，¥0.10/秒）、
`sd-seedance-2.0`（TikTok 标准，¥0.22/秒）、`sd-seedance-2.0mini`（**豆包 2.0 Mini**，
上游 `doubao-seedance-2-0-mini-260615`，¥0.06/秒）。fast 档实测排队慢，运营要能**人工**
把它的单改派到后两个档。

- **不是自动规则**：既有规则一到十按「时长/比例/素材」自动命中，本功能只看
  源模型 + 人工选择，所以中间件排在所有自动规则**之前**
  （`middleware/seedance_route_tiktok_manual.go`，由 `Seedance25TeHuiRoute` 最前面调用）。
- **两条入口**：后台开关（option `Seedance25TeHuiRoute30s` 的
  `tiktok_fast_reroute_enabled` + `tiktok_fast_reroute_target`，后台卡在承载
  `sd-seedance-2.0fast` 的渠道抽屉里渲染）+ 请求级 `metadata.route_target`
  （或顶层同名，逐单覆盖）。**总开关关掉时请求级参数也不生效**（运营要能一手停掉）。
- **计费锚在源模型**：改派后仍按 `sd-seedance-2.0fast` 计（`applyRewrittenBody` 写
  `RouteOriginModel`），秒数由路由层钉进 `ContextKeyRouteBillingSeconds`
  （跨平台目标的 adaptor 计费口径不同，漏记会按 1 秒收费）。
- **闸门（任一不满足就留在 fast 档，绝不带病改派）**：4–15 秒（不做就近吸附）、
  不带首尾帧、不带参考视频/音频（豆包分支不搬这两类素材）、参考图 ≤9、
  参考图必须公网 http(s)、目标在当前分组有可用渠道；**客户端显式传了非 9:16
  比例或非 720P 分辨率时不改派**（留在源链路让 adaptor 照旧 400，fail-loud，
  不能静默改成交付 9:16/720P）。
- **跨平台必须钉交付参数**：TikTok 档成片固定 9:16/720P，改派到豆包 Mini 时
  显式下发 `ratio=9:16`、`resolution=720P`，并把参考图抬到顶层 `input_reference`
  且剥掉 `metadata`（否则 manwu 读到 `source=<none> count=0`，任务受理后失败）。
- **mini 档能力**：4–15 秒、**480p/720p 可选**（与标准版的固定 720p 不同，
  传 1080P 显式 400）、参考图 ≤9（`manwu` 的 `referenceImageLimit` 对 mini 单独按 9）。
  三档是三个独立商品，**精确匹配，禁止前缀判定**（`sd-seedance-2.0fast` 含
  `sd-seedance-2.0` 子串；`constant.TiktokFamily` 用查表）。
- **跨仓同步**：ArcReel `DOUBAO_VIDEO_MODELS` 与 Worker `DOUBAO_ALLOWED_MODELS`
  必须同时含 `doubao-seedance-2-0-mini-260615`，否则归一回落成 Fast（静默降档）。
