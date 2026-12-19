package constant

import "strings"

// ════════════════════════════════════════════════════════════════════════════
// Oraku（oraku.com）视频模型族 —— 已上架展示，**调用返回「敬请期待」**
// ════════════════════════════════════════════════════════════════════════════
//
// 与 Nim 同一口径（2026-12-09 用户决定，2026-12-13 沿用）：
//
//	· 名字进模型广场（model.isAllowedPricingModel 查本族）；
//	· manwu adaptor 在**入口校验**阶段拒绝，不转发到 ArcReel/Worker，
//	  不产生预扣、不产生真实生成；
//	· 定价确认后删掉「敬请期待」分支再接正式计价。
//
// 为什么要上架先不卖：Oraku 官方目录（2026-12-13 只读取证）里，除 H3 Max 外的
// 档位都标了 `Plan`（需订阅），官方 credits/秒 也已拿到；但**提交回执 / 任务 ID /
// 产物归属**尚未真机标定（测试账号 0 credits，任何提交都会被拒）。在拿到真机
// 证据前售卖 = 收钱却交不出片，所以定位为「展示 + 敬请期待」。
//
// 名单与 Worker 侧 src/platforms/oraku/params.ts 的 `ORAKU_PUBLIC_TO_KEY` 一一对应，
// 两端各自维护；对不上的一律当未登记模型。
const (
	OrakuFamilyName = "oraku"
)

// OrakuFamily 是本族的精确集合（模型广场与入口拒绝共用）。
var OrakuFamily = map[string]bool{
	"oraku-h3-max":         true,
	"oraku-seedance-2.5":   true,
	"oraku-wan3-prime":     true,
	"oraku-kling-4.0":      true,
	"oraku-omni-flash-1.2": true,
	"oraku-swap":           true,
	"oraku-restyle":        true,
}

// IsOrakuFamily 判断是否本族模型（精确匹配，忽略首尾空白）。
func IsOrakuFamily(model string) bool {
	return OrakuFamily[strings.TrimSpace(model)]
}

// OrakuComingSoonMessage 是对外统一文案（不暴露平台内部状态）。
const OrakuComingSoonMessage = "该模型敬请期待"
