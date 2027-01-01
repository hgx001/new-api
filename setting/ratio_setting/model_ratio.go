package ratio_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
)

// from songquanpeng/one-api
const (
	USD2RMB = 7.3 // 暂定 1 USD = 7.3 RMB
	USD     = 500 // $0.002 = 1 -> $1 = 500
	RMB     = USD / USD2RMB
	// AutoDL video base price: ¥0.10 per second, stored as USD for billing.
	autoDLVideoBasePrice = 0.1 / USD2RMB
	// SeetaCloud FastH3 V2 video base price: ¥0.03 per second (480P 档).
	// 768p（720P 档）走分辨率倍率 1.667 → ¥0.05/秒，见 seeta 适配器
	// 的 v2ResolutionRatios。
	seetaVideoBasePrice = 0.03 / USD2RMB
	// SeetaCloud FastH3-Omni video base price: ¥0.02 per second (480P 档).
	// ⚠️ Omni 的基准价与 V2 **不同**：768p 倍率 2.0 → ¥0.04/秒、
	// 1080p 倍率 3.0 → ¥0.06/秒（2026-11-08 调价：480P/768P 下调、1080P 不变）。
	// 倍率与基准价必须成对改，否则单价 = 旧基准 × 新倍率。
	seetaOmniBasePrice = 0.02 / USD2RMB
	// SeetaCloud MiniMax-H3 PRISM 视频基准价（480P 档）：¥0.10/秒。
	// 768p（720P 档）走倍率 1.5 → ¥0.15/秒，见 seeta 适配器的
	// prismResolutionRatios；只开 480P/768p 两档（无 1080p）。
	seetaPrismBasePrice = 0.10 / USD2RMB
	// GPU 服务器 Qwen-Image-2.1 Omni 图片价：¥0.20/张。
	seetaQwenOmniImagePrice = 0.20 / USD2RMB
)

// modelRatio
// https://platform.openai.com/docs/models/model-endpoint-compatibility
// https://cloud.baidu.com/doc/WENXINWORKSHOP/s/Blfmc9dlf
// https://openai.com/pricing
// TODO: when a new api is enabled, check the pricing here
// 1 === $0.002 / 1K tokens
// 1 === ￥0.014 / 1k tokens

var defaultModelRatio = map[string]float64{
	//"midjourney":                50,
	"gpt-4-gizmo-*":                           15,
	"gpt-4o-gizmo-*":                          2.5,
	"gpt-4-all":                               15,
	"gpt-4o-all":                              15,
	"gpt-4":                                   15,
	"gpt-4-0613":                              15,
	"gpt-4-32k":                               30,
	"gpt-4-32k-0613":                          30,
	"gpt-4-1106-preview":                      5,    // $10 / 1M tokens
	"gpt-4-0125-preview":                      5,    // $10 / 1M tokens
	"gpt-4-turbo-preview":                     5,    // $10 / 1M tokens
	"gpt-4-vision-preview":                    5,    // $10 / 1M tokens
	"gpt-4-1106-vision-preview":               5,    // $10 / 1M tokens
	"chatgpt-4o-latest":                       2.5,  // $5 / 1M tokens
	"gpt-4o":                                  1.25, // $2.5 / 1M tokens
	"gpt-4o-audio-preview":                    1.25, // $2.5 / 1M tokens
	"gpt-4o-audio-preview-2024-10-01":         1.25, // $2.5 / 1M tokens
	"gpt-4o-2024-05-13":                       2.5,  // $5 / 1M tokens
	"gpt-4o-2024-08-06":                       1.25, // $2.5 / 1M tokens
	"gpt-4o-2024-11-20":                       1.25, // $2.5 / 1M tokens
	"gpt-4o-realtime-preview":                 2.5,
	"gpt-4o-realtime-preview-2024-10-01":      2.5,
	"gpt-4o-realtime-preview-2024-12-17":      2.5,
	"gpt-4o-mini-realtime-preview":            0.3,
	"gpt-4o-mini-realtime-preview-2024-12-17": 0.3,
	"gpt-4.1":                                 1.0,  // $2 / 1M tokens
	"gpt-4.1-2025-04-14":                      1.0,  // $2 / 1M tokens
	"gpt-4.1-mini":                            0.2,  // $0.4 / 1M tokens
	"gpt-4.1-mini-2025-04-14":                 0.2,  // $0.4 / 1M tokens
	"gpt-4.1-nano":                            0.05, // $0.1 / 1M tokens
	"gpt-4.1-nano-2025-04-14":                 0.05, // $0.1 / 1M tokens
	"gpt-image-1":                             2.5,  // $5 / 1M tokens
	"o1":                                      7.5,  // $15 / 1M tokens
	"o1-2024-12-17":                           7.5,  // $15 / 1M tokens
	"o1-preview":                              7.5,  // $15 / 1M tokens
	"o1-preview-2024-09-12":                   7.5,  // $15 / 1M tokens
	"o1-mini":                                 0.55, // $1.1 / 1M tokens
	"o1-mini-2024-09-12":                      0.55, // $1.1 / 1M tokens
	"o1-pro":                                  75.0, // $150 / 1M tokens
	"o1-pro-2025-03-19":                       75.0, // $150 / 1M tokens
	"o3-mini":                                 0.55,
	"o3-mini-2025-01-31":                      0.55,
	"o3-mini-high":                            0.55,
	"o3-mini-2025-01-31-high":                 0.55,
	"o3-mini-low":                             0.55,
	"o3-mini-2025-01-31-low":                  0.55,
	"o3-mini-medium":                          0.55,
	"o3-mini-2025-01-31-medium":               0.55,
	"o3":                                      1.0,  // $2 / 1M tokens
	"o3-2025-04-16":                           1.0,  // $2 / 1M tokens
	"o3-pro":                                  10.0, // $20 / 1M tokens
	"o3-pro-2025-06-10":                       10.0, // $20 / 1M tokens
	"o3-deep-research":                        5.0,  // $10 / 1M tokens
	"o3-deep-research-2025-06-26":             5.0,  // $10 / 1M tokens
	"o4-mini":                                 0.55, // $1.1 / 1M tokens
	"o4-mini-2025-04-16":                      0.55, // $1.1 / 1M tokens
	"o4-mini-deep-research":                   1.0,  // $2 / 1M tokens
	"o4-mini-deep-research-2025-06-26":        1.0,  // $2 / 1M tokens
	"gpt-4o-mini":                             0.075,
	"gpt-4o-mini-2024-07-18":                  0.075,
	"gpt-4-turbo":                             5, // $0.01 / 1K tokens
	"gpt-4-turbo-2024-04-09":                  5, // $0.01 / 1K tokens
	"gpt-4.5-preview":                         37.5,
	"gpt-4.5-preview-2025-02-27":              37.5,
	"gpt-5":                                   0.625,
	"gpt-5-2025-08-07":                        0.625,
	"gpt-5-chat-latest":                       0.625,
	"gpt-5-mini":                              0.125,
	"gpt-5-mini-2025-08-07":                   0.125,
	"gpt-5-nano":                              0.025,
	"gpt-5-nano-2025-08-07":                   0.025,
	// GPT-6 家族：在售档按 OpenAI 官网 Standard 档**打 8 折**（2026-12-11 官网实查
	// developers.openai.com/api/docs/pricing），换算 ratio = 本站输入价($/1M) ÷ 2。
	//   官网 in/out → 本站（×0.8）→ ratio
	//   gpt-6-astra    $10.00/$50.00 → （休眠键，本轮未动）
	//   gpt-6.1-sol     $2.00/$10.00 → $1.60/$8.00  → 0.80
	//   gpt-6.1-terra   $1.00/$5.00  → $0.80/$4.00  → 0.40
	//   gpt-6-luna      $0.10/$0.50  → $0.08/$0.40  → 0.04
	//   gpt-6.2-sol     $2.00/$10.00 → $1.60/$8.00  → 0.80
	//   gpt-6-sol   官网无单独条目，sol 档统一按 $2（休眠键，本轮未动）
	// ⚠️ 必须显式登记：GetModelRatio 精确查表，未登记的名字会回落到 37.5
	// （那等于 $75/1M，不是“便宜”，是灾难）。
	// ⚠️ 2026-12-11 官网 luna/terra 已翻倍（$0.05→$0.10、$0.50→$1.00），
	// 本站此前还挂旧价，现按官网价×0.8 同步。
	// ⚠️ 无渠道无能力的休眠键（gpt-6 / gpt-6-sol / gpt-6-astra / gpt-6.2-astra）
	// 本轮不动，仍是官网原价；恢复上架前要按同一口径归位。
	"gpt-6":         1.0, // 官网无单独条目 → sol 档 $2/$10（休眠键）
	"gpt-6.2-sol":   0.8, // 官网 $2.00/$10.00 × 0.8 → $1.60/$8.00
	"gpt-6.2-astra": 4.0, // 官网 $8/$40（休眠键）
	"gpt-6-astra":   5.0, // 官网 $10/$50（休眠键）
	"gpt-6-luna":    0.04,
	"gpt-6-sol":     1.0, // 休眠键
	"gpt-6.1-sol":   0.8,
	"gpt-6.1-terra": 0.4,
	// MiniMax 文本模型：按 MiniMax 官网价**打 8 折**（2026-12-11 实查）。
	//   MiniMax-M2.7 / MiniMax-M3：官网 Standard 档 $0.30/$1.20/缓存 $0.06
	//     → 本站 $0.24/$0.96 → 输入 ¥1.752/1M、输出 ¥7.008/1M
	//     换算：model_ratio = 1.752 ÷ 14.6 = 0.12
	//   ⚠️ 此前 ratio 误写 0.015103（少一位小数），实际按官网价的 1/10 售卖；
	//     2026-12-11 修正为官网价×0.8（仍低于官网价）。
	//   MiniMax-M3.1-Flash：官网 ¥1.00/¥4.00/缓存 ¥0.10 → 本站 ×0.8
	//     = ¥0.80/¥3.20/缓存 ¥0.08 → model_ratio = 0.80 ÷ 14.6 = 0.0547945205479452
	"MiniMax-M3":         0.12,
	"MiniMax-M3.1-Flash": 0.0547945205479452,
	// 旧名 MiniMax-M3.1 保留为兼容别名（渠道 mapping 到 Flash、不进广场），
	// 必须与 Flash 同价，否则客户改名即可套利。
	"MiniMax-M3.1": 0.0547945205479452,
	// gpt-5.6 旧名已于 2026-11-28 随「只留 6.x」下架：渠道映射、能力行、广场条目均已清掉，
	// 这里也不再保留别名，避免旧名重新带上倍率无声复活。
	"gpt-3.5-turbo":                             0.25,
	"gpt-3.5-turbo-0613":                        0.75,
	"gpt-3.5-turbo-16k":                         1.5, // $0.003 / 1K tokens
	"gpt-3.5-turbo-16k-0613":                    1.5,
	"gpt-3.5-turbo-instruct":                    0.75, // $0.0015 / 1K tokens
	"gpt-3.5-turbo-1106":                        0.5,  // $0.001 / 1K tokens
	"gpt-3.5-turbo-0125":                        0.25,
	"text-ada-001":                              0.2,
	"text-babbage-001":                          0.25,
	"text-curie-001":                            1,
	"text-davinci-edit-001":                     10,
	"code-davinci-edit-001":                     10,
	"whisper-1":                                 15,  // $0.006 / minute -> $0.006 / 150 words -> $0.006 / 200 tokens -> $0.03 / 1k tokens
	"tts-1":                                     7.5, // 1k characters -> $0.015
	"tts-1-1106":                                7.5, // 1k characters -> $0.015
	"tts-1-hd":                                  15,  // 1k characters -> $0.03
	"tts-1-hd-1106":                             15,  // 1k characters -> $0.03
	"davinci":                                   10,
	"curie":                                     10,
	"text-embedding-3-small":                    0.01,
	"text-embedding-3-large":                    0.065,
	"text-embedding-ada-002":                    0.05,
	"text-search-ada-doc-001":                   10,
	"text-moderation-stable":                    0.1,
	"text-moderation-latest":                    0.1,
	"claude-3-haiku-20240307":                   0.125, // $0.25 / 1M tokens
	"claude-3-5-haiku-20241022":                 0.5,   // $1 / 1M tokens
	"claude-haiku-4-5-20251001":                 0.5,   // $1 / 1M tokens
	"claude-3-sonnet-20240229":                  1.5,   // $3 / 1M tokens
	"claude-3-5-sonnet-20240620":                1.5,
	"claude-3-5-sonnet-20241022":                1.5,
	"claude-3-7-sonnet-20250219":                1.5,
	"claude-3-7-sonnet-20250219-thinking":       1.5,
	"claude-sonnet-4-20250514":                  1.5,
	"claude-sonnet-4-5-20250929":                1.5,
	"claude-opus-4-5-20251101":                  2.5,
	"claude-opus-4-6":                           2.5,
	"claude-opus-4-6-max":                       2.5,
	"claude-opus-4-6-high":                      2.5,
	"claude-opus-4-6-medium":                    2.5,
	"claude-opus-4-6-low":                       2.5,
	"claude-opus-4-7":                           2.5,
	"claude-opus-4-7-max":                       2.5,
	"claude-opus-4-7-xhigh":                     2.5,
	"claude-opus-4-7-high":                      2.5,
	"claude-opus-4-7-medium":                    2.5,
	"claude-opus-4-7-low":                       2.5,
	"claude-opus-4-8":                           2.5,
	"claude-opus-4-8-max":                       2.5,
	"claude-opus-4-8-xhigh":                     2.5,
	"claude-opus-4-8-high":                      2.5,
	"claude-opus-4-8-medium":                    2.5,
	"claude-opus-4-8-low":                       2.5,
	"claude-3-opus-20240229":                    7.5, // $15 / 1M tokens
	"claude-opus-4-20250514":                    7.5,
	"claude-opus-4-1-20250805":                  7.5,
	"ERNIE-4.0-8K":                              0.120 * RMB,
	"ERNIE-3.5-8K":                              0.012 * RMB,
	"ERNIE-3.5-8K-0205":                         0.024 * RMB,
	"ERNIE-3.5-8K-1222":                         0.012 * RMB,
	"ERNIE-Bot-8K":                              0.024 * RMB,
	"ERNIE-3.5-4K-0205":                         0.012 * RMB,
	"ERNIE-Speed-8K":                            0.004 * RMB,
	"ERNIE-Speed-128K":                          0.004 * RMB,
	"ERNIE-Lite-8K-0922":                        0.008 * RMB,
	"ERNIE-Lite-8K-0308":                        0.003 * RMB,
	"ERNIE-Tiny-8K":                             0.001 * RMB,
	"BLOOMZ-7B":                                 0.004 * RMB,
	"Embedding-V1":                              0.002 * RMB,
	"bge-large-zh":                              0.002 * RMB,
	"bge-large-en":                              0.002 * RMB,
	"tao-8k":                                    0.002 * RMB,
	"PaLM-2":                                    1,
	"gemini-1.5-pro-latest":                     1.25, // $3.5 / 1M tokens
	"gemini-1.5-flash-latest":                   0.075,
	"gemini-2.0-flash":                          0.05,
	"gemini-2.5-pro-exp-03-25":                  0.625,
	"gemini-2.5-pro-preview-03-25":              0.625,
	"gemini-2.5-pro":                            0.625,
	"gemini-2.5-flash-preview-04-17":            0.075,
	"gemini-2.5-flash-preview-04-17-thinking":   0.075,
	"gemini-2.5-flash-preview-04-17-nothinking": 0.075,
	"gemini-2.5-flash-preview-05-20":            0.075,
	"gemini-2.5-flash-preview-05-20-thinking":   0.075,
	"gemini-2.5-flash-preview-05-20-nothinking": 0.075,
	"gemini-2.5-flash-thinking-*":               0.075, // 用于为后续所有2.5 flash thinking budget 模型设置默认倍率
	"gemini-2.5-pro-thinking-*":                 0.625, // 用于为后续所有2.5 pro thinking budget 模型设置默认倍率
	"gemini-2.5-flash-lite-preview-thinking-*":  0.05,
	"gemini-2.5-flash-lite-preview-06-17":       0.05,
	"gemini-2.5-flash":                          0.15,
	"gemini-robotics-er-1.5-preview":            0.15,
	"gemini-embedding-001":                      0.075,
	"text-embedding-004":                        0.001,
	"chatglm_turbo":                             0.3572,     // ￥0.005 / 1k tokens
	"chatglm_pro":                               0.7143,     // ￥0.01 / 1k tokens
	"chatglm_std":                               0.3572,     // ￥0.005 / 1k tokens
	"chatglm_lite":                              0.1429,     // ￥0.002 / 1k tokens
	"glm-4":                                     7.143,      // ￥0.1 / 1k tokens
	"glm-4v":                                    0.05 * RMB, // ￥0.05 / 1k tokens
	"glm-4-alltools":                            0.1 * RMB,  // ￥0.1 / 1k tokens
	"glm-3-turbo":                               0.3572,
	"glm-4-plus":                                0.05 * RMB,
	"glm-4-0520":                                0.1 * RMB,
	"glm-4-air":                                 0.001 * RMB,
	"glm-4-airx":                                0.01 * RMB,
	"glm-4-long":                                0.001 * RMB,
	"glm-4-flash":                               0,
	"glm-4v-plus":                               0.01 * RMB,
	"qwen-turbo":                                0.8572, // ￥0.012 / 1k tokens
	"qwen-plus":                                 10,     // ￥0.14 / 1k tokens
	"text-embedding-v1":                         0.05,   // ￥0.0007 / 1k tokens
	"SparkDesk-v1.1":                            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v2.1":                            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v3.1":                            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v3.5":                            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v4.0":                            1.2858,
	"hunyuan":                                   7.143, // ¥0.1 / 1k tokens  // https://cloud.tencent.com/document/product/1729/97731#e0e6be58-60c8-469f-bdeb-6c264ce3b4d0
	// https://platform.lingyiwanwu.com/docs#-计费单元
	// 已经按照 7.2 来换算美元价格
	"yi-34b-chat-0205":       0.18,
	"yi-34b-chat-200k":       0.864,
	"yi-vl-plus":             0.432,
	"yi-large":               20.0 / 1000 * RMB,
	"yi-medium":              2.5 / 1000 * RMB,
	"yi-vision":              6.0 / 1000 * RMB,
	"yi-medium-200k":         12.0 / 1000 * RMB,
	"yi-spark":               1.0 / 1000 * RMB,
	"yi-large-rag":           25.0 / 1000 * RMB,
	"yi-large-turbo":         12.0 / 1000 * RMB,
	"yi-large-preview":       20.0 / 1000 * RMB,
	"yi-large-rag-preview":   25.0 / 1000 * RMB,
	"command":                0.5,
	"command-nightly":        0.5,
	"command-light":          0.5,
	"command-light-nightly":  0.5,
	"command-r":              0.25,
	"command-r-plus":         1.5,
	"command-r-08-2024":      0.075,
	"command-r-plus-08-2024": 1.25,
	"deepseek-chat":          0.27 / 2,
	"deepseek-coder":         0.27 / 2,
	"deepseek-reasoner":      0.55 / 2, // 0.55 / 1k tokens
	// Perplexity online 模型对搜索额外收费，有需要应自行调整，此处不计入搜索费用
	"llama-3-sonar-small-32k-chat":   0.2 / 1000 * USD,
	"llama-3-sonar-small-32k-online": 0.2 / 1000 * USD,
	"llama-3-sonar-large-32k-chat":   1 / 1000 * USD,
	"llama-3-sonar-large-32k-online": 1 / 1000 * USD,
	// grok
	"grok-3-beta":           1.5,
	"grok-3-mini-beta":      0.15,
	"grok-2":                1,
	"grok-2-vision":         1,
	"grok-beta":             2.5,
	"grok-vision-beta":      2.5,
	"grok-3-fast-beta":      2.5,
	"grok-3-mini-fast-beta": 0.3,
	// submodel
	"NousResearch/Hermes-4-405B-FP8":          0.8,
	"Qwen/Qwen3-235B-A22B-Thinking-2507":      0.6,
	"Qwen/Qwen3-Coder-480B-A35B-Instruct-FP8": 0.8,
	"Qwen/Qwen3-235B-A22B-Instruct-2507":      0.3,
	"zai-org/GLM-4.5-FP8":                     0.8,
	"openai/gpt-oss-120b":                     0.5,
	"deepseek-ai/DeepSeek-R1-0528":            0.8,
	"deepseek-ai/DeepSeek-R1":                 0.8,
	"deepseek-ai/DeepSeek-V3-0324":            0.8,
	"deepseek-ai/DeepSeek-V3.1":               0.8,
}

var defaultModelPrice = map[string]float64{
	"suno_music":                     0.1,
	"suno_lyrics":                    0.01,
	"dall-e-3":                       0.04,
	"imagen-3.0-generate-002":        0.03,
	"black-forest-labs/flux-1.1-pro": 0.04,
	"gpt-4-gizmo-*":                  0.1,
	"mj_video":                       0.8,
	"mj_imagine":                     0.1,
	"mj_edits":                       0.1,
	"mj_variation":                   0.1,
	"mj_reroll":                      0.1,
	"mj_blend":                       0.1,
	"mj_modal":                       0.1,
	"mj_zoom":                        0.1,
	"mj_shorten":                     0.1,
	"mj_high_variation":              0.1,
	"mj_low_variation":               0.1,
	"mj_pan":                         0.1,
	"mj_inpaint":                     0,
	"mj_custom_zoom":                 0,
	"mj_describe":                    0.05,
	"mj_upscale":                     0.05,
	"swap_face":                      0.05,
	"mj_upload":                      0.05,
	"sora-2":                         0.3,
	"sora-2-pro":                     0.5,
	"gpt-4o-mini-tts":                0.3,
	// ElevenLabs（elevenlabs.io 图像和视频创作台，2026-11-21 上架，只一档）：
	// 480p **¥0.25/秒** → 内部按 USD 等值存储；720p ¥0.50/秒走 size 倍率 2.0。
	//
	// ⚠️ 生产价以 DB 的 options.ModelPrice 为准，这一行只是「库里没有该键」时的兜底。
	// ⚠️ 与 CapCut 的 cp-seedance-2.5flash 是两个独立商品（不同官网、不同价），别合并。
	"el-seedance-2.5":          0.25 / USD2RMB,
	"el-seedance-2.0mini":      0.25 / USD2RMB,
	"el-gemini-1.2flash":       0.25 / USD2RMB,
	"wan3.0-video":             0.0369863,       // 480P 对外 ¥0.27/秒；内部按 USD 等值存储（0.27/7.3）。720P ¥0.54/秒、1080P ¥1.08/秒走分辨率倍率（2 / 4）
	"wan3.0-video-prime":       0.05547945,      // 480P 对外 ¥0.405/秒（标准版 1.5 倍）；内部按 USD 等值存储
	"wan3.0-smart":             0.28 / USD2RMB,  // 有赞智能调度版 480P 对外 ¥0.28/秒（720P ¥0.32/秒、1080P ¥0.40/秒走分辨率倍率）
	"wan3-新大陆":                 0.138 / USD2RMB, // 二春(erchun) Wan3.0 新线路：480P 对外 ¥0.138/秒，720P ¥0.24（×1.7391）、1080P ¥0.5（×3.6232）走分辨率倍率；上游成本 0.096/0.192/0.384 credits/秒
	"wan3.0-video-prime-1080p": 8 / USD2RMB,     // 有赞满血 30 秒档，按次计费 ¥8/次（上游 20 点数/秒 × 固定 30 秒 ≈ ¥6/次），不乘时长/分辨率倍率
	"wan3.0-video-官网":          0.2 / USD2RMB,   // 官方渠道独立模型名，上游同 wan3.0-video，480P 对外 ¥0.20/秒（720P ¥0.45/秒、1080P ¥0.80/秒）
	// 客美 Kemeitv（渠道 71，2026-11-19 上架）的两个万相「特价」变体。
	//
	// ⚠️ 它们与站内已有的 wan3.0-video / wan3.0-video-prime 是**两条独立货源**，
	//	上游给的 rate 档位结构相同（tj: 0.3/0.6/1.2，prime-tj: 0.45/0.9/1.8），
	//	但**特价档的对外价由上游单独定**，与站内标准档**不同**：
	//	标准版 wan3.0-video 是 ¥0.27/秒、prime 是 ¥0.405/秒，
	//	而客美的 tj / prime-tj 是 ¥0.138/秒、¥0.24/秒 —— 更便宜，别按标准档推算。
	//
	// 对外价口径（480P 基准）：
	//   - wan3.0-video-tj       ¥0.138/秒（720P ¥0.25、1080P ¥0.552）
	//   - wan3.0-video-prime-tj ¥0.24/秒 （720P ¥0.48、1080P ¥0.96）
	//
	// ⚠️ tj 的 720P 是**人工特价 ¥0.25/秒**，不等于基准价 × 标准 2 倍（¥0.276）。
	//	该档位由 relay/channel/task/kemeitv/constants.go 的
	//	modelResolutionSizeRatio 按「模型 + 分辨率」覆盖（0.25/0.138 ≈ 1.8116），
	//	其余档位（tj 480P/1080P、prime-tj 全档）走标准倍率 1 : 2 : 4。
	//
	// ⚠️ 内部仍按 USD 等值存储（/USD2RMB），与站内其它按秒模型口径一致。
	//	这里是**兜底默认值**：model/option.go 的 InitOptionMap 会用本表初始化
	//	options.ModelPrice，relay/helper/price.go 也会在查不到时回落到这里 ——
	//	所以改价必须改这里，否则 DB 被重置时会回落到旧价。
	"wan3.0-video-tj":       0.138 / USD2RMB, // ¥0.138/秒（480P 基准）
	"wan3.0-video-prime-tj": 0.24 / USD2RMB,  // ¥0.24/秒（480P 基准）
	// 有赞渠道新独立模型（2026-11-18 上架）：上游与旧标准版 wan3.0-video
	// 是**两个并列模型**，不是改名关系。
	//
	// ⚠️ 2026-11-18 改名：对外公开名从 "wan-3.0" 改为 **"wan-3.0-yz"**（老板定，
	// 与 wan3.0-video-官网 / wan-3.0-特惠 一致地带渠道后缀）。
	// ModelPrice 的键是**对外公开名**（计费链路读客户请求里的那个名字），
	// 所以这里是 "wan-3.0-yz"；上游 ID 仍是 "wan-3.0"（见
	// relay/channel/task/youzanwan3/constants.go 的 wan30UpstreamModel）。
	//
	// 按**秒**计费，基准档 720P 对外 **¥0.20/秒**、1080P **¥0.25/秒**
	// （老板 2026-11-18 定，分档价）。基准档取 720P（最低档），
	// 1080P 倍率 = 0.25/0.20 = 1.25（见 youzanwan3 的 wan30ResolutionSizeRatio）。
	// 内部按 USD 等值存储（0.20/7.3 = 0.0273972602739726）。
	"wan-3.0-yz": 0.20 / USD2RMB,
	// wan3.0-720p-特惠（2026-10-29 上架，2026-10-30 改名）：官网渠道的「720P 成片」档。
	// 上游只生成 480P，成片再提升到 720P 后交付，
	// 所以这里是**复合价**：生成 480P + 成片提升成本
	// （MPS 超分 0.3 元/分钟 + 极速高清转码 0.099 元/分钟 = 0.00665 元/秒）。
	//
	// ⚠️ 2026-10-30 调价 ¥0.25/秒 → ¥0.20/秒（老板拍板，走「特惠」定位）。
	//	按官网 480P 的内部成本口径 ¥0.20/秒 + 提升 ¥0.0067/秒 = ¥0.2067/秒，
	//	新售价与成本基本持平（毛利率约 −3%），是刻意让价的引流档。
	//	⚠️ 若这档要长期挂着，必须盯住官网 480P 的上游采购价：
	//	官网走的是阿里云百炼官方 API，公开原价 480P ¥0.30/秒
	//	（限时 7 折 ¥0.21/秒 是 2026-08-24~09-23 的活动价，已过期）——
	//	若采购价没有折扣且是 ¥0.30，这档实际是**亏本卖**。
	//
	// ⚠️ 这是一个**固定价**，不分分辨率倍率（只有一个输出档位 720P）。
	//	resolutionSizeRatioFor 对该模型名恒返回 1.0。
	"wan3.0-720p-特惠": 0.2 / USD2RMB, // 对外 ¥0.20/秒（复合价：480P 生成 + 成片提升 ¥0.0067，让价档）
	// 2026-10-30 改名前的公开名，过渡期**只保可调用**（不进模型广场，见
	// model/pricing.go 的 isAllowedPricingModel）。这里必须同样配价：
	// 否则旧名会走 ModelPriceHelperPerCall 的「查不到价」分支，
	// 任务按次计费算成 ¥0（**静默免单**，比报错更难发现）。
	// 旧名与新名**同价**（¥0.20/秒），避免改名前后同货不同价。
	"wan3.0-720p-官网": 0.2 / USD2RMB, // = wan3.0-720p-特惠 的旧名别名，同价同口径
	// wan3.0-720p-按次（2026-11-01 上架）：心笔 Model Router 渠道的「原生 720P」按次档。
	// 本模型**固定按次 ¥4.5/次、固定 30 秒**，与分辨率无关
	// （adaptor 的 EstimateBilling 返回 nil，不乘 seconds/size）。
	//
	// 成本口径（30 秒是这一档的成本上限，别拿短样本估毛利）：
	//	 2 秒  约 ¥0.283 → 毛利约 93.7%
	//	30 秒  约 ¥4.250 → 毛利约 5.6%
	// 30 秒档几乎贴着成本：上游一旦涨价，这档立刻倒挂，调价前先算这条。
	// ⚠️ 对外文案一律「原生 720P」，交付链路的实现细节不得外露
	//    （口径定义见 relay/channel/task/xinbiapi/constants.go）。
	"wan3.0-720p-按次": 4.5 / USD2RMB, // 对外 ¥4.5/次（固定按次，不乘时长/分辨率倍率）
	"wan2.7-r2v":     0.1 / USD2RMB, // 有赞 r2v 对外统一 ¥0.10/秒（720P/1080P 同价，上游约 2 点数/秒）
	"sd-2.5":         0.821918,      // 按次对外 ¥6/次（上游 ¥2/次 3 倍定价）；内部按 USD 等值存储（6/7.3）
	// MegaAI（newapi.megabyai.cc，type=64）2026-11-24 上架的两档（**按秒** + 分辨率档）：
	//
	//	seedance-2.0-fast-m5：上游 480p ¥0.16/秒 / 720p ¥0.35/秒 → 对外 ¥0.20 / ¥0.39
	//	seedance-2.0-m5     ：上游 480p ¥0.21/秒 / 720p ¥0.44/秒 → 对外 ¥0.25 / ¥0.48
	//
	// 定价口径 = 上游各档 **+¥0.04/秒**（用户 2026-11-24 口径「各个分辨率加 4 分钱」）。
	// 这里只能写 **480p 秒单价**：720p 由 megabyai adaptor 的 m5*ResolutionSizeRatio
	// （1.95 / 1.92）乘上去，两处必须一起改；广场徽标直接显示这个数。
	//
	// ⚠️ 按秒模型必须配价，且 adaptor 的 EstimateBilling 必须同时返回
	// seconds 与 size —— 只给 size 会按「1 秒」收费（少收）。
	"seedance-2.0-fast-m5": 0.20 / USD2RMB,
	"seedance-2.0-m5":      0.25 / USD2RMB,
	// seedance-2.0-fast-m1 / seedance-2.0-m1（MegaAI，type=64）2026-12-22 接入：
	// 与 m5 同族（480p/720p 两档、4–15 秒、9/3/3 素材），但**上游更便宜**：
	//
	//	seedance-2.0-fast-m1：上游 480p ¥0.07/秒 / 720p ¥0.14/秒 → 对外 ¥0.11 / ¥0.18
	//	seedance-2.0-m1     ：上游 480p ¥0.09/秒 / 720p ¥0.19/秒 → 对外 ¥0.13 / ¥0.23
	//
	// 定价口径 = 上游各档 **+¥0.04/秒**（用户 2026-12-22 口径「上游 +4 分，同 m5」）。
	// 这里只能写 **480p 秒单价**：720p 由 megabyai adaptor 的 m1*ResolutionSizeRatio
	// （1.6364 / 1.7692）乘上去，两处必须一起改；广场徽标直接显示这个数。
	//
	// ⚠️ 与 m5 的关键差别：上游把**参考视频总秒数**按同价并入计费时长，
	// adaptor 在 validate 阶段探测并写进 seconds。按秒模型必须同时给 seconds 与 size。
	"seedance-2.0-fast-m1": 0.11 / USD2RMB,
	"seedance-2.0-m1":      0.13 / USD2RMB,
	// seedance-2.6-m3（MegaAI，type=64）2026-12-19 接入：
	// 对外名去掉上游档位里的 flash（上游真实商品名 seedance-2.6-flash-m3）。
	// 上游**按输出秒数**计费，且参考视频会改变单价（元/秒）：
	//
	//	720p  无参考 0.10 / 带参考 0.19
	//	1080p 无参考 0.40 / 带参考 0.78
	//
	// 对外各档 +¥0.05/秒（用户 2026-12-23 口径「和 m1 一样，各档加 0.05」；
	// 2026-12-19 的「+0.10」已作废）。上游 2026-12-23 把 720p 两档涨到 0.16 / 0.32，
	// 旧对外价 0.20 / 0.29 的带参考档已经低于成本：
	//
	//	720p  0.21 / 0.37
	//	1080p 0.45 / 0.83
	//
	// ⚠️ 这里只能写 **720p 无参考** 的基准秒价（最低档 = 广场徽标），
	// 1080p 与带参考视频三档由 megabyai 的 seedance26M3SizeRatios /
	// seedance26M3RefVideoSizeRatios 乘上去，两处必须成对改。
	"seedance-2.6-m3": 0.21 / USD2RMB,
	// seedance-2.6-flash-m1（MegaAI，type=64）2026-12-23 接入：
	// **对外名保留 flash**（用户拍板）：上游另有更贵的同族商品 seedance-2.6-m1
	//（720p ¥0.58/秒、支持 4K），去 flash 会撞名。所以对外名 = 上游名，
	// 渠道无需 model_mapping。
	// 上游按秒 + 分辨率档（参考视频只并入计费秒数、不改单价）：
	//
	//	480p  0.09   720p 0.15   1080p 0.40
	//
	// 对外各档 +¥0.05/秒：
	//
	//	480p  0.14   720p 0.20   1080p 0.45
	//
	// ⚠️ 这里只写 **480p 基准秒价**；720p / 1080p 由 megabyai 的
	// seedance26FlashM1SizeRatios 乘上去，两处必须成对改。
	"seedance-2.6-flash-m1": 0.14 / USD2RMB,
	// seedance-2.6-flash（MegaAI，type=64）2026-12-23 新增**聚合商品**：
	// 优先便宜的 seedance-2.6-flash-m1，确定未受理的失败兜底贵的 seedance-2.6-m3。
	//
	// 对客定价按**贵的 m3**（用户 2026-12-23 口径）：
	//
	//	480p  0.14（只有 m1 能跑，沿用 m1 的价）
	//	720p  0.21（带参考 0.37）
	//	1080p 0.45（带参考 0.83）
	//
	// ⚠️ 这里只写 **480p 基准秒价**；其余档与带参考视频由 megabyai 的
	// seedance26FlashSizeRatios / seedance26FlashRefVideoSizeRatios 乘上去，
	// 两处必须成对改。
	"seedance-2.6-flash": 0.14 / USD2RMB,
	// z-seedance-2.6（有赞 Wan3，type=63）2026-12-19 接入：
	// 对外名去掉上游档位里的 flash（上游真实商品 ID z-seedance-2.6-flash）。
	// 与 seedance-2.6-m3 同价（用户 2026-12-19 口径「定价一样」）——
	// 720P ¥0.20/秒、1080P ¥0.50/秒；上游按「成片 + 参考视频合计秒数」计费，本站同构。
	//
	// ⚠️ 只能写 **720P 基准秒价**；1080P 由 youzanwan3 的
	// zSeedance26ResolutionSizeRatio（2.5）乘上去，两处必须成对改。
	"z-seedance-2.6": 0.20 / USD2RMB,
	// T3-seedance-2.5（MegaAI，type=64）2026-11-30 **重新上架**：
	// 上游只剩 720p 一档、按次 ¥3.8/次 → 对外 720p **¥4.8/次**（用户口径「上游 +¥1」）。
	//
	// ⚠️ 没有档位差价，所以这里就是唯一价；adaptor 不配 SizeRatios、
	// EstimateBilling 返回 nil（不乘 size/seconds），改价只改这一处。
	// ⚠️ 客户传 480p/1080p 均为本地 400（上游已取消 480p），不做静默降档。
	"T3-seedance-2.5": 4.8 / USD2RMB,
	// T3-seedance-2.5-flash（MegaAI，type=64）2026-12-04 接入：
	// 与母本同上游、同价（上游 ¥3.8/次），对外 720p **¥4.8/次**
	// （用户口径「价格和 T3-seedance-2.5 一样」）。
	//
	// ⚠️ 这里只是**兜底值**：生产价以 DB 的 options.ModelPrice 为准。
	// ⚠️ 能力与母本不同（参考素材 10 图 / 5 视频 / 5 音频），但计价类别相同：
	// 按次一口价、不配 SizeRatios、EstimateBilling 返回 nil。
	"T3-seedance-2.5-flash": 4.8 / USD2RMB,
	// T3-seedance-2.5-特惠（2026-12-05 改名）：对外壳，实际执行落到 flash。
	// 与 flash 同价 ¥4.8/次；生产价以 DB 的 options.ModelPrice 为准，这里是兜底。
	"T3-seedance-2.5-特惠": 4.8 / USD2RMB,
	// T1-seedance-2.5-720（MegaAI，type=64）2026-12-02 接入：
	// 与 T3-seedance-2.5 同上游、同一套任务接口，但为**独立商品**（价格不同，不是别名）。
	// 能力：只出 720p、4–30 秒、30 图 / 10 视 / 10 音；按次一口价对外 **¥4.5/次**
	// （用户 2026-12-02 口径「定价 4.5 一条」）。上游名带 `-720` 后缀，与对外名一致。
	//
	// ⚠️ 没有档位差价，所以这里就是唯一价：adaptor 不配 SizeRatios、
	// EstimateBilling 返回 nil（不乘 size/seconds），改价只改这一处。
	"T1-seedance-2.5-720": 4.5 / USD2RMB,
	// T1-seedance-2.6-flash（MegaAI，type=64）2026-12-20 接入：
	// 独立商品（不是 2.5 的别名）：只出 720p、4–30 秒、图 ≤10 / 音 ≤5、
	// 不支持参考视频；按次一口价对外 **¥4.00/次**（用户 2026-12-20 口径「定价 4 块一条」）。
	// 上游名与对外名一致，渠道无需 model_mapping（生产价以 DB options.ModelPrice 为准）。
	//
	// ⚠️ 没有档位差价，adaptor 不配 SizeRatios、EstimateBilling 返回 nil。
	"T1-seedance-2.6-flash": 4.0 / USD2RMB,
	// T5-seedance-2.5（MegaAI，type=64）2026-12-02 接入：
	// 与 T3/T1 同上游、同一套任务接口，但为**独立商品**（上游 ¥5.5/次，不是别名）。
	// 能力：只出 720p、4–30 秒、30 图 / 10 视 / 10 音，上游写明「支持全比例」；
	// 按次一口价对外 **¥7.00/次**（用户 2026-12-02 口径「定价 7 元一条」）。
	//
	// ⚠️ 没有档位差价，所以这里就是唯一价：adaptor 不配 SizeRatios、
	// EstimateBilling 返回 nil（不乘 size/seconds），改价只改这一处。
	"T5-seedance-2.5": 7.0 / USD2RMB,
	// ak-seedance2.5（米粒 API，type=72）2026-12-03 接入：
	// 上游目录 720p 一口价 ¥3/条（GET /v1/models 的 pricing.amount=3），
	// 对外按次一口价 **¥5.00/条**（用户 2026-12-03 口径「定价 5 块一条」）。
	//
	// ⚠️ 没有档位差价：adaptor 不配 SizeRatios、EstimateBilling 返回 nil
	// （不乘 size/seconds），改价只改这一处。
	"ak-seedance2.5": 5.0 / USD2RMB,
	// seedance-2.5-kivo（有赞 Wan3，type=63）2026-11-30 上架：
	// 上游按秒 + 分辨率档 480p 0.20 / 720p 0.35 / 1080p 1.00（参考视频不额外收费），
	// 对外每档 +¥0.05/秒 → 480P ¥0.25 / 720P ¥0.40 / 1080P ¥1.05（4K 不卖）。
	//
	// ⚠️ 这里只能写 **480P 基准档秒单价**（= 最低价档），720P/1080P
	// 由 kivoResolutionSizeRatio（1.6 / 4.2）乘上去，两处必须成对改。
	// 缺省交付档是 720P，但**标价挂最低档**（与 hk-wan3 同口径）。
	// ⚠️ 按秒模型必须同时给 seconds 与 size（见 youzanwan3.EstimateBilling）。
	"seedance-2.5-kivo": 0.25 / USD2RMB,
	// happywan / happywan-prime（有赞 Wan3，type=63）2026-12-08 上架：
	// 上游 tiered_expr **按秒 + 分辨率档**，参考视频秒数并入：
	//   (seconds + input_video_seconds) × 0.13 / 0.26 / 0.52（happywan）
	//   (seconds + input_video_seconds) × 0.208 / 0.416 / 0.819（prime）
	// 对外（用户 2026-12-08 口径「跟上游对齐，每一档 +¥0.05」）：
	//   0.18 / 0.31 / 0.57 与 0.258 / 0.466 / 0.869 元/秒
	//
	// ⚠️ 这里只能写 **480P 基准档秒单价**（= 最低价档 = 广场徽标），
	// 720P / 1080P 由 adaptor 的 happyWanResolutionSizeRatio /
	// happyWanPrimeResolutionSizeRatio 乘上去，两处必须成对改。
	// ⚠️ 按秒模型：EstimateBilling 必须回 seconds + size，且参考视频秒数并入
	// seconds（少了就是按一条固定价收 / 少收参考时长）。
	"happywan":       0.18 / USD2RMB,
	"happywan-prime": 0.258 / USD2RMB,
	// happywan-orbi / z-happywan-prime（有赞 Wan3，type=63）2026-12-18 上架：
	// 上游 tiered_expr **按输出秒数 + 分辨率档**，参考视频不另计时长：
	//   output_seconds × 0.116 / 0.185 / 0.277（happywan-orbi）
	//   output_seconds × 0.156 / 0.234 / 0.351（z-happywan-prime）
	// 对外（2026-12-28 用户口径「带 prime 的是另外一组，分开统一」）：
	//   非 prime 组统一到 happywan：    0.18 / 0.31 / 0.57 元/秒
	//   prime 组统一到 happywan-prime： 0.258 / 0.466 / 0.869 元/秒
	// 各自计费口径不变（orbi / z-prime 仍只按输出秒数，不并入参考视频秒数）。
	//
	// ⚠️ 只能写 **480P 基准档秒单价**（= 最低价档 = 广场徽标），
	// 720P / 1080P 由 adaptor 的 happyWanOrbiResolutionSizeRatio /
	// zHappyWanPrimeResolutionSizeRatio 乘上去，两处必须成对改。
	"happywan-orbi":    0.18 / USD2RMB,
	"z-happywan-prime": 0.258 / USD2RMB,
	// o-happywan（有赞 Wan3，type=63，2026-12-28 接入；2026-12-30 上游涨价至 3/4/5）：
	// 上游 **按条 + 分辨率档** 3 / 4 / 5 元（有无参考视频同价），
	// 对外每档 +¥1/条 → 480P ¥4 / 720P ¥5 / 1080P ¥6 元/条。
	// ⚠️ 按条键，值单位是「人民币/条」（不是 ¥/秒）；基准档 480P = 4/7.3，
	// 720P/1080P 由 oHappyWanResolutionSizeRatio（5/4、6/4）乘上去，
	// EstimateBilling 只给 size、**绝不能给 seconds**。
	"o-happywan": 4.0 / USD2RMB,
	// kling-4.5-preview（MegaAI type=64 + 客美 type=71 双渠道聚合，2027-01-01 接入）：
	// 对外**按秒 + 分辨率档**：480p ¥0.3/秒、1080p ¥1/秒（用户 2027-01-01 口径）。
	// ⚠️ 只能写 **480p 基准档秒单价**，1080p 由 megabyai kling45SizeRatios（1/0.3）
	// 与客美 modelResolutionPriceCNY（1080P 绝对价 ¥1）各自乘上去，两处成对改。
	// MegaAI 侧按分辨率 SKU 提交（kling-4.5-480p / -1080p）；客美上游名 kling-4-5-preview。
	"kling-4.5-preview": 0.3 / USD2RMB,
	// sd2.5-yg（有赞 Wan3，type=63）2026-12-12 上架：
	// 上游 billing_expr **按条** ¥3.0/条（480p/720p × 有无参考视频 四个 tier 同成本）。
	// 对外（2026-12-13 用户口径）480P **¥4.50** / 720P **¥5.00**。
	//
	// ⚠️ 这是**按条**键，值单位是「人民币/条」（不是 ¥/秒）：4.5/7.3 ≈ 0.6164383561643836。
	// 只能写 **480P 基准档**（最低价档），720P 由
	// sd25YgResolutionSizeRatio（5.00/4.50）/ YouzanWan3Pricing.Ratios 乘上去，
	// 多处必须成对改。
	// ⚠️ 两档不同价 → 本模型**不能**进 constant.TaskPerCallModels（会清空 size 倍率）。
	"sd2.5-yg": 4.5 / USD2RMB,
	// T3-seedance-2.5 已于 2026-11-24 下架（同渠道换成上面两档），
	// 2026-11-30 重新上架（720p 一档 ¥4.8/次），见上方价格键。
	// ⚠️ "wan-3.0" 这个 ModelPrice 键**曾经**存在过，现在归位给
	// "wan-3.0-yz"（有赞渠道的新独立模型，2026-11-18 上架，按秒计费
	// ¥0.20/秒起）。
	//
	// "wan-3.0" 本身**曾经**是 MegaAI 渠道 Wan3.0 满参版的按次价
	// （480p ¥3.0/次、720p ¥3.5/次、1080p ¥4.0/次，基准键值 3.0/USD2RMB）。
	// MegaAI 渠道（type=64）已于 2026-11-10 停售，生产库里该渠道、其卡片、
	// 其 ModelPrice 键都已清空 —— 但**代码默认值还留着**，会造成两个后果：
	//   1. 键名冲突：残留的 ¥3.0/**次** 会覆盖有赞新模型的 ¥0.20/**秒**，前端广场
	//      显示错价、计费口径全错；
	//   2. 谁写进 DB 的 ModelPrice 谁生效，不看代码默认值 —— 但**代码默认值会被
	//      AddAll 合并进内存**，DB 里缺键时静默用错价。
	// 所以这里必须删掉，不能留。MegaAI 侧对应的上游名同步改成归档名
	// "wan-3.0-megabyai-retired"（见 relay/channel/task/megabyai/constants.go）。
	//
	// ⚠️ 裸键 "wan-3.0" 现在**也没有** ModelPrice —— 它只是上游 ID，
	// 不是任何商品的公开名。计费按公开名取价，给上游 ID 配价等于配了个
	// 没人调用的键（客户调 wan-3.0-yz 时读的是 "wan-3.0-yz"）。
	"wan-3.0-特惠": 1.5 / USD2RMB, // 漫屋 ArcReel → Picsart 特惠档 Wan 3.0（2026-10-24 上架，原名 wan-3.0-无限，2026-10-25 改名）：固定 30 秒，**按次计费，480P ¥1.50 / 720P ¥2.00**。这里配的是**最低档 480P 的 ¥1.50** —— 模型广场徽标直接显示这个数，配 720P 的 ¥2.00 会让徽标显示 ¥2 而客户最低能买到 ¥1.50，看着像涨价。720P 由 manwu adaptor 的 picsart720PSizeRatio（2.0/1.5）乘上去，两处必须一起改。与有赞的 `wan-3.0` 是两个不同商品（不同渠道/不同上游），不要合并或互相别名化
	// 改名前的公开名，过渡期**只保可调用**（不进模型广场，见 model/pricing.go 的
	// isAllowedPricingModel）。这里必须同样配价：否则 DB 的 ModelPrice 改名后，
	// 旧名会走 ModelPriceHelperPerCall 的「查不到价」分支，任务按次计费算成 ¥0
	// （静默免单，比报错更难发现）。清理时机与 adaptor.go 的 ModelWan3TeHuiLegacy 同步。
	"wan-3.0-无限": 1.5 / USD2RMB, // = wan-3.0-特惠 的旧名别名，同价同口径（480P 基价，720P 同样走倍率）
	// 2026-10-29 起挂在有赞 Wan3 上（上游 wan3.0-video-prime 执行），**按秒**计费，
	// 独立定价：720P ¥0.20/秒（这里配的就是基准档 720P）、1080P ¥0.30/秒。
	// 1080P 的 1.5 倍率由 youzanwan3 的 tehuiResolutionSizeRatio 乘上去，
	// 与 prime 的 1.2 不同 —— 两处不要互相抄。
	// 这一行只是「DB 的 ModelPrice 里没有这个键」时的兜底；生产以 options 为准。
	"seedance2.5-特惠": 0.20 / USD2RMB,
	// seedance2.5-活动（2026-11-02 上架）：seedance2.5 促销族的**按次档**。
	// 与母本 seedance2.5-特惠 **同货源同链路**（有赞 wan3.0-video-prime），
	// 只是计费口径从「按秒 ¥0.20/秒」改成「按次 ¥4.5/次、固定 30 秒、固定 720P」。
	//
	// ⚠️ 这是**按次价**（ModelPrice），不是按秒价 —— adaptor 的 EstimateBilling
	// 对它返回 nil（不产生 seconds 倍率），售价就是这一行本身。
	// 若这里误配成按秒单价，applyTaskOtherRatios 会把秒数乘进来 → 收 ¥135。
	//
	// 成本口径（上游 prime 720P ¥0.15/秒；按实际生成时长分档）：
	//	 2 秒  成本 ¥0.30 → 毛利约 93%
	//	10 秒  成本 ¥1.50 → 毛利约 67%
	//	30 秒  成本 ¥4.50 → 毛利 0%
	// 「固定 30 秒按次」本质是**按 30 秒封顶卖短片** —— 整体高毛利。
	// 30 秒那一档的零毛利由路由规则一兜住（30 秒改派豆包链路，成本 ≈ ¥0）。
	//
	// ⚠️ 锁死 720P 的原因：prime 的 1080P 成本是 720P 的 1.33 倍（¥0.20 vs ¥0.15），
	// 按次只有一档价，放开 1080P 就会在 1080P 上倒挂（成本 ¥6.00 > 售价 ¥4.50）。
	// 能力定义见 constant/seedance25_family.go。
	"seedance2.5-活动": 4.5 / USD2RMB, // 对外 ¥4.5/次（固定按次，不乘时长/分辨率倍率）
	// wan-3.0-pro（2026-11-18 上架，有赞 ch17）：上游 wan-3.0-pro 直连，
	// **按条**计费 720P ¥5.0/条、1080P ¥7.0/条（与时长无关）。
	// 这里配 720P 基准档；1080P 由 adaptor 的 wan30ProResolutionSizeRatio
	// 乘 7/5 得到（EstimateBilling 只返回 size 倍率、不带 seconds）。
	// 2026-11-18 老板调价：原 720P ¥4.5 / 1080P ¥5.5。
	"wan-3.0-pro": 5.0 / USD2RMB,
	// magi-2（2026-11-25 上架，有赞 ch17）：上游 magi-2 直连，**按条**计费，
	// 价格按分辨率分档：480p ¥3.5 / 720p ¥3.9 / 1080p ¥3.9（与时长无关）。
	// 定价口径 = 上游每档 + ¥1.0（上游 480p ⚡2.5 / 720p ⚡2.9 / 1080p ⚡2.9）。
	// 基准档取 **1080P**（上游缺省档、广场徽标显示的就是它）：
	// 480P 由 adaptor 的 magi2ResolutionSizeRatio 乘 3.5/3.9 打折拿到，
	// 720P/1080P 倍率 1.0。EstimateBilling 只返回 size 倍率、不带 seconds。
	"magi-2":             3.9 / USD2RMB,
	"seedance-2.0":       1.0 / USD2RMB,  // 漫屋 ArcReel Dola Seedance 2.0，按次计费 ¥1.0/次（5/10/15 秒同价，EstimateBilling 返回 nil）；2026-10-05 由 ¥1.5 下调
	"seedance-2.5":       0.8 / USD2RMB,  // 漫屋 ArcReel Dola Seedance 2.5，固定 30 秒/720p，按次 ¥0.8/次；2026-10-05 由 ¥1.0 下调
	"seedance-2-5":       3.5 / USD2RMB,  // 漫屋 ArcReel 豆包官网 Seedance 2.5（公开短名，上游真名 doubao-seedance-2-5-260628），按次 ¥3.5/次（任意秒数同价，EstimateBilling 返回 nil）；2026-10-12 由 db-seedance-2-5 改名并由 ¥2.0 上调；2026-11-01 由 ¥3.0 上调至 ¥5.0；2026-11-04 由 ¥5.0 下调至 ¥3.5
	"seedance-2-0":       0.13 / USD2RMB, // 漫屋 ArcReel 豆包官网 Seedance 2.0 **标准版**（上游真名 doubao-seedance-2-0-260128）：**按秒 + 分辨率分档** 480p ¥0.13/秒（基准）、720p ¥0.25/秒（720p 倍率 0.25/0.13 在 manwu adaptor 的 doubaoStandard720PRatio）；时长 4–15 秒、只收参考图（≤9）。2026-11-22 上架（原 ¥0.25/秒固定 720p），2026-12-22 用户口径改价并放开 480p；提交失败由 controller 兑底一次 seedance-2.0-m1（同价）
	"seedance-2-5-flash": 4.0 / USD2RMB,  // 漫屋 ArcReel 豆包官网 Seedance 2.5 Flash（上游真名 doubao-seedance-2-5-flash-260628）：**按条一口价 ¥4.0/条**（2026-11-23 用户口径，原按秒 ¥0.25/秒，4–30 秒、固定 720p）；EstimateBilling 必须返回 nil（不乘秒数/分辨率倍率），按次认定见 constant.TaskPerCallModels
	"seedance-2.0fast":   0.11 / USD2RMB, // 漫屋 ArcReel 豆包官网 Seedance 2.0 Fast（公开名，2026-12-22 由 seedance-2-0-fast 改名；上游真名 doubao-seedance-2-0-fast-260128），**按秒 + 分辨率分档**：480p ¥0.11/秒、720p ¥0.18/秒（720p 倍率 0.18/0.11 在 manwu adaptor 的 doubaoFast720PRatio）；时长 4–15 秒、只收参考图（≤9）。提交失败由 controller 兑底一次 seedance-2.0-fast-m1（同价）
	// 2026-12-19 豆包 2.0 Mini（上游真名 doubao-seedance-2-0-mini-260615）：按秒 ¥0.06/秒、
	// 4–15 秒、分辨率 480p/720p 可选。上游 token 单价 23（fast 37 / 标准 46）→ 约为 fast 的 62%，
	// 所以对外价在 fast 的 ¥0.10/秒 基础上按同比例落到 ¥0.06/秒。
	// ⚠️ 生产价以 DB 的 options.ModelPrice 为准，这一行只是「库里没有该键」时的兜底。
	"sd-seedance-2.0mini": 0.06 / USD2RMB,
	"gemini-web-video":    1.0 / USD2RMB, // 漫屋 ArcReel Gemini 官网 Veo，按次计费 ¥1.0/次（站点侧不乘时长）
	"Nano Banana Pro":     0.3 / USD2RMB, // 漫屋 ArcReel 远端图片，按张 ¥0.3/张；张数走 OtherRatios{"n":N} 倍率
	// 豆包系图片两个模型（2026-11-07 上架，用户口径「定价两毛一张」）：
	//   - Seedream 5.0 Flash：豆包官网「图像生成」入口的默认模型
	//   - Seedream 4.5：dola 官网 /chat/create-image 的默认模型
	// 两者都**按张** ¥0.2/张，张数走 OtherRatios{"n":N} 倍率（与 Nano Banana Pro 同机制）。
	//
	// ⚠️ 不要把 Nano Banana Pro 一并改成 0.2 —— 「两毛一张」针对的是这两个
	// **新增**模型，不是把整个图片品类降价（ArcReel 侧同理：
	// REMOTE_IMAGE_PRICE_CENTS_BY_MODEL 只给这两个模型 20 分）。
	"Seedream 5.0 Flash": 0.2 / USD2RMB, // 漫屋 ArcReel 豆包官网图片（上游 doubao-seedream-5-0-flash），按张 ¥0.2/张
	"Seedream 4.5":       0.2 / USD2RMB, // 漫屋 ArcReel dola 官网图片（上游 dola-seedream-4-5），按张 ¥0.2/张
	// TikTok Creative Studio 图片（2026-12-28 上架）：按张 ¥0.2/张，张数走 n 倍率；
	// 生产价以 DB 的 options.ModelPrice 为准，这一行只是兜底。
	"tk-seedream-4.5": 0.2 / USD2RMB,
	// gpt-image-2.5-官方（2026-11-07 上架）：官方渠道图片模型，走
	// POST /v1/images/generations，按张 ¥0.15/张，与尺寸无关。
	// 上游同 gpt-image-2（独立命名以区分二手渠道），计费走 ModelPrice
	// （quota_type=1 按次固定价），张数走 OtherRatios{"n":N} 倍率。
	// ⚠️ 不能不配价 —— 不配价时 ModelPriceHelperPerCall 的「查不到价」
	// 分支会静默免单（¥0），比报错更难发现。
	"gpt-image-2.5-官方": 0.15 / USD2RMB, // 官方渠道 GPT Image 2.5，按张 ¥0.15/张（2026-11-29 已下架，仅留历史价格）
	// GPT 官方图片 2.6 双变体（2026-11-29 定价）：按张固定价，与尺寸无关。
	//   gpt-image-2.6-flare     ¥0.1/张   （写实向）
	//   gpt-image-2.6-sunburst  ¥0.15/张  （插画向）
	// 官方图片线只留 2.6 这两个（用户 2026-11-29 决定），2.5 变体已下架。
	// ⚠️ 不能不配价 —— ModelPriceHelperPerCall 的「查不到价」分支会静默免单（¥0）。
	"gpt-image-2.6-flare":    0.1 / USD2RMB,
	"gpt-image-2.6-sunburst": 0.15 / USD2RMB,
	// h3-image（2026-11-13 上架）：GPU 服务器的 MiniMax H3-Image 图片生成，
	// 文生图 / 图生图**同一个模型**（网关按 payload 有无 image 参考图自动分派）。
	// 走 OpenAI 兼容**同步**端点 POST /v1/images/generations。
	// 上游兼容 id 仍是 qwen_image_21（网关 2026-11-12 起内部工作流换成
	// H3-Image、对外 id 不变，new-api/站端/客户零改动），由渠道
	// model_mapping 转发；**公开名不得出现 qwen**（用户 2026-11-13 明确）。
	//
	// 两档计费（2026-11-13 用户定稿）：基础价 ¥0.05/张；仅**显式**指定 4K
	// （size=4k 或 4096x4096）由 relay/h3_image_size_billing.go 加
	// OtherRatios{"size_4k":2} 变成 ¥0.10/张，其余尺寸一律基础价。
	// 张数由 OtherRatios{"n":N} 乘上去，两个倍率相乘：n=2 + 4K 扣 ¥0.20。
	// ⚠️ 不能不配价 —— 不配价时 ModelPriceHelperPerCall 的「查不到价」
	// 分支会静默免单（¥0），比报错更难发现。
	"h3-image": 0.05 / USD2RMB, // GPU H3-Image，基础 ¥0.05/张，显式 4K ¥0.10/张
	// qwen-image-2.1-omni（2026-12-24 上架）：GPU 服务器 Qwen-Image-2.1 Omni，
	// 同步 POST /v1/images/generations，按张 ¥0.20/张（n 张乘 n）。
	// 上游兼容 id qwen_image_21_omni 只存在于渠道 model_mapping。
	"qwen-image-2.1-omni":   seetaQwenOmniImagePrice,
	"jimeng-video-reverse":  1.0 / USD2RMB,   // 漫屋 ArcReel 即梦视频反解，按次 ¥1.0/次（占位价，待商务核定）
	"MiniMax-H3":            0.5 / USD2RMB,   // MiniMax 官方 v2 视频，**按秒**（基础档 768P ¥0.5/秒；2K 走 size 倍率 1.625）
	"MiniMax-H3-Max":        0.365 / USD2RMB, // MiniMax 官方 v2 高速档，**按秒**（基础档 480P ¥0.365/秒；768P 倍率 1.6）
	"MiniMax-H3-Context-IR": 1.0 / USD2RMB,   // MiniMax 官方 H3 上下文解析（只产提示词），按次 ¥1.0/次（占位价，待商务核定）
	"wan3.0-1080p-慢速":       2.0 / USD2RMB,   // 三元巡狩 wanwan 1080P（拼车），按次 ¥2.0/次（上游成本 ¥1/次）；拼车批次制，次日出片（EstimateBilling 返回 nil）
	// wan3.0-班车（2026-11-04 上架，原名「wan3.0-排队」）：视频生成车站排队通道的
	// 万相 wan3 全模态，攒批发车。480P/720P/1080P **上游同价**（每条固定扣 1 次），
	// 对外也按次单一价位 ¥3.5/次，不叠时长/分辨率倍率（EstimateBilling 返回 nil）。
	//
	// ⚠️ 上游成本 ¥1/次（充值 1 元 = 1 次），对外 ¥3.5/次 —— 毛利 ¥2.5/次。
	//    2026-11-14 老板调价（原 ¥1.5/次）；生产以 options 的 ModelPrice 为准。
	"wan3.0-班车":                         3.5 / USD2RMB,
	"autodl:minimax-h3-text-to-video":   autoDLVideoBasePrice,
	"autodl:minimax-h3-lightx2v-v5":     autoDLVideoBasePrice,
	"autodl:minimax-h3-lightx2v-v5-15s": autoDLVideoBasePrice,
	"autodl:minimax-h3-b99-12s":         autoDLVideoBasePrice,
	"autodl:minimax-h3-u24":             autoDLVideoBasePrice,
	"autodl:minimax-h3-u08":             autoDLVideoBasePrice,
	"autodl:minimax-h3-image-audio-10s": autoDLVideoBasePrice,
	"autodl:minimax-h3-image-audio-15s": autoDLVideoBasePrice,
	"autodl:minimax-h3-lipsync":         autoDLVideoBasePrice,
	// SeetaCloud（2026-11-06 接入）：自建 ComfyUI 实例的 H3 蒸馏工作流。
	// 2026-11-08：V2 退役下架，代码默认价里也不再留 minimax_h3_v2。
	//   minimax_h3_omni 480P ¥0.02/秒、768p ¥0.04/秒、1080p ¥0.08/秒（倍率 2.0 / 4.0）
	// 按秒计费，duration 1-15s。基准价与倍率必须成对改（倍率见 seeta/constants.go）。
	// ⚠️ omni 带参考视频时 seconds 还要并入参考视频总秒数（adaptor 探测后相加），
	// 所以这里的基准价是「每秒」单价，不是整单价；参考图/音频不额外计费。
	"minimax_h3_omni": seetaOmniBasePrice,
	// minimax_h3（2026-12-24 上架为 minimax_h3_prism，2026-12-27 改名）：
	// PRISM ref2va 全量 int8，能力同 Omni，按秒计费，480P ¥0.10/秒（基准）、
	// 768p（720P 档）¥0.15/秒（倍率 1.5），不开 1080p。
	// 基准价与倍率必须成对改（倍率见 seeta/constants.go）；上游工作流 ID 仍是
	// minimax_h3_prism（seeta.workflowPrism），改名只动对外名，不动工作流。
	"minimax_h3": seetaPrismBasePrice,
	// 旧名（退役别名，仍可路由）沿用 V2 口径：在途任务与历史账单仍需可解析，
	// 它们不在 ModelList 里，也不会上广场。
	"minimax_h3-文生":                 seetaVideoBasePrice,
	"minimax_h3-图生":                 seetaVideoBasePrice,
	"veo-3.0-generate-001":          0.4,
	"veo-3.0-fast-generate-001":     0.15,
	"veo-3.1-generate-preview":      0.4,
	"veo-3.1-fast-generate-preview": 0.15,
}

var defaultAudioRatio = map[string]float64{
	"gpt-4o-audio-preview":         16,
	"gpt-4o-mini-audio-preview":    66.67,
	"gpt-4o-realtime-preview":      8,
	"gpt-4o-mini-realtime-preview": 16.67,
	"gpt-4o-mini-tts":              25,
}

var defaultAudioCompletionRatio = map[string]float64{
	"gpt-4o-realtime":      2,
	"gpt-4o-mini-realtime": 2,
	"gpt-4o-mini-tts":      1,
	"tts-1":                0,
	"tts-1-hd":             0,
	"tts-1-1106":           0,
	"tts-1-hd-1106":        0,
}

var modelPriceMap = types.NewRWMap[string, float64]()
var modelRatioMap = types.NewRWMap[string, float64]()
var completionRatioMap = types.NewRWMap[string, float64]()

var defaultCompletionRatio = map[string]float64{
	// MiniMax-M2.7 / MiniMax-M3 输出价：官网 Standard 档 $1.20/1M → 本站 ×0.8
	// = $0.96/1M = ¥7.008/1M（正好是输入 ¥1.752 的 4.0 倍）。
	//
	// 换算（与 service/text_quota.go、前端 features/pricing/lib/price.ts 三方一致）：
	//   ¥ / 1M tokens = model_ratio × completion_ratio × 1e6 ÷ QuotaPerUnit × USDExchangeRate
	//                = model_ratio × completion_ratio × 14.6
	//
	// ⚠️ 2026-12-11 修正：此前 M2.7 输出 ¥0.0906、M3 输出 ¥0.9062，且两者的
	// model_ratio 少一位小数（0.015103，应为官网价口径的 0.12）→ 实际按官网价
	// 的 1/10 售卖。现统一为官网价×0.8，两者**同价**。
	// ⚠️ M3 与 M3.1-Flash 自 2026-12-11 起是两个上游模型：
	//   M3 → 历史上游 MiniMax-M3（官网 Standard $0.30/$1.20/缓存 $0.06）；
	//   M3.1-Flash → 上游真实模型（官网 ¥1.00/¥4.00/缓存 ¥0.10）。
	//   旧名 MiniMax-M3.1 映射到 Flash，必须同价。
	"MiniMax-M3":         4.0, // ¥7.008 / 1M tokens（官网 $1.20 × 0.8）
	"MiniMax-M3.1-Flash": 4.0, // ¥3.20 / 1M tokens（官网 ¥4.00 × 0.8）
	"MiniMax-M3.1":       4.0, // 旧名兼容，与 Flash 同价
	"gpt-4-gizmo-*":      2,
	"gpt-4o-gizmo-*":     3,
	"gpt-4-all":          2,
	"gpt-image-1":        8,
}

// InitRatioSettings initializes all model related settings maps
func InitRatioSettings() {
	modelPriceMap.AddAll(defaultModelPrice)
	modelRatioMap.AddAll(defaultModelRatio)
	completionRatioMap.AddAll(defaultCompletionRatio)
	cacheRatioMap.AddAll(defaultCacheRatio)
	createCacheRatioMap.AddAll(defaultCreateCacheRatio)
	imageRatioMap.AddAll(defaultImageRatio)
	audioRatioMap.AddAll(defaultAudioRatio)
	audioCompletionRatioMap.AddAll(defaultAudioCompletionRatio)
}

func GetModelPriceMap() map[string]float64 {
	return modelPriceMap.ReadAll()
}

func ModelPrice2JSONString() string {
	return modelPriceMap.MarshalJSONString()
}

func UpdateModelPriceByJSONString(jsonStr string) error {
	return types.LoadFromJsonStringWithCallback(modelPriceMap, jsonStr, InvalidateExposedDataCache)
}

// GetModelPrice 返回模型的价格，如果模型不存在则返回-1，false
func GetModelPrice(name string, printErr bool) (float64, bool) {
	name = FormatMatchingModelName(name)

	if price, ok := modelPriceMap.Get(name); ok {
		return price, true
	}

	if strings.HasSuffix(name, CompactModelSuffix) {
		price, ok := modelPriceMap.Get(CompactWildcardModelKey)
		if !ok {
			if printErr {
				common.SysError("model price not found: " + name)
			}
			return -1, false
		}
		return price, true
	}

	if printErr {
		common.SysError("model price not found: " + name)
	}
	return -1, false
}

func UpdateModelRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonStringWithCallback(modelRatioMap, jsonStr, InvalidateExposedDataCache)
}

// 处理带有思考预算的模型名称，方便统一定价
func handleThinkingBudgetModel(name, prefix, wildcard string) string {
	if strings.HasPrefix(name, prefix) && strings.Contains(name, "-thinking-") {
		return wildcard
	}
	return name
}

func GetModelRatio(name string) (float64, bool, string) {
	name = FormatMatchingModelName(name)

	ratio, ok := modelRatioMap.Get(name)
	if !ok {
		if strings.HasSuffix(name, CompactModelSuffix) {
			if wildcardRatio, ok := modelRatioMap.Get(CompactWildcardModelKey); ok {
				return wildcardRatio, true, name
			}
			//return 0, true, name
		}
		return 37.5, operation_setting.SelfUseModeEnabled, name
	}
	return ratio, true, name
}

func DefaultModelRatio2JSONString() string {
	jsonBytes, err := common.Marshal(defaultModelRatio)
	if err != nil {
		common.SysError("error marshalling model ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func GetDefaultModelRatioMap() map[string]float64 {
	return defaultModelRatio
}

func GetDefaultModelPriceMap() map[string]float64 {
	return defaultModelPrice
}

func CompletionRatio2JSONString() string {
	return completionRatioMap.MarshalJSONString()
}

func UpdateCompletionRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonStringWithCallback(completionRatioMap, jsonStr, InvalidateExposedDataCache)
}

func GetCompletionRatio(name string) float64 {
	name = FormatMatchingModelName(name)

	if strings.Contains(name, "/") {
		if ratio, ok := completionRatioMap.Get(name); ok {
			return ratio
		}
	}
	hardCodedRatio, contain := getHardcodedCompletionModelRatio(name)
	if contain {
		return hardCodedRatio
	}
	if ratio, ok := completionRatioMap.Get(name); ok {
		return ratio
	}
	return hardCodedRatio
}

type CompletionRatioInfo struct {
	Ratio  float64 `json:"ratio"`
	Locked bool    `json:"locked"`
}

func GetCompletionRatioInfo(name string) CompletionRatioInfo {
	name = FormatMatchingModelName(name)

	if strings.Contains(name, "/") {
		if ratio, ok := completionRatioMap.Get(name); ok {
			return CompletionRatioInfo{
				Ratio:  ratio,
				Locked: false,
			}
		}
	}

	hardCodedRatio, locked := getHardcodedCompletionModelRatio(name)
	if locked {
		return CompletionRatioInfo{
			Ratio:  hardCodedRatio,
			Locked: true,
		}
	}

	if ratio, ok := completionRatioMap.Get(name); ok {
		return CompletionRatioInfo{
			Ratio:  ratio,
			Locked: false,
		}
	}

	return CompletionRatioInfo{
		Ratio:  hardCodedRatio,
		Locked: false,
	}
}

func getHardcodedCompletionModelRatio(name string) (float64, bool) {

	isReservedModel := strings.HasSuffix(name, "-all") || strings.HasSuffix(name, "-gizmo-*")
	if isReservedModel {
		return 2, false
	}

	if strings.HasPrefix(name, "gpt-") {
		if strings.HasPrefix(name, "gpt-4o") {
			if name == "gpt-4o-2024-05-13" {
				return 3, true
			}
			if strings.HasPrefix(name, "gpt-4o-mini-tts") {
				return 20, false
			}
			return 4, false
		}
		// gpt-5 / gpt-6 匹配
		// gpt-5.x 官方 output/input 是 6~8 倍（gpt-5.6 系列为 8）；
		// gpt-6 家族（gpt-6、gpt-6-astra、gpt-6.1-sol、gpt-6.1-terra、gpt-6-luna）
		// 官网全部是 5 倍（$10/$50、$2/$10、$0.5/$2.5、$0.05/$0.25），不能沿用 8。
		if strings.HasPrefix(name, "gpt-6") {
			return 5, true
		}
		if strings.HasPrefix(name, "gpt-5") {
			if strings.HasPrefix(name, "gpt-5.5") {
				return 6, true
			}
			if strings.HasPrefix(name, "gpt-5.4") {
				if strings.HasPrefix(name, "gpt-5.4-nano") {
					return 6.25, true
				}
				return 6, true
			}
			return 8, true
		}
		// gpt-4.5-preview匹配
		if strings.HasPrefix(name, "gpt-4.5-preview") {
			return 2, true
		}
		if strings.HasPrefix(name, "gpt-4-turbo") || strings.HasSuffix(name, "gpt-4-1106") || strings.HasSuffix(name, "gpt-4-1105") {
			return 3, true
		}
		// 没有特殊标记的 gpt-4 模型默认倍率为 2
		return 2, false
	}
	if strings.HasPrefix(name, "o1") || strings.HasPrefix(name, "o3") {
		return 4, true
	}
	if name == "chatgpt-4o-latest" {
		return 3, true
	}

	if strings.Contains(name, "claude-3") {
		return 5, true
	} else if strings.Contains(name, "claude-sonnet-4") || strings.Contains(name, "claude-opus-4") || strings.Contains(name, "claude-haiku-4") {
		return 5, true
	}

	if strings.HasPrefix(name, "gpt-3.5") {
		if name == "gpt-3.5-turbo" || strings.HasSuffix(name, "0125") {
			// https://openai.com/blog/new-embedding-models-and-api-updates
			// Updated GPT-3.5 Turbo model and lower pricing
			return 3, true
		}
		if strings.HasSuffix(name, "1106") {
			return 2, true
		}
		return 4.0 / 3.0, true
	}
	if strings.HasPrefix(name, "mistral-") {
		return 3, true
	}
	if strings.HasPrefix(name, "gemini-") {
		if strings.HasPrefix(name, "gemini-1.5") {
			return 4, true
		} else if strings.HasPrefix(name, "gemini-2.0") {
			return 4, true
		} else if strings.HasPrefix(name, "gemini-2.5-pro") { // 移除preview来增加兼容性，这里假设正式版的倍率和preview一致
			return 8, false
		} else if strings.HasPrefix(name, "gemini-2.5-flash") { // 处理不同的flash模型倍率
			if strings.HasPrefix(name, "gemini-2.5-flash-preview") {
				if strings.HasSuffix(name, "-nothinking") {
					return 4, false
				}
				return 3.5 / 0.15, false
			}
			if strings.HasPrefix(name, "gemini-2.5-flash-lite") {
				return 4, false
			}
			return 2.5 / 0.3, false
		} else if strings.HasPrefix(name, "gemini-robotics-er-1.5") {
			return 2.5 / 0.3, false
		} else if strings.HasPrefix(name, "gemini-3-pro") {
			if strings.HasPrefix(name, "gemini-3-pro-image") {
				return 60, false
			}
			return 6, false
		}
		return 4, false
	}
	if strings.HasPrefix(name, "command") {
		switch name {
		case "command-r":
			return 3, true
		case "command-r-plus":
			return 5, true
		case "command-r-08-2024":
			return 4, true
		case "command-r-plus-08-2024":
			return 4, true
		default:
			return 4, false
		}
	}
	// hint 只给官方上4倍率，由于开源模型供应商自行定价，不对其进行补全倍率进行强制对齐
	if strings.HasPrefix(name, "ERNIE-Speed-") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Lite-") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Character") {
		return 2, true
	} else if strings.HasPrefix(name, "ERNIE-Functions") {
		return 2, true
	}
	switch name {
	case "llama2-70b-4096":
		return 0.8 / 0.64, true
	case "llama3-8b-8192":
		return 2, true
	case "llama3-70b-8192":
		return 0.79 / 0.59, true
	}
	return 1, false
}

func GetAudioRatio(name string) float64 {
	name = FormatMatchingModelName(name)
	if ratio, ok := audioRatioMap.Get(name); ok {
		return ratio
	}
	return 1
}

func GetAudioCompletionRatio(name string) float64 {
	name = FormatMatchingModelName(name)
	if ratio, ok := audioCompletionRatioMap.Get(name); ok {
		return ratio
	}
	return 1
}

func ContainsAudioRatio(name string) bool {
	name = FormatMatchingModelName(name)
	_, ok := audioRatioMap.Get(name)
	return ok
}

func ContainsAudioCompletionRatio(name string) bool {
	name = FormatMatchingModelName(name)
	_, ok := audioCompletionRatioMap.Get(name)
	return ok
}

func ModelRatio2JSONString() string {
	return modelRatioMap.MarshalJSONString()
}

var defaultImageRatio = map[string]float64{
	"gpt-image-1": 2,
}
var imageRatioMap = types.NewRWMap[string, float64]()
var audioRatioMap = types.NewRWMap[string, float64]()
var audioCompletionRatioMap = types.NewRWMap[string, float64]()

func ImageRatio2JSONString() string {
	return imageRatioMap.MarshalJSONString()
}

func UpdateImageRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonString(imageRatioMap, jsonStr)
}

func GetImageRatio(name string) (float64, bool) {
	ratio, ok := imageRatioMap.Get(name)
	if !ok {
		return 1, false // Default to 1 if not found
	}
	return ratio, true
}

func AudioRatio2JSONString() string {
	return audioRatioMap.MarshalJSONString()
}

func UpdateAudioRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonStringWithCallback(audioRatioMap, jsonStr, InvalidateExposedDataCache)
}

func AudioCompletionRatio2JSONString() string {
	return audioCompletionRatioMap.MarshalJSONString()
}

func UpdateAudioCompletionRatioByJSONString(jsonStr string) error {
	return types.LoadFromJsonStringWithCallback(audioCompletionRatioMap, jsonStr, InvalidateExposedDataCache)
}

func GetModelRatioCopy() map[string]float64 {
	return modelRatioMap.ReadAll()
}

func GetModelPriceCopy() map[string]float64 {
	return modelPriceMap.ReadAll()
}

func GetCompletionRatioCopy() map[string]float64 {
	return completionRatioMap.ReadAll()
}

func GetImageRatioCopy() map[string]float64 {
	return imageRatioMap.ReadAll()
}

func GetAudioRatioCopy() map[string]float64 {
	return audioRatioMap.ReadAll()
}

func GetAudioCompletionRatioCopy() map[string]float64 {
	return audioCompletionRatioMap.ReadAll()
}

// 转换模型名，减少渠道必须配置各种带参数模型
func FormatMatchingModelName(name string) string {

	if strings.HasPrefix(name, "gemini-2.5-flash-lite") {
		name = handleThinkingBudgetModel(name, "gemini-2.5-flash-lite", "gemini-2.5-flash-lite-thinking-*")
	} else if strings.HasPrefix(name, "gemini-2.5-flash") {
		name = handleThinkingBudgetModel(name, "gemini-2.5-flash", "gemini-2.5-flash-thinking-*")
	} else if strings.HasPrefix(name, "gemini-2.5-pro") {
		name = handleThinkingBudgetModel(name, "gemini-2.5-pro", "gemini-2.5-pro-thinking-*")
	}

	if strings.HasPrefix(name, "gpt-4-gizmo") {
		name = "gpt-4-gizmo-*"
	}
	if strings.HasPrefix(name, "gpt-4o-gizmo") {
		name = "gpt-4o-gizmo-*"
	}
	return name
}

// result: 倍率or价格， usePrice， exist
func GetModelRatioOrPrice(model string) (float64, bool, bool) { // price or ratio
	price, usePrice := GetModelPrice(model, false)
	if usePrice {
		return price, true, true
	}
	modelRatio, success, _ := GetModelRatio(model)
	if success {
		return modelRatio, false, true
	}
	return 37.5, false, false
}
