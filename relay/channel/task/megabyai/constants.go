package megabyai

const ChannelName = "MegaAI"

// ModelList 是 MegaAI 渠道对外暴露的模型。
//
//   - sd-2.5：按次计费，上游固定价（与分辨率、时长无关）。
//   - wan-3.0-megabyai-retired：原名 "wan-3.0"，按次计费 + 分辨率档
//     （上游 480p ¥1.6 / 720p ¥1.8 / 1080p ¥2.0，均按「次」计）。
//     ⚠️ 2026-11-18 改名归档：MegaAI 已停售，"wan-3.0" 让给有赞新模型。
//   - seedance2.5-特惠：wan-3.0 的对外别名，参数传递完全一致，但**固定 ¥3.0/条**
//     （不分分辨率档、不乘时长；上游锁 720p 结算，成本 ¥1.8/条）。
//
// ⚠️ 上游已不再提供无后缀的 sd-2.5（/v1/models 里只剩 sd-2.5-720p 这类带档位后缀的型号），
// 生产渠道只挂 wan-3.0 与 seedance2.5-特惠；代码里保留 sd-2.5 是不破坏既有路径。
// T3Seedance25Model 是 MegaAI 渠道的按次计费模型（2026-11-23 首次上架，
// 2026-11-24 下架，**2026-11-30 重新上架**）。
//
// 上游目录（/api/pricing）**现行**口径：「30图10视频10音频，720p，4-30秒，不卡脸，
// 支持 16:9 / 9:16 / 1:1」，按次计费 ¥3.8/次，**只有 720p 一档**。
// 本站对外 ¥4.8/次（用户 2026-11-30 口径「上游 +¥1」）。
//
// ⚠️ 与 2026-11-23 首次上架时的差异（不要照抄旧配置）：
//   - 上游**取消了 480p 档**，只剩 720p：客户传 480p 必须本地 400，
//     不能静默改成 720p（收了 720p 的钱却没说清档位变了）。
//   - 上游价从「480p ¥3 / 720p ¥4」变成「720p ¥3.8」，所以本站也只剩一档价。
//   - 比例从「全比例」收窄到 16:9 / 9:16 / 1:1（本站仍透传，不做本地拦截）。
//
// 因为没有档位差价：T3 **不在** megabyaiResolutionTierModels 里，
// EstimateBilling 返回 nil，按 ModelPrice 的一口价扣费。
//
// ⚠️ 2026-12-05 变更：母本自 12-03 起上游持续 409「模型维护中」，旧名保留路由也
// 出不了片。用户要求「旧名 / 新名 T3-seedance-2.5-特惠 / flash 三个名字都可用」，
// 所以旧名现在**也映射到 flash**（见 megabyaiUpstreamModels），素材上限随之
// 收窄到 10/5/5。对客价格不变（¥4.8/次）。
const T3Seedance25Model = "T3-seedance-2.5"

// T3Seedance25FlashModel 是 T3-seedance-2.5 的 flash 档（2026-12-04 接入，同一上游 MegaAI）。
//
// 上游目录（/api/pricing）原文：「720p，时长 4–30 秒（默认 5 秒）；比例 16:9 / 9:16 /
// 1:1 / 4:3 / 3:4 / 21:9；分辨率 720p；参考素材：最多 10 张图、5 个视频、5 个音频。」
// 按次计费：上游 ¥3.8/次；本站对外 **¥4.8/次**（用户 2026-12-04 口径「价格和
// T3-seedance-2.5 一致」）。
//
// ⚠️ 与 T3-seedance-2.5 **同价但不是别名**：上游是两个并存的商品名，母本 12-03 起
// 返回 409「模型维护中」，flash 是同期上架的新档。
// ⚠️ 能力与母本**不同**：母本收 30 图 / 10 视频 / 10 音频，flash 只收 10/5/5 ——
// 不能共用能力表，也不能照抄母本的上限，否则多放的素材会被上游拒单。
// 只有 720p 一档、没有档位差价 → 不进分辨率档集合、EstimateBilling 返回 nil，
// 按 ModelPrice 一口价扣费。
const T3Seedance25FlashModel = "T3-seedance-2.5-flash"

// T3Seedance25TehuiModel 是对外「特惠」壳（2026-12-05 用户改名）：
// 客户看到的名字是 T3-seedance-2.5-特惠，实际执行落到 **T3-seedance-2.5-flash**。
//
// 为什么不是简单把母本改个名：母本 T3-seedance-2.5 自 12-03 起上游一直 409
// 「模型维护中」，而 flash 是同期可用、同价（上游 ¥3.8/次）的档。所以对客名换成
// 特惠，货源换到 flash，客户账单不变（对外 ¥4.8/次）。
//
// ⚠️ 三个名字都对外可调（T3-seedance-2.5 / T3-seedance-2.5-特惠 / T3-seedance-2.5-flash），
// 新名与 flash 名落到同一个上游档；映射见 megabyaiUpstreamModels。
// ⚠️ 能力边界必须跟 flash 一致（10 图 / 5 视频 / 5 音频），**不能**照抄母本的
// 30/10/10 —— 多放的素材上游会拒单，客户付了钱拿不到片。
// ⚠️ 对客文案已由 RedactUserLogFlash 统一摘掉 flash 字样，日志里只会看到「特惠」。
// ⚠️ 刻意**不进** seedanceroute_setting.IsT3T5SourceModel：那个开关会把请求改派到
// 漫屋 seedance-2-5，与本模型的「落 flash」语义冲突。
const T3Seedance25TehuiModel = "T3-seedance-2.5-特惠"

// MaterialLimitsFor 返回某模型的素材上限（0 = 该侧不限）。
//
// 存在的唯一原因：路由层要**改派之前**就知道目标收得下几条素材。
// 改派发生在中间件里（渠道分发之前），那时还走不到本包的校验；
// 而改派一条素材超限的请求 = 我们放行、上游拒单 —— 客户付了钱却拿不到片。
// 所以这份上限必须能被中间件读到，且与能力表**同源**（读同一份数据，
// 不许在中间件里另抄一份数字，否则改上限时两处必然漂）。
func MaterialLimitsFor(model string) (images, videos, audios int) {
	caps := capabilityFor(model)
	return caps.MaxImages, caps.MaxVideos, caps.MaxAudios
}

// T1Seedance25Model 是同上游（MegaAI，type=64）的另一档 Seedance 2.5 商品（2026-12-02 接入）。
//
// 上游目录（/api/pricing）原文：「参考素材按条计费，不额外累加参考视频秒数；文生、图生和混合
// 参考使用同一计费单位。模型：T1-seedance-2.5-720。仅支持 720p；时长为 4～30 秒的 JSON 整数。
// 画幅比例支持 21:9、16:9、9:16、1:1、4:3、3:4。提示词最多 15000 字符，默认生成声音，
// 不支持关闭声音或负面提示词字段。参考图片最多 30 张、参考视频最多 10 段、参考音频最多 10 段，
// 素材合计不超过 50 份。」
//
// 与 T3-seedance-2.5 的关系：**同一个上游、同一套任务接口，但是两个独立商品**（价格不同，
// 不能互为别名）。上游名带 `-720` 后缀，本站对外名与上游名一致，渠道无需配 model_mapping。
//
// 本站对外 **¥4.5/次**（用户 2026-12-02 口径「定价 4.5 一条」）。按次一口价、只有 720p 一档，
// 所以**不进** megabyaiResolutionTierModels / megabyaiPerSecondModels，EstimateBilling 返回 nil。
const T1Seedance25Model = "T1-seedance-2.5-720"

// T1Seedance26FlashModel 是同上游（MegaAI，type=64）的 T1 Seedance 2.6 按条档
// （2026-12-20 接入）。
//
// 上游目录（/api/pricing）原文：「仅支持 720p，时长 4–30 秒，按条计费。支持文生视频、
// 首帧、首尾帧和图音参考，最多 10 张图片、5 段音频。不支持参考视频、视频编辑和延长。
// 支持 16:9、9:16、4:3、3:4、1:1、21:9。」
//
// 本站对外 **¥4.00/次**（用户 2026-12-20 口径「定价 4 块一条」）。按次一口价、
// 只有 720p 一档，所以**不进** megabyaiResolutionTierModels / megabyaiPerSecondModels，
// EstimateBilling 返回 nil。上游名与对外名一致，渠道无需 model_mapping。
//
// ⚠️ 与 T1-seedance-2.5-720 / T3-seedance-2.5-flash 都不是别名：独立的 2.6 商品，
// 能力表单独一份（图 10 / 音 5、**不接受参考视频**），不能互相映射。
const T1Seedance26FlashModel = "T1-seedance-2.6-flash"

// T5Seedance25Model 是同上游（MegaAI，type=64）的第三档 Seedance 2.5 商品（2026-12-02 接入）。
//
// 上游目录（/api/pricing）原文：「30图10视频10音频，4-30秒，720p，不卡脸，支持全比例。」
// 按次计费：上游 ¥5.5/次；本站对外 **¥7.00/次**（用户 2026-12-02 口径「定价 7 元一条」）。
//
// 与 T3-seedance-2.5 的差异（不要照搬 T3 的配置）：
//   - 上游价不同（5.5 vs 3.8），是**独立商品**，不是别名、不能互相 mapping；
//   - T3 上游只支持 16:9 / 9:16 / 1:1，T5 上游写明「支持全比例」——
//     所以 T5 不做画幅本地拦截（21:9 / 4:3 / 3:4 均透传）。
//
// 相同部分：只出 720p、4–30 秒、30 图 / 10 视频 / 10 音频、不卡脸。
// 没有档位差价 → 不进 megabyaiResolutionTierModels / megabyaiPerSecondModels，
// EstimateBilling 返回 nil，按 ModelPrice 一口价扣费。
const T5Seedance25Model = "T5-seedance-2.5"

// Seedance26M3Model 是 2026-12-19 接入的 Seedance 2.6 档（同一上游 MegaAI）。
//
// 对外名**去掉上游档位里的 flash**（用户 2026-12-19 口径「命名把 flash 去掉」）：
//
//	对外 seedance-2.6-m3  →  上游 seedance-2.6-flash-m3
//
// 上游目录（/api/pricing）原文：「支持文生视频、首帧、首尾帧、多素材参考、视频编辑和延长。
// 4–30 秒，支持 720p 和 1080p。最多 10 张图片、5 段视频和 5 段音频。按输出秒数计费，
// 延长时只计新增秒数。参考视频只影响单价。」
//
// 本站只接**常规生成**（文生/首帧/首尾帧/多素材参考）：编辑与延长的入参语义、
// 「延长只计新增秒数」的计费口径都没有实现，不在本次接入范围内。
//
// 上游**参考视频会改变单价**（元/秒）。2026-12-23 上游改价后：
//
//	720p  无参考 ¥0.16、带参考 ¥0.32   ← 旧价 0.10 / 0.19
//	1080p 无参考 ¥0.40、带参考 ¥0.78   ← 未变
//
// 对外售价各档 **+¥0.05/秒**（用户 2026-12-23 口径「和 m1 一样，各档加 0.05」；
// 2026-12-19 那版是各档 +¥0.10，已作废）：
//
//	720p  0.21 / 0.37
//	1080p 0.45 / 0.83
//
// ⚠️ 旧对外价 720p 0.20 / 0.29 在上游涨到 0.16 / 0.32 之后，
// 「带参考视频」那档已经是**卖一张亏一张**（0.29 < 0.32），必须随上游同步改。
//
// 基准价（720p 无参考 ¥0.21/秒）落在 defaultModelPrice，其余三档由
// seedance26M3SizeRatios / seedance26M3RefVideoSizeRatios 乘上去，改价必须成对改。
const Seedance26M3Model = "seedance-2.6-m3"

// Seedance26M3UpstreamModel 是上游真实商品名（对客不可见）。
//
// 渠道 model_mapping 与 megabyaiUpstreamModels 都必须把它配到位：漏配时
// resolveMegabyaiUpstreamModel 会把对外名原样发给上游 → 上游 404。
const Seedance26M3UpstreamModel = "seedance-2.6-flash-m3"

// Seedance26FlashM1Model 是 2026-12-23 新接入的 Seedance 2.6 m1 档（同一上游 MegaAI）。
//
// **对外名保留 flash**（用户 2026-12-23 拍板）：上游还有一个同族但更贵的商品
// 叫 `seedance-2.6-m1`（720p ¥0.58/秒、支持 4K），去掉 flash 会与它撞名，
// 将来接入那个高档商品就无处安放。所以对外名 = 上游名 = `seedance-2.6-flash-m1`。
//
// 上游目录（/api/pricing）原文：「支持文生视频、首帧、首尾帧和多素材参考。
// 可生成 4–30 秒视频，支持 480p、720p 和 1080p，默认 720p。最多参考 10 张图片、
// 5 段视频和 5 段音频。支持 16:9、9:16、4:3、3:4、1:1、21:9，提供参考视频或首尾帧时
// 可选自适应比例。带参考视频：按单价计费，计费时长 = 生成时长 + 全部参考视频的实际总时长。」
//
// 上游秒价（2026-12-23，参考视频**不改单价**，只把参考视频秒数并入计费时长）：
//
//	480p  ¥0.09   720p ¥0.15   1080p ¥0.40
//
// 对外各档 **+¥0.05/秒**（用户 2026-12-23 口径「每个档位加价 0.05」）：
//
//	480p  0.14   720p 0.20   1080p 0.45
//
// 基准价 = 480p ¥0.14（最低档 = 广场徽标），720p/1080p 由
// seedance26FlashM1SizeRatios 乘上去；参考视频只并入秒数（见
// megabyaiRefVideoSecondsBilledModels），所以**不配** RefVideoSizeRatios。
//
// ⚠️ 本站只接常规生成：上游另外支持的「视频编辑 / 延长」不在本次接入范围。
const Seedance26FlashM1Model = "seedance-2.6-flash-m1"

// Seedance26FlashModel 是 2026-12-23 新增的**聚合商品** `seedance-2.6-flash`：
// 一个对客名字、两条执行链路（都是同一上游 MegaAI 的 2.6 flash 档）。
//
//	优先（成本低） seedance-2.6-flash-m1：上游 480p 0.09 / 720p 0.15 / 1080p 0.40
//	兜底（成本高） seedance-2.6-flash-m3：上游 720p 0.16 / 0.32、1080p 0.40 / 0.78
//
// 为什么优先 m1：**每一档 m1 都比 m3 便宜**（720p 0.15 < 0.16、1080p 同价但不随参考视频涨价），
// 而且 m1 多支持 480p。所以「优先价格低的」在这两条链路上恒等于「先发 m1」。
//
// **对客定价按贵的那个（m3）**（用户 2026-12-23 口径）：720p ¥0.21（带参考 ¥0.37）、
// 1080p ¥0.45（带参考 ¥0.83）；480p 只有 m1 能跑，沿用 m1 的 ¥0.14。
// 所以走 m1 时毛利更高，走 m3 兜底时也不亏。
//
// ⚠️ 计费秒数与 m1 同口径（参考视频总时长并入计费），**不能再按 m3 的口径**只算输出秒：
// m1 的实际成本 = (生成 + 参考视频) × 0.15，只收生成秒会在长参考视频的单上倒挂。
// 所以本模型进 megabyaiRefVideoSecondsBilledModels。
//
// ⚠️ 兜底只对「确定未受理」的 4xx/5xx 生效（见 controller/relay_task_fallback.go），
// 且 **480p 请求不兜底**（m3 没有 480p 档，硬转会被目标 adaptor 本地 400）。
//
// ⚠️ 与上游同名的 `seedance-2.6-flash`（0.1852/秒）**不是同一个商品**：
// 适配器里必须显式把它映射到 m1（见 megabyaiUpstreamModels），
// 漏配时会按恒等映射把请求发给上游那个贵档，等于白烧差价。
const Seedance26FlashModel = "seedance-2.6-flash"

// 2026-12-30 MegaAI HappyWan m1 两档（上游 /pricing 实有同名商品）：
//
//	happywan-m1      ：上游 480p ¥0.12 / 720p ¥0.15 / 1080p ¥0.47 元/秒
//	happywan-prime-m1：上游 480p ¥0.18 / 720p ¥0.26 / 1080p ¥0.69 元/秒
//
// 本站每档 **+¥0.05**（用户 2026-12-30 口径）：
//
//	happywan-m1      ：¥0.17 / ¥0.20 / ¥0.52 元/秒
//	happywan-prime-m1：¥0.23 / ¥0.31 / ¥0.74 元/秒
//
// 能力：4–45 秒、480p/720p/1080p、50 图 / 10 视频 / 10 音频；
// 带参考视频时「收费时长 = 生成时长 + 参考视频总时长」，单价不变
// （进 megabyaiPerSecondModels / megabyaiRefVideoSecondsBilledModels）。
// 公开名 == 上游真名，恒等映射。
const (
	HappywanM1Model      = "happywan-m1"
	HappywanPrimeM1Model = "happywan-prime-m1"
)

var (
	happywanM1Resolutions        = []string{"480p", "720p", "1080p"}
	happywanM1DefaultResolution  = "480p"
	happywanM1MaxReferenceImages = 50
	happywanM1MaxReferenceVideos = 10
	happywanM1MaxReferenceAudios = 10
	happywanM1MinSeconds         = 4
	happywanM1MaxSeconds         = 45
	happywanM1SizeRatios         = map[string]float64{"480p": 1.0, "720p": 0.20 / 0.17, "1080p": 0.52 / 0.17}
	happywanPrimeM1SizeRatios    = map[string]float64{"480p": 1.0, "720p": 0.31 / 0.23, "1080p": 0.74 / 0.23}
)

// Kling45PreviewModel 是对外「kling-4.5-preview」（2027-01-01 接入）。
//
// 上游（MegaAI，type=64）的真实商品是 kling-4.5 家族，且**分辨率编码在 SKU 名里**：
// kling-4.5-480p / kling-4.5-1080p（/v1/models 实查）。发 base 名 kling-4.5 +
// resolution 字段的上游契约没有公开依据；按 SKU 提交能保证「收哪档的钱
// 就出哪档的片」，不会出现「按 1080p 收费、按 480p 交付」的静默错档。
// 所以 BuildRequestBody 对本模型按解析出的档位重写上游 model 名，
// 见 kling45UpstreamModelFor（渠道 model_mapping 对本模型不生效，语义锁死在代码里）。
//
// 能力（上游目录原文）：1～9 张参考图、文生视频、首帧和首尾帧；
// 480p / 1080p 均支持 4–45 秒；**不支持参考视频或音频**（本地 fail-loud 400）。
//
// 对外定价（用户 2027-01-01 口径）：**按秒 + 分辨率档**，480p ¥0.3/秒、1080p ¥1/秒。
// 基准价（480p 元/秒）落在 ModelPrice（defaultModelPrice 兑底），这里只放档位倍率。
const Kling45PreviewModel = "kling-4.5-preview"

var (
	kling45Resolutions        = []string{"480p", "1080p"}
	kling45DefaultResolution  = "480p"
	kling45MaxReferenceImages = 9
	kling45MinSeconds         = 4
	kling45MaxSeconds         = 45
	// 对外秒价 ÷ 基准价（480p ¥0.3/秒）：480p 1.0、1080p 1.0/0.3。
	kling45SizeRatios = map[string]float64{"480p": 1.0, "1080p": 1.0 / 0.3}
)

// kling45UpstreamModelFor 返回该档位对应的上游 SKU 名。
// 调用方保证 resolution 已经过 resolveMegabyaiResolution 归一（480p/1080p）。
func kling45UpstreamModelFor(resolution string) string {
	if resolution == "1080p" {
		return "kling-4.5-1080p"
	}
	return "kling-4.5-480p"
}

// Seedance20FastM5Model / Seedance20M5Model 是 2026-11-24 新接入的两档（同一上游）。
//
// 上游是两个独立商品（同族但不同价，不能互为别名）：
//
//	seedance-2.0-fast-m5：480p ¥0.16/秒、720p ¥0.35/秒（**按秒**）
//	seedance-2.0-m5     ：480p ¥0.21/秒、720p ¥0.44/秒（**按秒**）
//
// 本站定价 = 上游各档 + ¥0.04/秒（老板口径「各个分辨率加 4 分钱」）：
//
//	seedance-2.0-fast-m5：480p ¥0.20/秒、720p ¥0.39/秒
//	seedance-2.0-m5     ：480p ¥0.25/秒、720p ¥0.48/秒
//
// 能力（两档相同）：9 图 / 3 视频 / 3 音频、4–15 秒、比例含 21:9、参考视频不计费。
const (
	Seedance20FastM5Model = "seedance-2.0-fast-m5"
	Seedance20M5Model     = "seedance-2.0-m5"
)

// ⚠️ 公开名带 `-m5` / `-m1` 后缀是**上游商品名**（老板指定沿用），不是渠道名：
// 面对客户的模型卡片描述里**不得**出现上游平台/渠道名（脱敏名单里有 megabyai/megaai）。

// Seedance20FastM1Model / Seedance20M1Model 是 2026-12-22 新接入的两档（同一上游）。
//
// 上游是两个独立商品（同族但不同价，不能互为别名）：
//
//	seedance-2.0-fast-m1：480p ¥0.07/秒、720p ¥0.14/秒（**按秒**）
//	seedance-2.0-m1     ：480p ¥0.09/秒、720p ¥0.19/秒（**按秒**）
//
// 本站定价 = 上游各档 + ¥0.04/秒（用户 2026-12-22 口径「上游 +4 分，同 m5 口径」）：
//
//	seedance-2.0-fast-m1：480p ¥0.11/秒、720p ¥0.18/秒
//	seedance-2.0-m1     ：480p ¥0.13/秒、720p ¥0.23/秒
//
// ⚠️ 与 m5 的关键差别（**不要照抄 m5 的计费口径**）：上游把「带参考视频」的
// 计费时长定义为「生成时长 + 全部参考视频的实际总时长」（价目原文），且单秒价不变；
// m5 是「参考视频不计费」。所以这两档进 megabyaiRefVideoSecondsBilledModels ——
// validate 阶段探测参考视频秒数写进 context，EstimateBilling 把它并入 seconds。
// 漏掉这一层就是每单按秒白送成本，且账单看不出来（客户只付了生成秒数）。
//
// 能力（两档相同）：9 图 / 3 视频 / 3 音频、4–15 秒、480p / 720p 两档。
// 画幅差异：fast 上游只支持 9:16 / 16:9，标准版上游写明「支持全比例」——
// 本站一律透传，不做画幅本地拦截。
const (
	Seedance20FastM1Model = "seedance-2.0-fast-m1"
	Seedance20M1Model     = "seedance-2.0-m1"
)

var ModelList = []string{
	"sd-2.5",
	wan30Model,
	Seedance25TeHuiModel,
	T3Seedance25Model,
	T3Seedance25FlashModel,
	T3Seedance25TehuiModel,
	T1Seedance25Model,
	T1Seedance26FlashModel,
	T5Seedance25Model,
	Seedance20FastM5Model,
	Seedance20M5Model,
	Seedance20FastM1Model,
	Seedance20M1Model,
	Seedance26M3Model,
	// 2026-12-23 新接入的 2.6 flash-m1（对外名 = 上游名）。
	Seedance26FlashM1Model,
	// 2026-12-23 聚合商品：优先 m1、失败兜底 m3（适配器内映射到 m1）。
	Seedance26FlashModel,
	// 2026-12-30 MegaAI HappyWan m1 两档（上游 /pricing 按秒三档，本站每档 +¥0.05）。
	HappywanM1Model,
	HappywanPrimeM1Model,
	// 2027-01-01 kling-4.5-preview：按秒 + 分辨率档（480p/1080p），
	// 上游 SKU 按分辨率分开（见 Kling45PreviewModel 注释）。
	Kling45PreviewModel,
}

// wan30Model 是走「统一参数 + 分辨率档按次计费」契约的模型名。
//
// ⚠️ 2026-11-18：这里**曾经**是 "wan-3.0"，但 MegaAI 渠道（type=64）已于
// 2026-11-10 停售，生产库里该渠道、其模型卡片、其 ModelPrice 键全部清空。
// 而 "wan-3.0" 这个名字 2026-11-18 被**有赞渠道的新独立模型 wan-3.0** 接管
// （按秒计费，¥0.23/秒起）。
//
// 两个商品同名会让「ModelPrice 基准价键」直接冲突：残留的按次价 ¥3.0/次
// 会覆盖新模型的按秒价，前端广场也会显示错的价格。所以这里把 MegaAI 的
// 对外名改成带后缀的**归档名**，让出 "wan-3.0" 给有赞。
//
// 改名后 MegaAI 这条链路彻底不可路由（渠道本身已不存在），属于预期结果；
// 保留本包是因为 youkou（type=59）还要复用 TaskAdaptor 的按次计费能力
// （见 relay/megabyai_channel_retired_test.go）。
const wan30Model = "wan-3.0-megabyai-retired"

// Seedance25TeHuiModel 是 wan-3.0 的对外别名（2026-10-22 新增）。
//
// 它复用 wan-3.0 的**全部**参数传递（duration / ratio / resolution / referenceImages ...），
// 只是对外价格口径不同：固定 ¥3.0/条，不按分辨率分档、不乘时长。
// 上游仍然是 wan-3.0 —— 渠道 model_mapping 配同样的映射，代码里另有兜底表，
// 渠道忘了配 mapping 时也不会把这个中文别名发给上游。
//
// ⚠️ 2026-11-18：上游名随 wan30Model 一起改为归档名 "wan-3.0-megabyai-retired"
// （原为 "wan-3.0"，让给有赞新模型）。MegaAI 渠道已停售，该链路已不可路由。
const Seedance25TeHuiModel = "seedance2.5-特惠"

// megabyaiUnifiedContractModels 是走上游「统一参数」契约的对外模型名集合。
//
// ⚠️ 必须用**精确集合**判断，不能用前缀：站内还有 seedance-2-5 / seedance-2.5 /
// seedance2.5特惠版 等一堆相近的 seedance 模型名，前缀匹配会误命中别家渠道的枚举表。
var megabyaiUnifiedContractModels = map[string]bool{
	wan30Model:             true,
	Seedance25TeHuiModel:   true,
	T3Seedance25Model:      true,
	T3Seedance25FlashModel: true,
	T3Seedance25TehuiModel: true,
	T1Seedance25Model:      true,
	T1Seedance26FlashModel: true,
	T5Seedance25Model:      true,
	Seedance20FastM5Model:  true,
	Seedance20M5Model:      true,
	Seedance20FastM1Model:  true,
	Seedance20M1Model:      true,
	Seedance26M3Model:      true,
	Seedance26FlashM1Model: true,
	// 聚合商品：能力/参数与 m1 同构，走同一套统一参数契约。
	Seedance26FlashModel: true,
	// 2026-12-30 HappyWan m1 两档：同样走统一参数契约。
	HappywanM1Model:      true,
	HappywanPrimeM1Model: true,
	// 2027-01-01 kling-4.5-preview：统一参数契约（resolution/duration/images）。
	Kling45PreviewModel: true,
}

// megabyaiResolutionTierModels 是**按分辨率档计价**的模型（其余统一契约模型是固定按次价）。
//
// ⚠️ T3-seedance-2.5 不在这里：上游 2026-11-30 起只剩 720p 一档 ¥3.8/次，
// 档位之间没有差价，按 ModelPrice 一口价扣费即可（进了这个集合就会按
// SizeRatios 再乘一次倍率，白算）。
var megabyaiResolutionTierModels = map[string]bool{
	wan30Model:            true,
	Seedance20FastM5Model: true,
	Seedance20M5Model:     true,
}

// megabyaiPerSecondModels 是**按秒 + 分辨率档**双重计价的模型（2026-11-24）。
//
// ⚠️ 与 megabyaiResolutionTierModels 的分工：那个集合里的 wan-3.0 是
// 「按次 + 分辨率档」（EstimateBilling 只给 size，**绝不能给 seconds**）；
// 这里的 m5 两档是「按秒 + 分辨率档」，必须同时给 seconds 和 size。
// 两边弄反的后果都是静默错价：少给 seconds 时 4 秒片只收 1 秒；
// 多给 seconds 时按次价被乘秒数（¥4/条 → ¥120）。
var megabyaiPerSecondModels = map[string]bool{
	Seedance20FastM5Model: true,
	Seedance20M5Model:     true,
	// 2026-12-22 两档 m1：同样按秒 + 分辨率档，另外参考视频秒数也并入计费秒数。
	Seedance20FastM1Model: true,
	Seedance20M1Model:     true,
	Seedance26M3Model:     true,
	// 2026-12-23 新接入的 2.6 flash-m1：按秒 + 分辨率档，参考视频秒数并入计费。
	Seedance26FlashM1Model: true,
	// 聚合商品沿用 m1 的执行口径（见常量注释：只收输出秒会在长参考视频上倒挂）。
	Seedance26FlashModel: true,
	// 2026-12-30 HappyWan m1 两档：按秒 + 分辨率档，参考视频秒数也并入计费。
	HappywanM1Model:      true,
	HappywanPrimeM1Model: true,
	// 2027-01-01 kling-4.5-preview：按秒 + 分辨率档（480p/1080p）。
	// 上游不支持参考视频/音频，不存在「并入秒数」的口径，不进 RefVideoSecondsBilled。
	Kling45PreviewModel: true,
}

// megabyaiRefVideoSecondsBilledModels 是「参考视频秒数按同价并入计费时长」的模型集合。
//
// 上游价目原文：「带参考视频：按单价计费，计费时长 = 生成时长 + 全部参考视频的实际总时长。」
//
// ⚠️ 只有这里列出的模型才在 validate 阶段做**计费级**探测（fail-loud）：
//   - m5 两档不列：上游口径是「参考视频不计费」，探测失败放行即可（
//     checkWan30ReferenceVideoSeconds 的现有行为）；
//   - seedance-2.6-m3 不列：参考视频只改「单价」，不改计费秒数。
//
// 漏列 = 每单按秒白送成本；错列（给不计费的模型也做 fail-loud 探测）= 合法请求
// 因为「我们抓不到素材」被 400 拒掉。两边都是错，判据必须逐模型精确。
var megabyaiRefVideoSecondsBilledModels = map[string]bool{
	Seedance20FastM1Model: true,
	Seedance20M1Model:     true,
	// seedance-2.6-flash-m1（2026-12-23）：上游原文「计费时长 = 生成时长 +
	// 全部参考视频的实际总时长」，单价不变 —— 属于「并入秒数」这一类。
	Seedance26FlashM1Model: true,
	// 聚合商品走 m1 时同样是「并入秒数」；走 m3 兜底时上游只算输出秒，
	// 我们仍按并入收 —— 只会多收不会倒挂（成本相差一档，毛利足够覆盖）。
	Seedance26FlashModel: true,
	// 2026-12-30 HappyWan m1 两档：上游「收费时长 = 生成时长 + 参考视频总时长」。
	HappywanM1Model:      true,
	HappywanPrimeM1Model: true,
}

// megabyaiUpstreamModels 是「对外模型名 → 上游模型名」的兜底表。
//
// 渠道的 model_mapping 是权威配置，但这里再兜一层：别名模型的语义是固定的
// （seedance2.5-特惠 永远是 wan-3.0），不能因为渠道漏配 mapping 就把别名原样发给上游。
var megabyaiUpstreamModels = map[string]string{
	wan30Model:           wan30Model,
	Seedance25TeHuiModel: wan30Model,
	// ⚠️ 2026-12-05 起旧名 T3-seedance-2.5 也映射到 flash（不是恒等映射了）。
	//
	// 原因：母本自 12-03 起上游持续 409「模型维护中」，旧名保留路由也出不了片；
	// 用户要求「三个名字都可用」，所以把旧名一并导到唯一在跑的 flash 档。
	// 对外价格不变（三个名字都是 ¥4.8/次），客户账单不受影响。
	// 回滚：上游母本恢复后，把这一行改回 T3Seedance25Model，并把能力表的
	// 素材上限同步改回 30/10/10（两处必须成对改，只改一处会放行超额素材）。
	T3Seedance25Model:      T3Seedance25FlashModel,
	T3Seedance25FlashModel: T3Seedance25FlashModel,
	// 特惠壳必须显式映射到 flash：不配这一行会退回「名字即上游」的恒等逻辑，
	// 上游收到 T3-seedance-2.5-特惠 会直接 404（上游没有这个商品名）。
	T3Seedance25TehuiModel: T3Seedance25FlashModel,
	T1Seedance25Model:      T1Seedance25Model,
	T1Seedance26FlashModel: T1Seedance26FlashModel,
	T5Seedance25Model:      T5Seedance25Model,
	Seedance20FastM5Model:  Seedance20FastM5Model,
	Seedance20M5Model:      Seedance20M5Model,
	// 上游名与对外名一致，恒等映射（渠道无需 model_mapping）。
	Seedance20FastM1Model: Seedance20FastM1Model,
	Seedance20M1Model:     Seedance20M1Model,
	// 对外名去掉了 flash，必须显式映射到上游真实商品名。
	Seedance26M3Model: Seedance26M3UpstreamModel,
	// 对外名保留 flash = 上游名（2026-12-23），恒等映射（渠道无需 model_mapping）。
	Seedance26FlashM1Model: Seedance26FlashM1Model,
	// 聚合商品必须显式映射到 m1：上游自己也有一个同名但更贵的 `seedance-2.6-flash`
	//（0.1852/秒），按恒等映射发出去就等于白烧差价（2026-12-23）。
	Seedance26FlashModel: Seedance26FlashM1Model,
	// HappyWan m1 两档：公开名 == 上游真实商品 ID，恒等映射。
	HappywanM1Model:      HappywanM1Model,
	HappywanPrimeM1Model: HappywanPrimeM1Model,
	// kling-4.5-preview：这里只兑底到 base 名；**真正的 SKU 按分辨率在
	// BuildRequestBody 里重写**（kling45UpstreamModelFor），因为兑底表拿不到档位。
	Kling45PreviewModel: "kling-4.5",
}

// wan30LockedTier 是「固定分辨率 + 固定时长」的档位。
type wan30LockedTier struct {
	Resolution string
	Duration   int
}

// megabyaiLockedTierModels 是能力被锁死档位的模型。
//
//   - seedance2.5-特惠：只出 720p、只出 30 秒一条。
//
// ⚠️ 这类模型的能力门控必须 **fail-loud**：客户端要别的档位时明确 400，
// 不能静默改档 —— 静默把 1080p 降成 720p，用户付了钱却拿不到想要的清晰度；
// 静默把 5 秒拉成 30 秒，客户端会以为省了钱，结果账单按次一样。
// 与 MiniMax 通道「能力门控一律 fail-loud」的口径一致。
var megabyaiLockedTierModels = map[string]wan30LockedTier{
	Seedance25TeHuiModel: {Resolution: "720p", Duration: 30},
}

// wan30ResolutionSizeRatio 是 wan-3.0 各分辨率档相对 480p 基准价的倍率。
//
// 对外价（每次）：480p ¥3.0 / 720p ¥3.5 / 1080p ¥4.0 → 1 : 3.5/3.0 : 4.0/3.0。
// 基准价（480p）落在 defaultModelPrice["wan-3.0"]，这里只放档位之间的相对倍率。
// 上游成本是 ¥1.6 / ¥1.8 / ¥2.0（每次）。
// 2026-10-22 由 ¥2.4/3.0/4.0 上调为 ¥3.0/3.5/4.0，倍率同步改为按新基准价算。
var wan30ResolutionSizeRatio = map[string]float64{
	"480p":  1.0,
	"720p":  3.5 / 3.0,
	"1080p": 4.0 / 3.0,
}

// wan30Resolutions 是上游 wan-3.0 的分辨率档（上游价目表只有这三档）。
var wan30Resolutions = []string{"480p", "720p", "1080p"}

const (
	// wan30DefaultResolution 是客户端未指定分辨率时**显式下发**给上游的档位。
	// 取上游最低档：显式下发才能保证「我们收的价」与「上游收的价」是同一档，
	// 否则会出现按 480p 计价、上游却按 1080p 收钱的倒挂。
	wan30DefaultResolution = "480p"

	// wan30ResolutionContextKey 存放本次请求解析出的分辨率档，
	// 供 EstimateBilling 复用（保证计费档位与下发档位是同一个值）。
	wan30ResolutionContextKey = "megabyai_wan30_resolution"

	// wan30DurationContextKey 存放本次请求解析出的时长（秒）。
	//
	// 按秒计费的 m5 两档靠它算钱：EstimateBilling 只在 ValidateRequestAndSetAction
	// 之后被调，把解析结果放 context 才能保证「计费秒数」与「实际下发秒数」
	// 永远是同一个值（重新解析一遍会在默认值/字段优先级上漂）。
	wan30DurationContextKey = "megabyai_wan30_duration"

	// wan30ReferenceVideoSecondsContextKey 存放本次请求的**参考视频计费秒数**
	// （逐条四舍五入后合计，与 taskcommon.ProbeAndEnforceReferenceVideos 同口径）。
	//
	// 只有 megabyaiRefVideoSecondsBilledModels 里的模型会写它：上游对这类档位
	// 按「生成时长 + 参考视频总时长」计费。EstimateBilling 用它把秒数并入 seconds，
	// 与 ValidateRequestAndSetAction 探测的是同一批素材 —— 两处绝不重新解析一遍
	// （重算会在四舍五入与素材合并口径上漂）。
	wan30ReferenceVideoSecondsContextKey = "megabyai_wan30_reference_video_seconds"

	// wan30HasReferenceVideoContextKey 存放本次请求是否带参考视频。
	//
	// Seedance 2.6 的上游对「带参考视频」收更高秒价，计费倍率必须与下发的参考视频
	// 同源：ValidateRequestAndSetAction 已经从同一份 req 算出 videos，这里只记下
	// 「有没有」，EstimateBilling 不再重新解析一遍（否则两处判定会漂）。
	wan30HasReferenceVideoContextKey = "megabyai_wan30_has_reference_video"

	// 上游 wan-3.0 的素材数量上限（上游价目说明：参考图 ≤10、参考视频 ≤5、参考音频 ≤5）。
	wan30MaxReferenceImages = 10
	wan30MaxReferenceVideos = 5
	wan30MaxReferenceAudios = 5
)

// megabyaiCapability 描述一个对外模型的能力边界。
//
// 上游同一张价目表下不同模型的档位/素材数差别很大（wan-3.0 有 1080p、
// T3 没有；T3 能收 30 张图、wan-3.0 只收 10 张）。用一张表把它们分开描述，
// 比在适配器里到处写 `if model == ...` 更好查、更好测。
//
// 零值字段的含义：
//   - Resolutions 为空 → 用 wan30Resolutions（三档）；
//   - SizeRatios 为空 → 按次固定价（不带 size 倍率）；
//   - MinSeconds/MaxSeconds 都为 0 → 不检查时长区间（上游自己决定）。
//   - MaxImages/MaxVideos/MaxAudios 为 0 → 用 wan-3.0 的 10/5/5。
type megabyaiCapability struct {
	Resolutions []string
	// DefaultResolution 是客户端**没给分辨率**时显式下发的档位；
	// 为空则回落 wan30DefaultResolution（480p，wan-3.0 的最低价档）。
	DefaultResolution string
	SizeRatios        map[string]float64
	// RefVideoSizeRatios 是**带参考视频**时的档位倍率（上游对带参考视频的单收更高秒价）。
	// 为空表示该模型不因参考视频改价；非空时 EstimateBilling 会用同档位的这里值
	// 覆盖 SizeRatios。两个 map 必须成对维护（基准价 × 倍率 = 对外秒价）。
	RefVideoSizeRatios map[string]float64

	MaxImages int
	MaxVideos int
	MaxAudios int
	// ForbidReferenceVideo 为 true 时该模型完全不接受参考视频（上游目录写明
	// 「不支持参考视频」）：本地直接 400，不靠上游拒单。
	ForbidReferenceVideo bool
	// ForbidReferenceAudio 为 true 时该模型完全不接受参考音频（上游目录写明
	// 「不支持音频」）：本地直接 400，不靠上游拒单。与 ForbidReferenceVideo
	// 分开声明：两著 upstream 口径经常不同步（如 T1 2.6 禁视频收音频）。
	ForbidReferenceAudio bool

	MinSeconds int
	MaxSeconds int
}

// t3Resolutions 是上游 T3-seedance-2.5 的分辨率档：**只有 720p**（2026-11-30 上游口径）。
// 客户传 480p / 1080p 都必须本地 400：静默改成 720p 等于收了 720p 的钱却
// 没告诉客户清晰度变了，静默按对方档位计费则是多收钱。
// 没有档位差价，所以不配 SizeRatios（EstimateBilling 返回 nil，按一口价扣费）。
var t3Resolutions = []string{"720p"}

// t3DefaultResolution 是客户没给分辨率时**显式下发**的档位。
// 只有一个档，仍然显式下发：保证「收的价」与「上游按哪档生成」是同一个档。
const t3DefaultResolution = "720p"

// t3FlashResolutions / t3FlashDefaultResolution 是 T3-seedance-2.5-flash 的档位。
// 与母本一样只有 720p，但单独一份：两者是独立商品，改一个不能带偏另一个。
var t3FlashResolutions = []string{"720p"}

const t3FlashDefaultResolution = "720p"

// t1Resolutions 是上游 T1-seedance-2.5-720 的分辨率档：**只有 720p**（上游目录写明「仅支持 720p」）。
//
// 与 T3 相同的单档口径，但两者是**独立商品**（价格不同），所以各自一份能力表，
// 改一个不会把另一个的档位带偏。
var t1Resolutions = []string{"720p"}

// t5Resolutions 是上游 T5-seedance-2.5 的分辨率档：同样只有 720p。
var t5Resolutions = []string{"720p"}

// t5DefaultResolution 是客户没给分辨率时显式下发的档位。
const t5DefaultResolution = "720p"

const t1DefaultResolution = "720p"

// t1Seedance26Resolutions / t1Seedance26DefaultResolution 是 T1-seedance-2.6-flash 的档位：
// 上游目录写明「仅支持 720p」；单列一份，避免以后改 T1 2.5 带偏 2.6。
var t1Seedance26Resolutions = []string{"720p"}

const t1Seedance26DefaultResolution = "720p"

// m5Resolutions 是上游 m5 两档的分辨率档（同样**没有 1080p**）。
// 上游价目表只有 480p / 720p 两个 resolution_prices 键，多传档位只会让上游自己拒。
var m5Resolutions = []string{"480p", "720p"}

// m5 两档的对外价（按秒）：上游各档 + ¥0.04/秒（2026-11-24 老板口径）。
//
//	seedance-2.0-fast-m5：上游 0.16 / 0.35 → 对外 0.20 / 0.39 → 倍率 1 : 1.95
//	seedance-2.0-m5     ：上游 0.21 / 0.44 → 对外 0.25 / 0.48 → 倍率 1 : 1.92
//
// 基准价（480p 元/秒）落在 defaultModelPrice，这里只放档位之间的相对倍率。
// ⚠️ 改价必须两边成对改（基准价 × 倍率 = 720p 单价），否则两档差额会漂。
var (
	m5FastResolutionSizeRatio = map[string]float64{"480p": 1.0, "720p": 0.39 / 0.20}
	m5ResolutionSizeRatio     = map[string]float64{"480p": 1.0, "720p": 0.48 / 0.25}
)

// m5 两档的素材/时长口径（上游目录原文：「9图3视频3音频，4-15秒…视频最大支持总共15s、
// 音频总共15s」）。与 T3（30/10/10、4–30 秒）**不同**，不要共用同一份上限。
const (
	m5MaxReferenceImages = 9
	m5MaxReferenceVideos = 3
	m5MaxReferenceAudios = 3
	m5MinSeconds         = 4
	m5MaxSeconds         = 15
)

// m1 两档的素材/时长口径：上游目录原文「9图3视频3音频，4-15秒，不卡脸」——
// 与 m5 数值相同，但**单独一份**：两档是独立商品，以后改 m5 的上限不该带偏 m1。
const (
	m1MaxReferenceImages = 9
	m1MaxReferenceVideos = 3
	m1MaxReferenceAudios = 3
	m1MinSeconds         = 4
	m1MaxSeconds         = 15
)

// m1 两档的分辨率档：上游价目只有 480p / 720p 两个 resolution 键。
var m1Resolutions = []string{"480p", "720p"}

// m1 两档的对外价（按秒）：上游各档 + ¥0.04/秒（2026-12-22 用户口径，同 m5）。
//
//	seedance-2.0-fast-m1：上游 0.07 / 0.14 → 对外 0.11 / 0.18 → 倍率 1 : 1.6364
//	seedance-2.0-m1     ：上游 0.09 / 0.19 → 对外 0.13 / 0.23 → 倍率 1 : 1.7692
//
// 基准价（480p 元/秒）落在 defaultModelPrice，这里只放档位之间的相对倍率。
// ⚠️ 改价必须两边成对改（基准价 × 倍率 = 720p 单价），否则两档差额会漂。
var (
	m1FastResolutionSizeRatio = map[string]float64{"480p": 1.0, "720p": 0.18 / 0.11}
	m1ResolutionSizeRatio     = map[string]float64{"480p": 1.0, "720p": 0.23 / 0.13}
)

// seedance26M3Resolutions 是上游 Seedance 2.6 的分辨率档（只有 720p / 1080p）。
// 上游另有 4k 档商品，但本模型（seedance-2.6-flash-m3）目录里只写 720p/1080p，不做 4k。
var seedance26M3Resolutions = []string{"720p", "1080p"}

const seedance26M3DefaultResolution = "720p"

// 对外秒价 ÷ 基准价（720p 无参考 ¥0.21/秒，2026-12-23）：
//
//	720p  无参考 0.21 → 1.000
//	1080p 无参考 0.45 → 2.1429
var seedance26M3SizeRatios = map[string]float64{
	"720p":  1.0,
	"1080p": 0.45 / 0.21,
}

// 带参考视频的对外秒价 ÷ 基准价（同上基准 0.21）：
//
//	720p  带参考 0.37 → 1.7619
//	1080p 带参考 0.83 → 3.9524
//
// ⚠️ 与上游成本比例不是常数（上游 720p 0.32/0.16=2.0、1080p 0.78/0.40=1.95），
// 因为对外是「各档 +¥0.05/秒」。所以必须按分辨率各配一份倍率，
// 不能用单一「参考视频倍率」×「分辨率倍率」拼 —— 那样 1080p 带参考会少收。
var seedance26M3RefVideoSizeRatios = map[string]float64{
	"720p":  0.37 / 0.21,
	"1080p": 0.83 / 0.21,
}

// seedance26FlashM1 的分辨率档（上游价目 480p / 720p / 1080p 三档）。
var seedance26FlashM1Resolutions = []string{"480p", "720p", "1080p"}

// 缺省档取 **480p**（最低价档）：我们按客户请求的分辨率收钱，
// 留空让上游按它自己的默认 720p 出片 = 按 480p 收钱、按 720p 交付（少收）。
const seedance26FlashM1DefaultResolution = "480p"

// 对外秒价 ÷ 基准价（480p ¥0.14/秒，各档 +¥0.05）：
//
//	480p  0.14 → 1.0000
//	720p  0.20 → 1.4286
//	1080p 0.45 → 3.2143
var seedance26FlashM1SizeRatios = map[string]float64{
	"480p":  1.0,
	"720p":  0.20 / 0.14,
	"1080p": 0.45 / 0.14,
}

// seedance26Flash 聚合商品的对外倍率（基准 = 480p ¥0.14/秒）。
//
// 720p / 1080p 采用**贵的那档（m3）**的对外价（用户 2026-12-23 口径），
// 480p 只有 m1 能跑，沿用 m1 的 0.14：
//
//	480p  0.14 → 1.0000
//	720p  0.21 → 1.5000
//	1080p 0.45 → 3.2143
var seedance26FlashSizeRatios = map[string]float64{
	"480p":  1.0,
	"720p":  0.21 / 0.14,
	"1080p": 0.45 / 0.14,
}

// 带参考视频的对外秒价 ÷ 同上基准：
//
//	480p  0.14 → 1.0000（m1 带参考视频不改单价）
//	720p  0.37 → 2.6429（m3 带参考价）
//	1080p 0.83 → 5.9286
var seedance26FlashRefVideoSizeRatios = map[string]float64{
	"480p":  1.0,
	"720p":  0.37 / 0.14,
	"1080p": 0.83 / 0.14,
}

// seedance26Flash 素材/时长口径与两个执行档一致（都是 4–30 秒、10 图 / 5 视频 / 5 音频）。
const (
	seedance26FlashMaxReferenceImages = 10
	seedance26FlashMaxReferenceVideos = 5
	seedance26FlashMaxReferenceAudios = 5
	seedance26FlashMinSeconds         = 4
	seedance26FlashMaxSeconds         = 30
)

// seedance26FlashM1 素材/时长口径：上游原文「4–30 秒，最多 10 张图片、5 段视频和 5 段音频」。
const (
	seedance26FlashM1MaxReferenceImages = 10
	seedance26FlashM1MaxReferenceVideos = 5
	seedance26FlashM1MaxReferenceAudios = 5
	seedance26FlashM1MinSeconds         = 4
	seedance26FlashM1MaxSeconds         = 30
)

// seedance26M3 素材/时长口径：上游原文「4–30 秒，最多 10 张图片、5 段视频和 5 段音频」。
const (
	seedance26M3MaxReferenceImages = 10
	seedance26M3MaxReferenceVideos = 5
	seedance26M3MaxReferenceAudios = 5
	seedance26M3MinSeconds         = 4
	seedance26M3MaxSeconds         = 30
)

// megabyaiCapabilities 是「对外模型名 → 能力边界」。
var megabyaiCapabilities = map[string]megabyaiCapability{
	wan30Model: {
		Resolutions: wan30Resolutions,
		SizeRatios:  wan30ResolutionSizeRatio,
		MaxImages:   wan30MaxReferenceImages,
		MaxVideos:   wan30MaxReferenceVideos,
		MaxAudios:   wan30MaxReferenceAudios,
	},
	// T3-seedance-2.5（旧名）：2026-12-05 起实际执行落 flash，素材上限必须与
	// flash 一致（10/5/5）。若仍写母本的 30/10/10，客户传第 11 张图时我们放行、
	// 上游拒单 —— 客户付了钱拿不到片。母本恢复后与映射表成对改回。
	T3Seedance25Model: {
		Resolutions:       t3Resolutions,
		DefaultResolution: t3DefaultResolution,
		MaxImages:         10,
		MaxVideos:         5,
		MaxAudios:         5,
		MinSeconds:        4,
		MaxSeconds:        30,
	},
	// T3-seedance-2.5-flash：只出 720p、4–30 秒，但**素材上限是 10/5/5**，
	// 比母本 T3 的 30/10/10 少一半以上（上游目录原文）。照抄母本会让
	// 客户传 11 张图时我们放行、上游拒单。
	// 没有档位差价（固定按次 ¥4.8），所以不配 SizeRatios。
	T3Seedance25FlashModel: {
		Resolutions:       t3FlashResolutions,
		DefaultResolution: t3FlashDefaultResolution,
		MaxImages:         10,
		MaxVideos:         5,
		MaxAudios:         5,
		MinSeconds:        4,
		MaxSeconds:        30,
	},
	// T3-seedance-2.5-特惠：对外壳，实际执行 flash，能力边界必须与 flash 完全一致
	// （10 图 / 5 视频 / 5 音频、720p、4–30 秒）。照抄母本的 30/10/10 会让客户
	// 传 11 张图时我们放行、上游拒单。
	T3Seedance25TehuiModel: {
		Resolutions:       t3FlashResolutions,
		DefaultResolution: t3FlashDefaultResolution,
		MaxImages:         10,
		MaxVideos:         5,
		MaxAudios:         5,
		MinSeconds:        4,
		MaxSeconds:        30,
	},
	// T1-seedance-2.5-720：同样 30 图 / 10 视频 / 10 音频、4–30 秒、只出 720p，
	// 没有档位差价（固定按次价），所以不配 SizeRatios。
	T1Seedance25Model: {
		Resolutions:       t1Resolutions,
		DefaultResolution: t1DefaultResolution,
		MaxImages:         30,
		MaxVideos:         10,
		MaxAudios:         10,
		MinSeconds:        4,
		MaxSeconds:        30,
	},
	// T1-seedance-2.6-flash：2026-12-20 接入，按次 ¥4.00/次。
	// 只出 720p、4–30 秒；上游：文生/首帧/首尾帧/图音参考，图 ≤10、音 ≤5，
	// **不支持参考视频**（本地 fail-loud 400）。没有档位差价，不配 SizeRatios。
	T1Seedance26FlashModel: {
		Resolutions:          t1Seedance26Resolutions,
		DefaultResolution:    t1Seedance26DefaultResolution,
		MaxImages:            10,
		MaxVideos:            0,
		MaxAudios:            5,
		ForbidReferenceVideo: true,
		MinSeconds:           4,
		MaxSeconds:           30,
	},
	// T5-seedance-2.5：与 T3 同族（720p、4–30 秒、30/10/10），但上游写明
	// 「支持全比例」，所以不做画幅限制；同样没有档位差价（固定按次 ¥7/次）。
	T5Seedance25Model: {
		Resolutions:       t5Resolutions,
		DefaultResolution: t5DefaultResolution,
		MaxImages:         30,
		MaxVideos:         10,
		MaxAudios:         10,
		MinSeconds:        4,
		MaxSeconds:        30,
	},
	Seedance20FastM5Model: {
		Resolutions: m5Resolutions,
		SizeRatios:  m5FastResolutionSizeRatio,
		MaxImages:   m5MaxReferenceImages,
		MaxVideos:   m5MaxReferenceVideos,
		MaxAudios:   m5MaxReferenceAudios,
		MinSeconds:  m5MinSeconds,
		MaxSeconds:  m5MaxSeconds,
	},
	Seedance20M5Model: {
		Resolutions: m5Resolutions,
		SizeRatios:  m5ResolutionSizeRatio,
		MaxImages:   m5MaxReferenceImages,
		MaxVideos:   m5MaxReferenceVideos,
		MaxAudios:   m5MaxReferenceAudios,
		MinSeconds:  m5MinSeconds,
		MaxSeconds:  m5MaxSeconds,
	},
	// 2026-12-22 两档 m1：按秒 + 分辨率档，参考视频秒数并入计费（见
	// megabyaiRefVideoSecondsBilledModels）。参考视频不改单价，所以不配
	// RefVideoSizeRatios。
	Seedance20FastM1Model: {
		Resolutions: m1Resolutions,
		SizeRatios:  m1FastResolutionSizeRatio,
		MaxImages:   m1MaxReferenceImages,
		MaxVideos:   m1MaxReferenceVideos,
		MaxAudios:   m1MaxReferenceAudios,
		MinSeconds:  m1MinSeconds,
		MaxSeconds:  m1MaxSeconds,
	},
	Seedance20M1Model: {
		Resolutions: m1Resolutions,
		SizeRatios:  m1ResolutionSizeRatio,
		MaxImages:   m1MaxReferenceImages,
		MaxVideos:   m1MaxReferenceVideos,
		MaxAudios:   m1MaxReferenceAudios,
		MinSeconds:  m1MinSeconds,
		MaxSeconds:  m1MaxSeconds,
	},
	Seedance26M3Model: {
		Resolutions:        seedance26M3Resolutions,
		DefaultResolution:  seedance26M3DefaultResolution,
		SizeRatios:         seedance26M3SizeRatios,
		RefVideoSizeRatios: seedance26M3RefVideoSizeRatios,
		MaxImages:          seedance26M3MaxReferenceImages,
		MaxVideos:          seedance26M3MaxReferenceVideos,
		MaxAudios:          seedance26M3MaxReferenceAudios,
		MinSeconds:         seedance26M3MinSeconds,
		MaxSeconds:         seedance26M3MaxSeconds,
	},
	// 2026-12-23 新接入：按秒 + 三档分辨率；参考视频并入秒数、不改单价，
	// 所以只配 SizeRatios，不配 RefVideoSizeRatios。
	Seedance26FlashM1Model: {
		Resolutions:       seedance26FlashM1Resolutions,
		DefaultResolution: seedance26FlashM1DefaultResolution,
		SizeRatios:        seedance26FlashM1SizeRatios,
		MaxImages:         seedance26FlashM1MaxReferenceImages,
		MaxVideos:         seedance26FlashM1MaxReferenceVideos,
		MaxAudios:         seedance26FlashM1MaxReferenceAudios,
		MinSeconds:        seedance26FlashM1MinSeconds,
		MaxSeconds:        seedance26FlashM1MaxSeconds,
	},
	// 聚合商品：档位与执行档相同，但倍率按**贵的 m3** 的对外价（480p 沿用 m1）。
	Seedance26FlashModel: {
		Resolutions:        seedance26FlashM1Resolutions,
		DefaultResolution:  seedance26FlashM1DefaultResolution,
		SizeRatios:         seedance26FlashSizeRatios,
		RefVideoSizeRatios: seedance26FlashRefVideoSizeRatios,
		MaxImages:          seedance26FlashMaxReferenceImages,
		MaxVideos:          seedance26FlashMaxReferenceVideos,
		MaxAudios:          seedance26FlashMaxReferenceAudios,
		MinSeconds:         seedance26FlashMinSeconds,
		MaxSeconds:         seedance26FlashMaxSeconds,
	},
	// 2026-12-30 MegaAI HappyWan m1 两档：上游价每档 +¥0.05 上架。
	// 上游价目：happywan-m1 0.12/0.15/0.47、happywan-prime-m1 0.18/0.26/0.69 元/秒；
	// 本站基准 = 480P 对外价，SizeRatios = 本档对外价 ÷ 基准价。
	// 带参考视频只把参考视频秒数并入计费时长，单价不变（不配 RefVideoSizeRatios）。
	HappywanM1Model: {
		Resolutions:       happywanM1Resolutions,
		DefaultResolution: happywanM1DefaultResolution,
		SizeRatios:        happywanM1SizeRatios,
		MaxImages:         happywanM1MaxReferenceImages,
		MaxVideos:         happywanM1MaxReferenceVideos,
		MaxAudios:         happywanM1MaxReferenceAudios,
		MinSeconds:        happywanM1MinSeconds,
		MaxSeconds:        happywanM1MaxSeconds,
	},
	HappywanPrimeM1Model: {
		Resolutions:       happywanM1Resolutions,
		DefaultResolution: happywanM1DefaultResolution,
		SizeRatios:        happywanPrimeM1SizeRatios,
		MaxImages:         happywanM1MaxReferenceImages,
		MaxVideos:         happywanM1MaxReferenceVideos,
		MaxAudios:         happywanM1MaxReferenceAudios,
		MinSeconds:        happywanM1MinSeconds,
		MaxSeconds:        happywanM1MaxSeconds,
	},
	// 2027-01-01 kling-4.5-preview：按秒 + 480p/1080p 两档；
	// 只收参考图（≤9），参考视频/音频本地 fail-loud 400（上游目录写明不支持）。
	Kling45PreviewModel: {
		Resolutions:          kling45Resolutions,
		DefaultResolution:    kling45DefaultResolution,
		SizeRatios:           kling45SizeRatios,
		MaxImages:            kling45MaxReferenceImages,
		ForbidReferenceVideo: true,
		ForbidReferenceAudio: true,
		MinSeconds:           kling45MinSeconds,
		MaxSeconds:           kling45MaxSeconds,
	},
}

// capabilityFor 取模型的能力表；未知模型（含 sd-2.5 这类透传模型、
// 以及锁定档位模型）回落到 wan-3.0 的默认能力表。
//
// 锁定档位模型（seedance2.5-特惠）在解析分辨率/时长时走的是另一条分支，
// 不会用到这里的 Resolutions/SizeRatios，但素材上限仍是 10/5/5，与默认一致。
func capabilityFor(model string) megabyaiCapability {
	if c, ok := megabyaiCapabilities[model]; ok {
		if len(c.Resolutions) == 0 {
			c.Resolutions = wan30Resolutions
		}
		if c.MaxImages == 0 {
			c.MaxImages = wan30MaxReferenceImages
		}
		if c.MaxVideos == 0 && !c.ForbidReferenceVideo {
			c.MaxVideos = wan30MaxReferenceVideos
		}
		if c.MaxAudios == 0 && !c.ForbidReferenceAudio {
			c.MaxAudios = wan30MaxReferenceAudios
		}
		return c
	}
	return megabyaiCapability{
		Resolutions: wan30Resolutions,
		SizeRatios:  wan30ResolutionSizeRatio,
		MaxImages:   wan30MaxReferenceImages,
		MaxVideos:   wan30MaxReferenceVideos,
		MaxAudios:   wan30MaxReferenceAudios,
	}
}
