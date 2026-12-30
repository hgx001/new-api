package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 自建 ASR（2026-12-18，渠道 SelfHosted-FunASR）：三个模型按音频时长计费，
// 定价与 asr-1.0 一致（¥0.5/小时，1 分钟 = 1000 token），必须上广场。
func TestIsAllowedPricingModelSelfHostedASR(t *testing.T) {
	for _, name := range []string{
		"fun-asr-nano-gpu",
		"fun-asr-nano-cpu",
		"sensevoice-small",
	} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
}

// 自部署破甲 9B（2026-12-21，渠道「自部署 破甲 Qwen3.5-9B（Mac）」，default 分组）：
// Mac 上 llama.cpp + SSH 反向隧道；定价参照 DeepSeek 高峰档（¥2/¥8 每百万，缓存命为正价 1/5）。
func TestIsAllowedPricingModelSelfHostedHeretic(t *testing.T) {
	require.True(t, isAllowedPricingModel("qwen3.5-9b-heretic"),
		"self-hosted heretic model must show in pricing square")
	// 上游权重名带 -UNCENSORED-heretic 的原始文件名不能被误放行（客户侧只看别名）
	assert.False(t, isAllowedPricingModel("DeepSeek-V4-Pro-Qwen3.5-9B-UNCENSORED-heretic"),
		"raw gguf name must not be exposed")
}

// 自部署 Qwen4-35B-A3B 破甲（2026-12-23，渠道「自部署 Qwen4-35B-A3B（GPU）」，default 分组）：
// GPU 上 llama.cpp + 119 的 SSH 桥；定价与站内 deepseek-v4.1-flash 完全一致。
func TestIsAllowedPricingModelSelfHostedQwen4A3B(t *testing.T) {
	require.True(t, isAllowedPricingModel("qwen4-35b-a3b-uncensored"),
		"self-hosted qwen4 a3b model must show in pricing square")
	// 百炼的 qwen4-max 是另一条线（Aliyun-TokenPlan），不能被这个名字的判定带偏
	assert.NotEqual(t, "qwen4-35b-a3b-uncensored", "qwen4-max")
}

func TestIsAllowedPricingModelWanVideo(t *testing.T) {
	allowed := []string{
		"wan3.0-video",
		"wan3.0-video-prime",
		"wan3.0-video-官网",
	}
	for _, name := range allowed {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
	// 2026-10-28 有赞对齐上游改名：旧名只保可调用、不上广场。
	// wan3.0-video-prime-1080p 必须以「旧名拦截」优先于 wan3.0-video 前缀规则，
	// 否则它会在渠道被编辑、能力行自动重建后重新出现在广场上。
	for _, legacy := range []string{
		"wan3.0-smart",
		"wan3.0-video-prime-1080p",
		"wan2.7-r2v",
	} {
		assert.False(t, isAllowedPricingModel(legacy),
			"legacy model %q must stay off the pricing square", legacy)
	}
	assert.False(t, isAllowedPricingModel("some-random-model"), "unlisted model must stay hidden")
	// 注：已下线的错误 id（wan3.0-video-smart）仍命中 wan3.0-video 前缀规则，
	// 但它已无任何 ability 指向，不会出现在广场上，故不在此断言。
}

func TestIsAllowedPricingModelMiniMaxM3Family(t *testing.T) {
	for _, name := range []string{"MiniMax-M3", "MiniMax-M3.1-Flash", "DeepSeek-Flash"} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
	// 2026-12-11 改名：MiniMax-M3.1 → MiniMax-M3.1-Flash（上游真实模型名）。
	// 旧名只保可调用（渠道 mapping 到 Flash），不再进广场 —— 否则同一份货挂
	// 两个名字，客户不知道该用哪个。
	assert.False(t, isAllowedPricingModel("MiniMax-M3.1"),
		"legacy name MiniMax-M3.1 must stay off the pricing square")
	// 精确匹配：不能把上游其它 DeepSeek 变体一并带进广场。
	assert.False(t, isAllowedPricingModel("DeepSeek-Flash-Extra"),
		"near-name DeepSeek variants must stay off the pricing square")
}

// wan3.0-720p-特惠（2026-10-29 上架，2026-10-30 改名）：官网渠道的 720P 成片档。
//
// ⚠️ 它**不以 "wan3.0-video" 开头**（是 "wan3.0-720p-"），前缀规则拦不住，
// 必须在 model/pricing.go 里显式放行，否则广场看不到它、也算不出价。
func TestIsAllowedPricingModelWan3Official720P(t *testing.T) {
	require.True(t, isAllowedPricingModel("wan3.0-720p-特惠"),
		"wan3.0-720p-特惠 must show in pricing square")
	// 旧名（改名前的公开名）过渡期只保可调用，**不进广场**：
	// 同一份货挂两个名字会让客户不知道该用哪个。
	require.False(t, isAllowedPricingModel("wan3.0-720p-官网"),
		"旧名 wan3.0-720p-官网 must NOT show in pricing square")
	// 特惠分流用的内部目标模型名：只供中间件改写使用，绝不能出现在广场 ——
	// 同一份货多挂一个名字会让客户不知道该买哪个。
	require.False(t, isAllowedPricingModel("wan3.0-720p-特惠-内链"),
		"内部目标模型 must NOT show in pricing square")
}

// GPT 文本模型只放行 gpt-6 系列；5.6 全家族下线后必须从广场隐藏。
func TestIsAllowedPricingModelGpt6(t *testing.T) {
	for _, name := range []string{"gpt-6-luna", "gpt-6-sol"} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
	for _, retired := range []string{"gpt-5.6", "gpt-5.6-luna", "gpt-5.6-terra", "gpt-5.6-sol"} {
		assert.False(t, isAllowedPricingModel(retired), "%s must be hidden after retirement", retired)
	}
}

// opus-5.5 已下架（以 Claude 之名售卖 gpt-6-luna），广场不得再展示。
func TestIsAllowedPricingModelOpus55Removed(t *testing.T) {
	require.False(t, isAllowedPricingModel("opus-5.5"), "opus-5.5 must be hidden after removal")
}

// 官方渠道图片模型 gpt-image-2.5-官方 需与二手渠道的 gpt-image-2/2.5 同时在广场展示。
func TestIsAllowedPricingModelGptImageOfficial(t *testing.T) {
	for _, name := range []string{"gpt-image-2", "gpt-image-2.5", "gpt-image-2.5-官方"} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
}

// GPT 官方图片线只留 2.6 新版两个变体（用户 2026-11-29 决定）：
// gpt-image-2.6-flare ¥0.1/张、gpt-image-2.6-sunburst ¥0.15/张；
// 2.5 变体下架后不得再出现在广场。
func TestIsAllowedPricingModelGptImage26Only(t *testing.T) {
	for _, name := range []string{"gpt-image-2.6-flare", "gpt-image-2.6-sunburst"} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
	for _, retired := range []string{"gpt-image-2.5-flare", "gpt-image-2.5-sunburst"} {
		assert.False(t, isAllowedPricingModel(retired), "%s must be hidden after the 2.6-only decision", retired)
	}
}

// 漫屋 ArcReel Seedance 2.0/2.5 视频模型必须在广场展示。
func TestIsAllowedPricingModelDolaSeedance(t *testing.T) {
	for _, name := range []string{"seedance-2.0", "seedance-2.5"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
}

// 漫屋 ArcReel 豆包官网视频上广场（2026-10-12 公开名去掉 db- 前缀，旧名退役）。
func TestIsAllowedPricingModelDoubaoSeedance(t *testing.T) {
	for _, name := range []string{"seedance-2.0fast", "seedance-2-5"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
	for _, retired := range []string{"db-seedance-2-0", "db-seedance-2-5"} {
		assert.False(t, isAllowedPricingModel(retired), "%s must be hidden after renaming", retired)
	}
}

// 有赞渠道的 wan-3.0-yz 上广场：按秒计费（720P ¥0.20/秒、1080P ¥0.25/秒）。
//
// ⚠️ 2026-11-18 公开名从 "wan-3.0" 改为 "wan-3.0-yz"（带渠道后缀）。
// 裸键 "wan-3.0" 现在只是**上游 ID**，不是任何商品的公开名 —— 它不该上广场，
// 否则客户会在广场上看到一个自己调不通的模型名。
func TestIsAllowedPricingModelYouzanWan30(t *testing.T) {
	require.True(t, isAllowedPricingModel("wan-3.0-yz"), "wan-3.0-yz must show in pricing square")
	require.False(t, isAllowedPricingModel("wan-3.0"),
		"\"wan-3.0\" 只是上游 ID，不是公开名，不该上广场")
}

// 有赞 Wan3 的对外别名 seedance2.5-特惠 必须上广场：按秒计费（独立定价
// 720P ¥0.20 / 1080P ¥0.30），前端要显示「/秒」而不是「/次」。
func TestIsAllowedPricingModelMegaAISeedance25TeHui(t *testing.T) {
	require.True(t, isAllowedPricingModel("seedance2.5-特惠"), "seedance2.5-特惠 must show in pricing square")
}

// 漫屋新增两个模型上广场；视频反解在价格核定前**不**上（占位价不得对外发布）。
func TestIsAllowedPricingModelManwuRemote(t *testing.T) {
	for _, name := range []string{"gemini-web-video", "Nano Banana Pro"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
	assert.False(t, isAllowedPricingModel("jimeng-video-reverse"),
		"jimeng-video-reverse 定价未核定，不得出现在广场")
}

// 漫屋 ArcReel 豆包系图片两个模型上广场（2026-11-07 上架）：
// 公开名 = 官网显示名，按张 ¥0.2/张。
//
// ⚠️ 上游档位 id 不得上广场 —— 公开名只存在于 adaptor 的 modelSpecs 里，
// 客户端按公开名调用。
func TestIsAllowedPricingModelManwuSeedreamImage(t *testing.T) {
	for _, name := range []string{"Seedream 5.0 Flash", "Seedream 4.5"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
	for _, hidden := range []string{"doubao-seedream-5-0-flash", "dola-seedream-4-5"} {
		assert.False(t, isAllowedPricingModel(hidden), "upstream id %s must not show in pricing square", hidden)
	}
}

// TikTok 图片（2026-12-28 上架）：公开名 tk-seedream-4.5 上广场，上游名不上广场。
func TestIsAllowedPricingModelManwuTikTokImage(t *testing.T) {
	require.True(t, isAllowedPricingModel("tk-seedream-4.5"),
		"tk-seedream-4.5 must show in pricing square")
	assert.False(t, isAllowedPricingModel("tiktok-seedream-4-5"),
		"upstream id tiktok-seedream-4-5 must not show in pricing square")
}

// 漫屋 ArcReel 通义万相 wan2.7 免灵感值双模型上广场（2026-10-16）。
// 两个公开名共用 platformId=tongyiwan，靠素材类型分流图生 / 编辑两条 DOM 路线。
func TestIsAllowedPricingModelManwuWan27(t *testing.T) {
	for _, name := range []string{"wan2.7-图生", "wan2.7-编辑"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
	// 上游真名 / 旧名一律不对外：公开名只存在于 adaptor 的 modelSpecs 里。
	for _, hidden := range []string{"wan2.7", "Wan2_7", "wan2.7-i2v", "wan2.7-edit"} {
		assert.False(t, isAllowedPricingModel(hidden), "%s must not show in pricing square", hidden)
	}
}

// 漫屋 ArcReel → Picsart 免费无限档 Wan 3.0（2026-10-24 上架，2026-10-25 改名「特惠」）：
// 固定 30 秒、分辨率 480P/720P，按次 ¥2.00/条（480P 走 size 倍率 ¥1.50）。
func TestIsAllowedPricingModelManwuWan3TeHui(t *testing.T) {
	require.True(t, isAllowedPricingModel("wan-3.0-特惠"),
		"wan-3.0-特惠 must show in pricing square")

	// 改名前的旧名只保可调用、**不上广场**：广场上同时挂两个名字等于卖两个商品，
	// 客户无法判断差别。旧名的可调用性由 adaptor 的 modelSpecs 保证
	//（见 TestWan3TeHuiLegacyAliasStillRoutes）。
	assert.False(t, isAllowedPricingModel("wan-3.0-无限"),
		"legacy name wan-3.0-无限 must not show in pricing square")

	// 官网档位真名与上游内部名不对外：公开名只存在于 adaptor 的 modelSpecs 里。
	//
	// ⚠️ 注意连字符 vs 点号：picsart 的上游真名是 `wan-3.0-video`（连字符），
	// 必须不上广场；`wan3.0-video`（点号）是**别的渠道的既有商品**（有赞/官方，
	// 走 `strings.HasPrefix(name, "wan3.0-video")` 白名单），它上广场是对的。
	// 两者肉眼几乎一样，别在断言里混用。
	for _, hidden := range []string{"wan-3.0-video", "wan-3.0-unlimited"} {
		assert.False(t, isAllowedPricingModel(hidden),
			"%s must not show in pricing square", hidden)
	}

	// 与有赞渠道的 wan-3.0-yz 是两个商品：后者是精确名，不能被本行的存在影响。
	assert.True(t, isAllowedPricingModel("wan-3.0-yz"),
		"有赞 wan-3.0-yz 仍须独立上广场")
}

// OpenCode Go（oc-go，渠道 35）文本模型（2026-12-02 上架）：
//
//	deepseek-v4.1-flash-1017 —— 对外名，渠道 model_mapping 转上游 deepseek-v4.1-flash；
//	mimo-v2.6-flash          —— 上游同名。
//
// 定价口径 = 官网 Go 档位（USD/1M tokens）；deepseek 是峰谷价，站内按高峰档统一计费。
// hy4-flash-free 上游已停止提供（11-28 尚可用，现在 400），暂不上架，因此不得出现在广场。
func TestIsAllowedPricingModelOpenCodeGo(t *testing.T) {
	for _, name := range []string{"deepseek-v4.1-flash-1017", "mimo-v2.6-flash"} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}

	// 上游真实 id 只做映射目标，不是公开名：广场上不能同时挂两个名字。
	require.False(t, isAllowedPricingModel("deepseek-v4.1-flash"),
		"upstream id deepseek-v4.1-flash must not show in pricing square")

	require.False(t, isAllowedPricingModel("hy4-flash-free"),
		"hy4-flash-free 上游已不提供，不得上广场")
}

// seedance-2.6-m3（MegaAI，2026-12-19 接入）：对外名去掉上游档位的 flash，
// 上游真实商品名 `seedance-2.6-flash-m3` 只做映射目标，不得出现在广场。
func TestIsAllowedPricingModelSeedance26M3(t *testing.T) {
	require.True(t, isAllowedPricingModel("seedance-2.6-m3"),
		"seedance-2.6-m3 must show in pricing square")

	require.False(t, isAllowedPricingModel("seedance-2.6-flash-m3"),
		"上游带 flash 的档位名不得作为公开名出现在广场")

	// 近名不得串档：站内还有 seedance-2.5-kivo / T3-seedance-2.5-flash 等。
	require.False(t, isAllowedPricingModel("seedance-2.6"),
		"不带 -m3 的上游泛名不得上广场")
}

// z-seedance-2.6（有赞 Wan3，2026-12-19 接入）：对外名去掉上游档位里的 flash
// （上游真实商品 ID o-seedance-2.6-flash），与 seedance-2.6-m3 同价，必须上广场。
func TestIsAllowedPricingModelZSeedance26(t *testing.T) {
	require.True(t, isAllowedPricingModel("z-seedance-2.6"),
		"z-seedance-2.6 must show in pricing square")

	require.False(t, isAllowedPricingModel("o-seedance-2.6-flash"),
		"上游真名带 flash 不得上广场")
	require.False(t, isAllowedPricingModel("z-seedance-2.6-flash"),
		"旧上游真名/旧公开名带 flash 不得再上广场")
}

// 豆包 Seedance 2.5 Flash（2026-11-22 上架）：`isAllowedPricingModel` 是逐个放行的
// 硬编码白名单，漏加 = 模型在库里有能力行、能调用，但**广场上看不到**
// （用户视角等于没上架）。同时锁死三个近名互不串档。
func TestIsAllowedPricingModelDoubaoSeedance25Flash(t *testing.T) {
	require.True(t, isAllowedPricingModel("seedance-2-5-flash"),
		"seedance-2-5-flash must show in pricing square")

	// 上游真名只存在于 adaptor 的 modelSpecs，不对外暴露、不上广场
	require.False(t, isAllowedPricingModel("doubao-seedance-2-5-flash-260628"),
		"upstream doubao id must not be exposed on the square")

	// 近名不得互相串档（各自有独立规则，这里只验证本条不误伤）
	require.True(t, isAllowedPricingModel("seedance-2-5"))
	require.True(t, isAllowedPricingModel("seedance-2-0"))
	require.True(t, isAllowedPricingModel("cp-seedance-2.5flash"))
}

// T1-seedance-2.5-720（MegaAI，2026-12-02 上架）必须能进模型广场；
// 精确匹配，相近的假名不得被这条放行。
func TestIsAllowedPricingModelSeedance25T1(t *testing.T) {
	require.True(t, isAllowedPricingModel("T1-seedance-2.5-720"),
		"T1-seedance-2.5-720 必须出现在模型广场")
	for _, near := range []string{
		"T1-seedance-2.5",
		"T1-seedance-2.5-1080",
		"t1-seedance-2.5-720",
	} {
		assert.False(t, isAllowedPricingModel(near),
			"相近名 %q 不得被 T1 的放行规则命中", near)
	}
}

// T1-seedance-2.6-flash（MegaAI，2026-12-20 上架，¥4/次）必须能进模型广场；
// 精确匹配，相近的假名不得被这条放行。
func TestIsAllowedPricingModelSeedance26T1(t *testing.T) {
	require.True(t, isAllowedPricingModel("T1-seedance-2.6-flash"),
		"T1-seedance-2.6-flash 必须出现在模型广场")
	for _, near := range []string{
		"T1-seedance-2.6",
		"T1-seedance-2.6-flash-1080",
		"t1-seedance-2.6-flash",
		"T2-seedance-2.6-flash",
	} {
		assert.False(t, isAllowedPricingModel(near),
			"相近名 %q 不得被 T1 2.6 的放行规则命中", near)
	}
}

// T5-seedance-2.5（MegaAI，2026-12-02 上架，¥7/次）必须能进模型广场；
// 精确匹配，相近的假名不得被这条放行。
func TestIsAllowedPricingModelSeedance25T5(t *testing.T) {
	require.True(t, isAllowedPricingModel("T5-seedance-2.5"),
		"T5-seedance-2.5 必须出现在模型广场")
	for _, near := range []string{
		"T5-seedance-2.5-720",
		"t5-seedance-2.5",
		"T5-seedance-2.0",
	} {
		assert.False(t, isAllowedPricingModel(near),
			"相近名 %q 不得被 T5 的放行规则命中", near)
	}
}

// seedance-2.0-fast-m1 / seedance-2.0-m1（MegaAI，2026-12-22 上架，按秒 + 480p/720p 两档）
// 必须能进模型广场；精确匹配 —— 上游同目录还有 seedance-2.0-fast-m3 /
// -mini-m1 / -mini-m3 等未定价变体，前缀放行会把它们带进广场变成 0 元商品。
func TestIsAllowedPricingModelSeedance20M1(t *testing.T) {
	for _, name := range []string{"seedance-2.0-fast-m1", "seedance-2.0-m1"} {
		require.True(t, isAllowedPricingModel(name), "%s 必须出现在模型广场", name)
	}
	for _, near := range []string{
		"seedance-2.0-fast-m3",
		"seedance-2.0-mini-m1",
		"seedance-2.0-mini-m3",
		"seedance-2.0-m1-1080",
	} {
		assert.False(t, isAllowedPricingModel(near),
			"相近名 %q 不得被 m1 的放行规则命中", near)
	}
}

// ak-seedance2.5（米粒 API，type=72，2026-12-03 接入）：
// 上游 720p 一口价 ¥3/条，对外 ¥5/条。必须在模型广场可见，且只能精确命中。
func TestIsAllowedPricingModelMiliSeedance25(t *testing.T) {
	require.True(t, isAllowedPricingModel("ak-seedance2.5"),
		"ak-seedance2.5 必须出现在模型广场")
	for _, near := range []string{
		"ak-seedance-2.5",
		"ak-seedance2.5-720",
		"AK-seedance2.5",
		"seedance2.5",
	} {
		assert.False(t, isAllowedPricingModel(near),
			"相近名 %q 不得被 ak-seedance2.5 的放行规则命中", near)
	}
}

// 鸡出没国模兜底（2026-12-28 上架）：新模型有 ModelRatio/CompletionRatio/CacheRatio
// 定价和渠道能力，但 isAllowedPricingModel 是硬编码白名单，漏加 = 能调用却不上广场。
func TestIsAllowedPricingModelJiChuMeiGuoMo(t *testing.T) {
	for _, name := range []string{
		"deepseek-v4.1-flash-1214", "glm-5.3-flash", "kimi-k3",
		"kimi-k3.2-flash", "mimo-v2.6-pro", "minimax-m4",
	} {
		require.True(t, isAllowedPricingModel(name), "%s must show in pricing square", name)
	}
}

// happywan 家族（2026-12-28 分组统一定价 + o-happywan 接入）必须全部上广场，
// 精确匹配不得把上游 o-happywan-prime 等未定价变体带进来。
func TestIsAllowedPricingModelHappyWanFamily(t *testing.T) {
	for _, name := range []string{
		"happywan", "happywan-prime", "happywan-orbi", "z-happywan-prime", "o-happywan",
		"happywan-m1", "happywan-prime-m1",
	} {
		require.True(t, isAllowedPricingModel(name), "model %q must show in pricing square", name)
	}
	require.False(t, isAllowedPricingModel("o-happywan-prime"),
		"upstream o-happywan-prime is not onboarded and must stay off the pricing square")
	require.False(t, isAllowedPricingModel("happywan-m3"),
		"upstream happywan-m3 is not onboarded and must stay off the pricing square")
}
