package constant

import "strings"

// ════════════════════════════════════════════════════════════════════════════
// Nim（nim.video）视频模型族 —— 已上架展示，**调用返回「敬请期待」**
// ════════════════════════════════════════════════════════════════════════════
//
// 用户口径（2026-12-09）：先上架，用户调用时显示「敬请期待」。因此：
//   - 名字进模型广场（model.isAllowedPricingModel 查本族）；
//   - manwu adaptor 在**入口校验**阶段就拒绝，绝不转发到 ArcReel/Worker，
//     也就不会产生任何预扣或真实生成。
//
// 定价确认后再删掉「敬请期待」分支并接入正式计价；在那之前不得把占位价
// 当成可售价格。名单与 Worker 侧 src/platforms/nim/catalog.ts 对应，
// 两端各自维护、以官网实时目录为最终真值。
const (
	NimFamilyName = "nim"
)

// NimFamily 是本族的精确集合（模型广场与入口拒绝共用）。
var NimFamily = map[string]bool{
	"nim-seedance-2.0-fast":        true,
	"nim-seedance-2.0-mini":        true,
	"nim-seedance-2.0":             true,
	"nim-seedance-2.5":             true,
	"nim-seedance-2.5-flash":       true,
	"nim-minimax-h3-max":           true,
	"nim-minimax-h3":               true,
	"nim-minimax-h3-quality":       true,
	"nim-wan-3.0-prime":            true,
	"nim-wan-3.0":                  true,
	"nim-happywan-prime":           true,
	"nim-happywan":                 true,
	"nim-veo-3.1-lite":             true,
	"nim-veo-3.1-fast":             true,
	"nim-veo-3.1":                  true,
	"nim-kling-2.5":                true,
	"nim-kling-2.6":                true,
	"nim-kling-3.0-pro":            true,
	"nim-kling-3.0-standard":       true,
	"nim-kling-3.0-turbo-pro":      true,
	"nim-kling-3.0-turbo-standard": true,
	"nim-kling-o1-keyframes":       true,
	"nim-kling-4.0":                true,
	"nim-kling-4.0-flash":          true,
	"nim-gemini-omni-1.2":          true,
	"nim-grok-1":                   true,
	"nim-grok-1.5-lite":            true,
	"nim-flux-3":                   true,
	"nim-happyhorse-1.1":           true,
	"nim-ltx-2.3-fast":             true,
	"nim-ltx-2.3":                  true,
	"nim-ltx-2.5-pro":              true,
	"nim-ltx-2.5-fast":             true,
	"nim-hailuo-2.3-fast-standard": true,
	"nim-hailuo-2.3-pro":           true,
	"nim-hailuo-2.3-standard":      true,
	"nim-runway":                   true,
}

// IsNimFamily 判断是否本族模型（精确匹配，忽略首尾空白）。
func IsNimFamily(model string) bool {
	return NimFamily[strings.TrimSpace(model)]
}

// NimComingSoonMessage 是对外统一文案（不暴露平台内部状态）。
const NimComingSoonMessage = "该模型敬请期待"
