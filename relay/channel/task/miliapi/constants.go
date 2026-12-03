package miliapi

// 米粒 API（miliapi.com）渠道常量与能力表。
//
// 契约来源：上游公开文档 miliapi.com/docs「模型接入文档 · 视频」（2026-12-03 实读）：
//
//	POST {base}/v1/videos           提交（body: model / prompt / seconds / resolution / ratio / files[]）
//	GET  {base}/v1/videos/{id}      轮询（status: queued / in_progress / completed / failed）
//	GET  {base}/v1/videos/{id}/content  取片（302 到 HTTPS 签名地址，跨 host 不转发密钥）
//
// 与 OpenAI 视频协议的差别（照抄会丢参数，别想当然）：
//   - 参考素材走 `files[]`（每项 {url|data, name?, seconds?}），**不是** images/videos/audios 三段；
//   - `name` 的后缀决定素材类型，URL 没后缀又没给 name 时上游直接拒单；
//   - 提交必须带 `Idempotency-Key`（同键重试不重复建单/计费）；
//   - `ratio` 支持 21:9 与 auto（省略 = auto）；
//   - 音视频每段 2–30 秒，且**所有音视频合计 ≤30 秒**，需要在本地探测后填 files[].seconds。
const (
	ChannelName = "米粒 API"

	// MiliSeedance25 ak-seedance2.5：上游目录 720p 一口价 ¥3/条。
	// 对外名与上游名一致（用户 2026-12-03 口径「这个模型」），不做别名。
	MiliSeedance25 = "ak-seedance2.5"
)

// ModelList 是 GetModelList 的返回值（渠道编辑页「获取模型列表」）。
var ModelList = []string{
	MiliSeedance25,
}

// capabilities 按精确模型名索引。
//
// ⚠️ 必须精确命中：站内 seedance 系模型名极多（seedance-2.5 / el-seedance-2.5 /
// T5-seedance-2.5 / seedance-2.5-kivo …），前缀匹配会把别家渠道的能力表套到这个
// 渠道上 —— 结果就是本地放行了上游并不支持的参数，建单后失败退款。
var capabilities = map[string]capability{
	MiliSeedance25: {
		Resolutions: []string{"720p"},
		// 纯文字或 ≤9 张图：4–30 整秒；>9 张图或含任意音视频：5–30 整秒。
		MinSecondsText:  4,
		MinSecondsMedia: 5,
		MaxSeconds:      30,
		ImageThreshold:  9,
		MaxImages:       30,
		MaxVideos:       10,
		MaxAudios:       10,
		MaxFiles:        30,
		MinMediaSeconds: 2,
		MaxMediaSeconds: 30,
		// 所有音视频时长**合计**上限（上游硬约束）。
		MaxMediaTotalSeconds: 30,
		MaxPromptChars:       45000,
	},
}

// capability 描述一个上游模型的参数边界。
type capability struct {
	Resolutions          []string
	MinSecondsText       int
	MinSecondsMedia      int
	MaxSeconds           int
	ImageThreshold       int
	MaxImages            int
	MaxVideos            int
	MaxAudios            int
	MaxFiles             int
	MinMediaSeconds      int
	MaxMediaSeconds      int
	MaxMediaTotalSeconds int
	MaxPromptChars       int
}

func capabilityFor(model string) (capability, bool) {
	caps, ok := capabilities[model]
	return caps, ok
}

// ratios 是本渠道支持的画幅档位（含 auto）。
//
// 上游原文：「ratio 支持 16:9、9:16、1:1、4:3、3:4、21:9 和 auto，省略时自动选择。」
// auto 在这里是**合法取值**而不是「没传」，所以 AllowEmptyRatio 与 auto 都要放行。
var ratios = map[string]bool{
	"16:9": true,
	"9:16": true,
	"1:1":  true,
	"4:3":  true,
	"3:4":  true,
	"21:9": true,
	"auto": true,
}

// 素材后缀白名单：上游按 name 后缀（或 URL 路径后缀）识别素材类型，
// 后缀不符**不会自动转换格式**，只会失败。
//
// ⚠️ 只放「上游文档点名支持」的格式：图片 PNG/JPEG、视频 MP4、音频 MP3/WAV。
// 常见但文档未列的 .webp / .mov 一律本地拒 —— 未知规格默认明确失败，
// 不赌「上游可能会认」：赌错就是建单扣费后再失败退款。
var (
	imageSuffixes = map[string]string{".png": ".png", ".jpg": ".jpg", ".jpeg": ".jpeg"}
	videoSuffixes = map[string]string{".mp4": ".mp4"}
	audioSuffixes = map[string]string{".mp3": ".mp3", ".wav": ".wav"}
)
