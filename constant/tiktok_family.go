package constant

import "strings"

// ════════════════════════════════════════════════════════════════════════════
// 视频模型三档（Seedance 2.0 Fast / 2.0 / 2.0 Mini）—— 能力定义的**唯一来源**
// ════════════════════════════════════════════════════════════════════════════
//
// ## 对外口径（用户 2026-11-22 定稿）
//
// 公开名用 **`sd-` 中性前缀**：模型 id 在 new-api 里对用户可见，前缀不能
// 透露渠道来源（`cp-` 是 CapCut、`el-` 是 ElevenLabs、`tk-` 是原站点）。
//
//	sd-seedance-2.0fast   ¥0.10/秒   （fast 档）
//	sd-seedance-2.0       ¥0.22/秒   （标准档）
//	sd-seedance-2.0mini   ¥0.06/秒   （豆包 2.0 Mini，2026-12-19 上架；能力口径见下方常量注释）
//
// fast / 标准两档（TikTok Symphony）：**固定 720p、固定 9:16** —— 不对用户
// 暴露分辨率与比例选择，参数由服务端定死，用户传了别的值也不会被采纳
// （宁可忽略，也不要静默降规格按高价卖）；参考图上限跟随官网 Video 档
// 口径（≤9 张，2026-11-22 真机取证）。
//
// Mini 档跑的是另一家（豆包官网）：4–15 秒、分辨率 480p/720p 可选、画幅
// 七档（含 auto）—— 同一份族表，但**能力口径不同**，别把 fast/标准 那套
// 固定档口径套到它身上。
//
// ## 为什么要有这个文件
//
// 判定点散落在多处（广场白名单 `model/pricing.go`、适配器 `adaptor.go` 的
// modelSpecs 与计价倍率、前端按秒/按次显示）。每加一档都要在每处各写一遍名字，
// 必然出现「加了模型但没上广场」「上广场了却显示成按次」这类静默不一致。
// 集中成一份定义，其余判定点只查它。
//
// ⚠️ 必须用**精确集合**，不能用前缀/`strings.Contains`：
//
//	`sd-seedance-2.0fast` 包含子串 `sd-seedance-2.0`，前缀匹配会把 fast 档
//	误判成标准档（价格差 2 倍多）。查表 = 精确匹配，天然免疫。
//
// ⚠️ 与 CapCut `cp-seedance-2.0fast`、ElevenLabs `el-seedance-2.0mini`、
//
//	豆包 `seedance-2-0-fast` **都不是别名**：不同官网、不同账号池、不同价，
//	归一表分开登记，路由不互相命中。
const (
	// Tiktok20FastModel 是 fast 档（速度优先、最便宜）。
	Tiktok20FastModel = "sd-seedance-2.0fast"

	// Tiktok20Model 是标准档（画质优先）。
	Tiktok20Model = "sd-seedance-2.0"

	// Tiktok20MiniModel 是 2.0 Mini（2026-12-19 上架，¥0.06/秒）。
	//
	// ⚠️ 本档跑的是**豆包官网**的 doubao-seedance-2-0-mini-260615（不是 TikTok
	// 官网），所以能力口径不同：分辨率 480p/720p 可选、画幅七档（含 auto）、
	// 时长 4–15 秒。公开名仍用 sd- 前缀（对客不暴露渠道），但**不要**用
	// “固定 720p 固定 9:16” 的 fast/标准档口径去校验它。
	Tiktok20MiniModel = "sd-seedance-2.0mini"
)

// TiktokFamily 是这一族的精确集合（定价、路由、前端判定都查它）。
var TiktokFamily = map[string]bool{
	Tiktok20FastModel: true,
	Tiktok20Model:     true,
	Tiktok20MiniModel: true,
}

// TiktokPerSecondModels 是按秒计费的子集。
//
// 本族**两档都按秒**，但保留独立表：将来若加入按时长档位（如只卖 5/10/12 秒的
// 整档价），这里可以只登记按秒的那几档，不必改动调用点。
var TiktokPerSecondModels = map[string]bool{
	Tiktok20FastModel: true,
	Tiktok20Model:     true,
	Tiktok20MiniModel: true,
}

// IsTiktokFamily 判断是否本族模型（精确匹配，忽略首尾空白）。
func IsTiktokFamily(model string) bool {
	return TiktokFamily[strings.TrimSpace(model)]
}

// IsTiktokPerSecond 判断是否本族按秒计费模型。
func IsTiktokPerSecond(model string) bool {
	return TiktokPerSecondModels[strings.TrimSpace(model)]
}
