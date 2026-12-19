# 定价、模型目录与渠道能力

涉及价格、倍率、公开名、上/下架、渠道恢复或模型映射时必读。本文保留计费不变量，不维护会过期的现价表；改价需重新核实官方区域/币种/型号/促销与生产配置。

## 价格真相源与授权范围

- 名称/描述/徽标等显示变化与真实扣费分开；影响预扣、结算、`/api/pricing` 的价格必须在后端定义并验证，前端不能成为实际单价唯一来源。
- 官方价要核对官方来源、部署地域、币种、版本与促销；历史 commit/代码注释、转售价、搜索摘要不是当前官方价。刻意采用经销/优惠价就明确标注。
- 授权只及用户点名的模型，不能顺手改同上游、同渠道或同 adaptor 的其它公开名。
- `defaultModelPrice` 与生产持久化 `ModelPrice` 都要核对：option 会覆盖代码默认，改代码不自动改变线上现价。
- 内部存 USD 等值时显式用 CNY/当前汇率，不沿用历史固定汇率假装实时配置。
- **改价只对老机库生效**：`options` 不随发版同步，后台保存的价格只落在当前这套库上；
  `defaultModelPrice` 与生产 `ModelPrice` 必须一起核对（后台改完立刻看 `/api/pricing` 的 `model_price`）。
  api2 已是独立的 hh 产品线、自有价目表，本仓库的价格与 `scripts/prod-*.sql` 都不适用于它。
- 后台「模型定价」页的**按次 / 按秒固定价**已支持人民币输入（2026-12-04）：
  输入框填人民币，内部按 `options.Price`（充值单价）换算成美元等值存储，
  换算用同一个 Price 才能保证「填 ¥5.00 → 实付 ¥5.00」。
  ⚠️ token 类单价与表达式动态定价仍是**美元语义**，界面保持美元，不要改成人民币。
- 表达式/动态分层计费必须先读 [billingexpr 设计](../../pkg/billingexpr/expr.md)，不另发明一套 token/额度转换。
- 2026-12-09 用户决定：ocgo 分组倍率 **0.1 → 1**（只去掉 0.1 倍折扣，**分组与权限保留**：abilities、渠道 35 的 group 列表、`UserUsableGroups` 都不动）；`deepseek-v4.1-flash-1017` 的 `ModelRatio` **0.136986301369863（¥2.00/百万）→ 0.15**（官网高峰档 $0.30/1M = ¥2.19/百万，输出 ¥8.76/百万，`CompletionRatio` 4.0 与缓存 0.05 不变）；`mimo-v2.6-flash` 维持 0.07（本来就是原价，未动）。两台各改一遍，备份表 `bak_20261209_ocgo_groupratio`（GroupRatio + ModelRatio）。
  ⚠️ **分组倍率不能删键，只能改值**：`middleware/auth.go` 用 `ratio_setting.ContainsGroupRatio(tokenGroup)` 校验 token 分组，键不在映射里就直接 403「分组 %s 已被弃用」——删 ocgo 键会让那 6 个 ocgo token（user 74 的探针/测试令牌）全部挂掉。要“去掉这个分组”得同时清 abilities 与渠道 group 列表，那是另一种授权。

## 文本模型统一口径：售价 = 官网价 × 0.8（2026-12-12 用户决定）

**规则**：所有**在售**文本模型的对外售价 = 该模型官网价 × 0.8（输入/输出/缓存同比打折，
所以 `CompletionRatio` 不变，只改 `ModelRatio`；`CacheRatio` 是相对输入价的比值，也不变）。
官网价按**上游官网**口径取（号池的 GPT 系看 OpenAI 官网、ocgo 的 DeepSeek 看 DeepSeek 官网高峰档、
百炼模型看百炼按量价、MiniMax 看官网 Standard 档）。

**官网价快照（2026-12-10~12 实查）与落地倍率**：

| 模型 | 官网 in/out/缓存 | 本站价 ¥ in/out | ModelRatio | CompletionRatio |
|---|---|---|---|---|
| gpt-6-luna | $0.10/$0.50/$0.01 | 0.584 / 2.920 | 0.04 | 5 |
| gpt-6.1-sol | $2.00/$10.00/$0.10 | 11.680 / 58.400 | 0.8 | 5 |
| gpt-6.1-terra | $1.00/$5.00/$0.05 | 5.840 / 29.200 | 0.4 | 5 |
| gpt-6.2-sol | $2.00/$10.00/$0.10 | 11.680 / 58.400 | 0.8 | 5 |
| deepseek-v4.1-flash-1017 | $0.30/$1.20/$0.006（DeepSeek 高峰） | 1.752 / 7.008 | 0.12 | 4 |
| mimo-v2.6-flash | $0.14/$0.28/$0.003 | 0.818 / 1.635 | 0.056 | 2 |
| MiniMax-M2.7 / MiniMax-M3 | $0.30/$1.20/$0.06 | 1.752 / 7.008 | 0.12 | 4 |
| MiniMax-M3.1 / M3.1-Flash | ¥1.00/¥4.00/¥0.10 | 0.800 / 3.200 | 0.0547945205479452 | 4 |
| qwen4-max | ¥10/¥30/¥0.5 | 8.0 / 24.0 | 0.547945205479452 | 3 |
| qwen3.8-max | ¥12/¥36/¥1.5 | 9.6 / 28.8 | 0.6575342465753425 | 3 |
| qwen3.8-flash | ¥0.8/¥2.7/¥0.1 | 0.64 / 2.16 | 0.0438356164383562 | 3.375 |
| qwen3.7-max | ¥12/¥36/¥2.4 | 9.6 / 28.8 | 0.6575342465753425 | 3 |
| glm-5.4 / 5.3 / 5.2 | ¥8/¥28/¥2 | 6.4 / 22.4 | 0.4383561643835616 | 3.5 |
| deepseek-v4.1-flash | ¥2/¥8/¥0.04 | 1.6 / 6.4 | 0.1095890410958904 | 4 |
| deepseek-v4-pro-0813 | ¥9/¥27/¥0.9 | 7.2 / 21.6 | 0.4931506849315068 | 3 |
| deepseek-v4-pro | ¥12/¥24/¥1 | 9.6 / 19.2 | 0.6575342465753425 | 2 |
| deepseek-v4-flash-0731 | ¥3/¥9/¥0.3 | 2.4 / 7.2 | 0.1643835616438356 | 3 |
| kimi-k3.1-pro | ¥13/¥68/¥1.3 | 10.4 / 54.4 | 0.7123287671232878 | 5.23076923076923 |

- **本轮不改**：媒体模型（图片/视频/语音/ASR）；**休眠价键**（有 ratio 但无渠道无能力的，如
  gpt-6 / gpt-6-sol / gpt-6-astra / gpt-6.2-astra、gpt-5.4/5.4-mini/5.5/5.6 系、MiniMax-M2/M2.1/M2.5 系、
  kimi-k2.x 等）——恢复上架前要按同一口径重新归位。
- **本轮不补缓存价键**：gpt-6 家族与 MiniMax-M2.7/M3 在生产 `options` 里**没有** `CacheRatio` 条目，
  缺条目 = 缓存命中按输入价 100% 计（比官网贵 5~10 倍）。用户明确「这轮只改输入输出价」，
  要补时按官网缓存/输入比（gpt-6-luna 0.1、sol/terra 0.05、MiniMax 0.2）。
- **MiniMax-M2.7 / M3 的旧 ratio 是漏一位小数的错**：`0.015103`（应为 `0.12` 口径），实际按官网价 1/10 售卖，
  2026-12-12 一并修正；M2.7 与 M3 官网同档，因此**两者同价**（旧文案「输出价较低/不再同价」已废）。
- **卡片描述写的是售价、不是官网价**，且不出现渠道/上游字样（见上文「发布、改数据与模型可见性」）。
- **真相源**：生产 `options.ModelRatio` / `options.CompletionRatio`（两台库各自一份，option 覆盖代码默认）；
  仓库默认倍率只登记 gpt-6 家族与 MiniMax 家族（`setting/ratio_setting/model_ratio.go`），
  百炼/ocgo 系的倍率**只存在生产库**。改价必须**两台各改一遍**。
- **回滚**：两台各留 `bak_20261211_textmodel_options`（ModelRatio/CompletionRatio/CacheRatio 改前行）
  与 `bak_20261211_textmodel_models`（卡片行）。
- ⚠️ **options 的 JSON 结构坑（2026-12-11 踩到）**：`options.value` **本身就是** `{模型: 倍率}` 扁平对象，
  **不是** `{ModelRatio: {...}}` 嵌套。写成 `jsonb_set(value::jsonb, '{ModelRatio}', ...)` 会让
  `value::jsonb->'ModelRatio'` 得到 NULL → `NULL || 新的` 仍是 NULL → **整行倍率被写成 NULL**，
  线上立刻回落 37.5（$75/1M）且内存 option 缓存要等下一轮 `SyncOptions`（60s）才恢复。
  正确写法：`UPDATE options SET value = (value::jsonb || jsonb_build_object('模型', 倍率, ...))::text WHERE key='ModelRatio';`
  改完立刻回读 `length(value)` 与几个键值，并等一轮同步后再看 `/api/pricing`。

## DeepSeek-Flash 缓存按官网口径（2026-12-19 用户决定）

- 背景：`DeepSeek-Flash`（渠道 1，`api.minimax.chat`）原先在生产 `CacheRatio` 里**没有键**，
  `cache_ratio` 落 1 —— 缓存命中按输入价全价计（单次调用缓存 token 常 12~20 万，是当天 ¥320 账单的主因）。
- 决定：按官网口径补 `CacheRatio["DeepSeek-Flash"] = 0.1`（缓存命中 = 输入价 1/10，
  对应 ¥0.2/百万；`ModelRatio` 0.136986 = ¥2/百万、`CompletionRatio` 4 = ¥8/百万不变）。
- 落地：只改生产 `options`（`jsonb ||` 合并扁平对象），**不用重启**——`model.SyncOptions` 每 60s 重载，
  实测 70s 后新日志 `other.cache_ratio=0.1`。回滚行：`bak_20261219_dsflash_cacheratio`（老机库）。
- 只管缓存这一档；输出倍率 4（¥8/百万）是否再压到官网档位**未动**，要改另议。

## 阿里百炼 Token Plan 订阅通道（2026-12-10 上架）

- 渠道 `Aliyun-TokenPlan`（type 17 阿里，base `https://token-plan.cn-beijing.maas.aliyuncs.com`）：**必须用套餐专属 `sk-sp-` key**（普通百炼 `sk-` key 打这个域名 401，反之亦然）。适配器拼 `/compatible-mode/v1/chat/completions`，正好是套餐专属地址。渠道 id 在不同库里可能不同（老机 41），按名字/模型找，别写死 id。
- 上架 11 个文本模型：qwen4-max / qwen3.8-max / qwen3.8-flash / qwen3.7-max / glm-5.4 / glm-5.3 / glm-5.2 / deepseek-v4.1-flash / deepseek-v4-pro-0813 / deepseek-v4-pro / deepseek-v4-flash-0731。定价按百炼官网**按量价**（¥/百万 Token，ratio = ¥÷14.6），DeepSeek 官网分峰谷 → **统一按高峰档**；夜间低峰/夜间折后我们不跟随（站内价格恒定）。
- ⚠️ **额度是月度封顶的共享池**：Essential 个人版 ¥79/月 = 45,000 Credits，用尽后上游直接停服（不是按量计费）。实测 16 次小调用只扣 1.5 Credits，但 qwen4-max 这类贵模型按量折算很快（1 Credit ≈ ¥0.00176，45,000 ≈ ¥79 用量）。**上架后要盯控制台「我的订阅 → 套餐额度 → 月额度已用」**；池子见底时该渠道会 5xx → AutoBan 会把渠道摘掉，模型就不可卖了。要兜底就给同批模型再加一条**按量**通道（普通百炼 key 能调这些模型），但按量无毛利，只保可用。
- 没上架的（要另行确认再上）：`qwen3.7-plus` / `qwen3.6-flash`（百炼控制台未给价格，不猜价）、`decision-model`（只给输入价、输出计费口径不明，实调 400）、`decision-model-preview`（¥0 限时免费）、`auto`（动态路由定价）、团队版专属的 kimi-k3.1-pro / kimi-k2.5 / kimi-k2.6 / kimi-k2.7-code / glm-5 / glm-5.1 / qwen3.6-plus / qwen-image-2.0(-pro) / MiniMax-M2.5（我们没买团队版，实调 403 AccessDenied.Unpurchased）、以及图片/音视频模型（qwen-image-3.0-pro、wan2.7-image(-pro)、qwen-audio-3.0-*、wan3.0-video、happywan、happyhorse-1.1-*）——它们按张/按秒/按字符计费，要各自适配器与真机测试（视频生成测试需单独授权）。
- `deepseek-v4.1-flash-1017` 仍在老渠道 #35（OpenCode Go），**没有并入**本套餐渠道（避免改变既有 12985 单/30天 的流量来源）。
- 回滚：两台各留 `bak_20261210_tokenplan_channels` / `_models` / `_ratio`。
- ⚠️ **裸 SQL 建渠道必须给 `channel_info` 合法 JSON**（2026-12-11 实踩）：`channels.channel_info` 走 GORM
  自定义 `Scan`，它**无条件** `json.Unmarshal`，空字符串 `''` 会报 `unexpected end of JSON input`，
  连带 `SELECT * FROM channels` 整条查询失败 —— 后台「渠道列表」报「获取渠道列表失败」、
  上游模型同步任务报错（路由本身不受影响：GORM 累加错误后继续扫行，渠道仍在缓存里）。
  用 SQL INSERT 渠道时给 `channel_info` 填规范值
  `{"is_multi_key":false,"multi_key_size":0,"multi_key_status_list":null,"multi_key_polling_index":0,"multi_key_mode":"random"}`
  （或走后台 API 建渠道）。修完看日志里的 `channels synced from database` 不再带 Scan error 即生效。

## Kimi-K3.1-Pro（阿里百炼按量通道，2026-12-10 上架）

- 渠道 `Aliyun-Kimi`（type 17，**用语音渠道那把普通百炼按量 key**，base `https://dashscope.aliyuncs.com`）：上游模型名与公开名同名 `kimi-k3.1-pro`。这条线**按量计费，不占 Token Plan 套餐额度**（个人版套餐不含 Kimi，实调 403 `AccessDenied.Unpurchased`）。
- 定价按百炼官网按量价：输入 ¥13/百万 Token、输出 ¥68/百万、缓存命中 ¥1.3/百万 → ratio `0.89041095890411`、completion `5.23076923076923`、cache `0.1`。
- ⚠️ **kimi-k3 系不接受 `top_p`（任何值都 400），`temperature` 只接受 1（传 0.7 也 400）**。而 type17（阿里）适配器 `relay/channel/ali/text.go` 在客户端**没传 top_p 时会注入 0.001**（≥1 则改 0.999）→ 直连必然 400。修法是渠道级 `param_override` 删参（**纯数据，不用改代码**）：
  `{"operations":[{"path":"top_p","mode":"delete"},{"path":"temperature","mode":"delete"}]}`。
  `ApplyParamOverrideWithRelayInfo` 是在适配器转换**之后**对 JSON 生效的（relay/compatible_handler.go），所以删得掉适配器注入的参数。
- kimi-k3 是**思考模型**：`max_tokens` 给小了会只回 reasoning 不出正文（上游 usage 里 `reasoning_tokens` 占比很高），客户侧要留足输出预算。
- 站上原有 6 个 kimi 旧价格键（kimi-k2.5 / kimi-for-coding / kimi-k2-thinking / kimi-k2-0905-preview / kimi-k2-turbo-preview / kimi-k2-thinking-turbo，ratio 0.007706）但**没有渠道也没有 abilities，从未在售**，本次未动。
- 回滚：两台各留 `bak_20261210_kimi_channels` / `_models` / `_ratio`。

## MiniMax-M3.1 → MiniMax-M3.1-Flash 改名（2026-12-11）

- 背景：上游 `api.minimax.chat/v1/models` 里**没有** `MiniMax-M3.1` —— 按该名请求实测返回 `2013 unknown model 'minimax-m3.1'`（不计费），只有 `MiniMax-M3` 与 `MiniMax-M3.1-Flash`。此前 ch1（default）与 ch26（m3only）的 `model_mapping` 是 `{"MiniMax-M3.1": "MiniMax-M3"}`，客户买「3.1」实际拿到 M3，且生产按 M3 的 3 倍价（0.045309，代码里没有这个值）计费 —— 名实不符、代码/文档/生产三方不一致。
- 决定（2026-12-11 用户拍板）：对外主名改为上游真实名 **`MiniMax-M3.1-Flash`**；旧名 `MiniMax-M3.1` 保留为**兼容别名** —— ch1/ch26 的 `models` 与 `abilities` 保留（老客户不改代码也能继续调），`model_mapping` 把旧名映射到 Flash，但 `isAllowedPricingModel` 不再放行旧名 → 广场只展示新名（同 wan3.0-720p-官网 的旧名处理）。
- 定价：Flash 官方 ¥1.00 输入 / ¥4.00 输出 / 缓存 ¥0.10（每 1M tokens），本平台统一加 20% → 输入 ¥1.20 / 输出 ¥4.80 / 缓存 ¥0.12。
  `ModelRatio` 0.082192、`CompletionRatio` 4.0、`CacheRatio` 0.1（¥/1M = ratio × 14.6，QuotaPerUnit=500000、汇率 7.3）。**新旧两个名字必须同价**，否则改名即可套利。
  M3 是另一个上游模型（≤512k 五折 ¥2.10/¥8.40/缓存 ¥0.42），保持 0.015103 / 4.10959 不动。
- 思考深度：Flash 支持 `reasoning_effort`（low/medium/high/xhigh/max，省略时上游默认 max）。实测同一「1+1」请求默认 max 输出 31 tokens（其中 27 是思考），`low` 只输出 3 tokens。故 `relay/channel/minimax/adaptor.go` 在客户未传时注入 `medium`，显式传值一律保留；否则长任务的 reasoning token 会把账单和耗时拉满。
- 内部提示词压缩（`setting/promptcompress_setting`）默认模型同步改为 `MiniMax-M3.1-Flash`（生产未启用该功能，Enabled=false）。
- 验证口径：新名直通上游，日志 `other.upstream_model_name=MiniMax-M3.1-Flash`；旧名 `other.is_model_mapped=true` 且同样落到 Flash。缓存命中行显示 `Cache ¥0.12/M`。
- 回滚：`bak_20261211_m31_channels`（ch1/ch26 原始行）、`bak_20261211_m31_options`（ModelRatio/CompletionRatio/CacheRatio）、`bak_20261211_m31rename_*`（改名前的 models/abilities/options）。


## 按次、按秒、按张不可混

- 按次模型 `EstimateBilling` 不再给 seconds 倍率；按秒模型返回有效时长倍率，图片张数走 n。前端“/次、/秒”展示与后台实际结算须一致。
- `TASK_PRICE_PATCH` 的含义是“这些模型按次跳过倍率”，不是修复所有价格的兜底。Nano Banana Pro、Seedance Fast 等依赖 n/seconds 的模型不能放进去，否则静默少收。
- 校验阶段算好的时长/分辨率档位写入 context，`BuildRequestBody` 与 `EstimateBilling` 复用；不要“收480p的钱、上游发720p”。
- 按秒档同时核对基础价、duration/size 倍率、quota_type/endpoint、前端币种、最终结算；不能只改倍率或只改数据库基础价。
- 分辨率倍率按模型名分表；相邻公开名可能属于不同价表，不能用一张全局倍率顺带带偏标准版/官网版。
- 别名模型按**客户端对外名**计价，只有 UpstreamModelName 用于上游映射；不能按实际上游名误收另一档价。
- 保留显式0/false与“未传”的区别，optional scalar 用指针+omitempty；计费/下发不能因零值被 JSON 丢掉而分裂。

## 发布、改数据与模型可见性

顺序：**先后端发版认识新模型/倍率，再修改渠道/价格/卡片数据**。反序会出现“目录可见、调用却 invalid_model”或新价配旧倍率。

三条独立链路：

| 用户看到/使用的东西 | 来源 |
|---|---|
| 模型广场 `/api/pricing` | abilities.enabled × pricing 白名单及缓存 |
| 客户端 `/v1/models` | 启用能力 × 是否存在计费配置 |
| 生产内存路由 | channels.models 及重建的渠道缓存；无缓存部署口径另核对 |

- 下架至少同步移除 `channels.models` 源头与该模型 abilities；只删 abilities，下一次编辑渠道会由 UpdateAbilities 重建复活。
- pricing 白名单本身不等于有可用渠道；保留待恢复白名单也不自动恢复售卖。卡片 models 的描述、标签、厂商与公开价同步，不让旧文案冒充当前能力。**卡片描述是客户可见面，不写渠道/上游/套餐字样**（如「百炼 Token Plan 通道」「阿里百炼按量」「上游」「同渠道」），上游痕迹属脱敏范围；站内价恒定就别写上游的分时计价机制（如「高峰档/夜间低峰」），那既泄上游也误导客户。
- 恢复 AutoBan 渠道需同时恢复 `channels.status` 与 `abilities.enabled`，优先现有 `scripts/restore-channel.sh`；只恢复 status 会“看着正常但全503”。
- 新建/修改渠道优先管理 API，让能力/缓存按正常路径刷新。裸SQL新建渠道曾不能进入既有路由缓存，必要时经授权重启；不要把旧渠道/价格的周期刷新规律套给新渠道。
- 既有模型上下架/价格 option 的正常周期刷新不要求为每次变更重启。生效时延按当前 SYNC_FREQUENCY/pricing TTL 核对，过早读旧缓存不是失败证据。
- SQL涉及 channels/abilities/models/ModelPrice 时用事务、备份及回滚方案；跨渠道搬模型保留 group/priority/weight，不只搬 model 字符串。
- 退役 `seedance-2.5`、停用 `wan3.0-video-官网` 等不能因代码/旧卡片仍存在而擅自复活。是否在售/有渠道以当次授权和当前配置为准。

## 模型广场置顶（`models.sort_weight`，2026-11-23）

广场默认排序 = **`sort_weight` 降序 → 展示名称升序**；权重只在默认排序生效，用户切到按价格排序时不被插入。

- 权重存 `models.sort_weight`，`/api/pricing` 下发 `sort_weight` 字段。前端**不再持有置顶名单**（改造前是 `web/default/src/features/pricing/lib/filters.ts` 的 `PINNED_MODELS`，每上新品都要改代码发版）。
- 新建模型卡时 `Model.Insert()` 自动取 `MAX(sort_weight)+1` → **新上架的模型天然排在最前**，无需手工设置。
- 权重 0 / 缺失 / 负数一律当未置顶（负数可用于“压到后面”）；老卡片保持 0 时与纯名称排序一致。
- 裸 SQL 上架卡片时**必须显式写 `sort_weight`**（SQL 不走 Insert 钩子）——写当前最大值 +1 才能置顶。
- 2026-12-03 新增 `ak-seedance2.5`（米粒 API，type=72）：按次一口价 **¥5.00/次**（上游 720p ¥3/条），权重 2。
- 现行权重（2026-12-02）：`T3-seedance-2.5` = 3、`T1-seedance-2.5-720` = 2、`T5-seedance-2.5` = 2、`wan3.0-video-tj` = 2、`wan3.0-video-prime-tj` = 1，其余 0。T3 的 3 是 2026-11-23 首次上架时给的，2026-11-24 下架期间卡片保留（status=0），2026-11-30 重新上架复用同一权重；T1 是 T3 的低一档商品（720p 单档 ¥4.5/次），权重故意压在 T3 之后；T5 是同族高价档（¥7/次、支持全比例），与 T1 同权重。

## 模型供应商归类（2026-11-22）

模型广场的“供应商”标签按**模型出身**归，不是按我们从哪条渠道进货。
规则表在 `model/pricing_default.go` 的 `defaultVendorRules`（**有序切片**，先命中先算）。

- 旧版是 `map[string]string`，Go 的 map 迭代顺序随机 → 同一个模型名在不同进程可能被归到不同供应商，属不可复现分类。已改成有序规则表，短片段（"o1"/"o3"/"yi"）一律走**前缀**匹配，避免误伤。
- 口径：字节跳动（即梦/豆包/Seedance/Seedream）、阿里巴巴（万相 Wan 系 + 通义 Qwen/Tongyi）、MiniMax（H3/M 系/abab）、Google（Gemini/Nano Banana/Veo）、OpenAI、Anthropic、Moonshot、智谱、DeepSeek 等。
- **Nano Banana Pro 属于 Google**（Gemini 3 Pro Image），历史上被挂在字节跳动下，已纠正。
- 归类只覆盖**规则命中的模型**；没命中的保持未归类，不猜。
- 落库：`models.vendor_id` 为空的行在**启动迁移后**自动补齐（`model.SyncModelVendors`）；已归类的行**一律不动**，管理员手工指定的供应商不会被规则覆盖。要纠正历史误分类走 `POST /api/models/vendor/sync?force=true`（管理员），它会重写所有命中规则的模型。

## 模型标签（video / image）

标签只描述**产出形态**，不写能力细节（推理、工具、上下文长度属于逐模型属性，写进规则表立刻过期）。规则表 `model/pricing_default.go` 之外的 `model/pricing_tag_rules.go`，同样是有序切片。

- 视频/图片模型**必须**带标签：模型广场的「模型标签」筛选与卡片角标都靠它，漏标等于这个模型在筛选里搜不到（生产曾有 17~24 个视频/图片模型无标签）。
- 文本/对话模型**不挂**媒体标签：`gpt-6-luna` / `gpt-6-sol` / `gpt-6.1-sol` 历史上被挂成 `image`，已纠正。
- 同步规则：媒体模型的媒体标签必须且只能是规则给出的那个；文本模型只摘掉 `image`/`video` 这类媒体标签，**管理员写的其它标签（推理、工具、1M…）一律保留**；判不了的模型不贴标签。
- 落库：`model.SyncModelTags`（启动迁移后自动跑）；管理员手动触发走 `POST /api/models/tag/sync`。

## 同源模型的“手动换货”开关

`wan3.0-video-官网`（ch12 DashScope）与 `wan3.0-video-tj`（ch32 客美）是同一商品的两条供货链路。

- 开关：后台 渠道 → 编辑任一承载这两个模型的渠道 → 高级设置 → 路由与覆盖 → 「万相官网 → 客美 tj 换货」（卡片最上面第一张）。接口 `POST /api/video-route/policy/wan3-guanwang-tj`，策略存 `Seedance25TeHuiRoute30s` 的 `wan3_guanwang_tj_enabled`。
- 打开后中间件把 body 的 model 改名 tj（计费原点仍是 **官网**，客户账单不变）；同时写死 `duration`（官网钳制/认 `seconds`，客美 400/不认）并用官网档位倍率覆盖目标倍率（客美 1080P 是 4 倍，官网 3.148 倍，不覆盖等于多收 27%）。
- 两类请求**留在官网**：目标模型当前分组无可用渠道；画幅为自适应（客美无此档，会回落 16:9）。
- 另两类也留在官网（避免**静默涨价 / 静默报错**）：**带参考视频的请求**（客美会把参考视频秒数并入计费，而官网只按生成秒数收 —— 这类归下面那张 hk-wan3 卡）；**素材过不了客美校验的请求**（数量上限、首尾帧互斥、后缀白名单 —— 官网会静默丢素材照常出片，改派过去是硬 400）。判据直接用目标链路导出的 `ValidateIncomingMedia`，路由层不另写一套。
- 它与促销族规则（`enabled` 及各规则开关）**互不连坐**，换货不等于改价：改价仍要成对改 `ModelPrice` 与档位倍率。

### 带参考视频的万相请求 → hk-wan3（默认开启）

三条万相链路对参考视频的处置不同：官网适配器把音视频素材**整段丢弃**、`wan3.0-video-tj` 自 11-20 起把参考视频秒数**并入计费**、只有 `hk-wan3` 不收参考视频的钱（上游只按生成秒数计价）。

- 开关：同一个「路由与覆盖」区，紧跟换货卡下面；接口 `POST /api/video-route/policy/wan3-ref-video-hk`，策略存 `wan3_ref_video_hk_enabled`（**三态，缺省开启**）。关掉即退回现状。
- 触发：源模型是官网 / tj / prime-tj **且**带 `reference_video`（`media` 数组或顶层 `videos`/`video`），生成时长 **4–15 秒**。计费仍按客户请求的源模型，目标 adaptor 对 hk-wan3 不并入参考视频秒数，档位倍率按源模型覆盖。
- 不路由（即使开关开着）：时长不在 4–15 秒、画幅 adaptive、素材过不了 hk-wan3 的校验（首尾帧与参考素材互斥、图 10/视频 5/音频 5/合计 20、只收公网 http(s) 地址 —— data URI 会被本地 400，而官网根本不读素材）、目标无可用渠道。参考视频**总时长 ≤15 秒**由 hk-wan3 的 validate 在预扣前 400（不扣费不建单）。
- 它排在换货卡**之前**：带参考视频的请求先定出口为 hk-wan3，不再被换成 tj。
- 素材准入同样直接用目标链路的 `youzanwan3.ValidateIncomingMedia`（首尾帧互斥 / 数量上限 / 只收公网 http(s)），路由层不复制判据。

### hk-wan3 → 客美 tj（默认关闭）

`hk-wan3`（ch17 有赞）与 `wan3.0-video-tj`（ch32 客美）是同一档 wan3.0 商品的两种供货，换货是经营决定，做成手动开关。

- 开关：同一个「路由与覆盖」区，紧跟官网换货卡；接口 `POST /api/video-route/policy/wan3-hk-wan3-tj`，策略存 `wan3_hk_wan3_tj_enabled`（bool，缺省关闭）。
- 打开后 hk-wan3 的请求（**不带参考视频**）改名 `wan3.0-video-tj` 执行；计费原点仍是 hk-wan3，档位倍率按 hk-wan3 口径覆盖（客美 adaptor 的 1/2/4 不能用来收钱）。
- 不路由（即使开关开着）：带参考视频（客美会把参考视频秒数并入计费，hk-wan3 不收）、画幅 auto/adaptive（客美无此档会回落 16:9）、时长不在 **5–30 秒**（客美 2026-11-24 起下限 5 秒，4 秒请求会留在 hk-wan3）、素材过不了客美校验、目标无可用渠道。
- 与促销族规则、「官网 → 客美 tj」开关**互不连坐**。

## 分层验价，不用重复付费采样

1. 确定性单测覆盖所有档位、模型变体、倍率、显式零值、预扣/结算及退款不变量。
2. 对比 `ModelPrice` option、`/api/pricing`、实际可用渠道、模型广场和客户端目录；卡片可能只显示基准价，与最终分层价不同。
3. 如需确认指定渠道，不用自动路由/降级后的成功代替目标渠道证明。真实结算验证仅在明确授权与次数预算内进行。
4. map遍历/浮点截断/并发概率问题在单测确定性复现或 `go test -count` 验，不靠多建真实视频撞随机性。
5. 真任务即使本端退款，上游扣费也未必退；必须记录授权探针的上游实扣与客户端退款（既有 `OPERATOR-COST-ACCOUNTING` 台账），不能以“客户差值0”宣称无成本。

渠道各自计费维度和协议见 [渠道契约](channel-contracts.md)；安全探针和误建撤销见 [生产运维](production-operations.md)。
