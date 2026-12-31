package middleware

// 「Seedance 2.0 两档 豆包优先 / 关掉直走 m1」的最终出口开关（2026-12-22 用户口径）。
//
// 商品背景：`seedance-2.0fast` 与 `seedance-2-0`（2.0 标准版）都是**一个对客商品、
// 两条执行链路**，两条链路规格与价格一致（4–15 秒、480p/720p、按秒分档）：
//
//	seedance-2.0fast → 豆包官网 Fast（manwu ch20）→ 失败兜底 seedance-2.0-fast-m1
//	seedance-2-0     → 豆包官网标准版（manwu ch20）→ 失败兜底 seedance-2.0-m1
//
// 本中间件只在**对应开关关闭**时生效：把执行模型直接改成 m1，豆包一个请求都不发。
// 开关打开（默认）时什么都不做 —— 主链路就是豆包，失败兜底由
// controller/relay_task_fallback.go 在提交失败后做一次（那里要看到真实失败码）。
//
// 两档的开关**互相独立**：上下游成本不同（fast 0.07/0.14、标准 0.09/0.19），
// 停一条不该连坐另一条。
//
// ## 为什么必须排在所有规则之后、Distribute 之前
//
// 1. 前面的规则会**改派进**这两个模型（促销族短时长 → 豆包档）。
//    排最后才看得到"最终执行的是不是这个商品"，关掉豆包时这些单也一起改走 m1；
//    排前面的话它们会被后面的规则再改回豆包，开关形同虚设。
// 2. Distribute 按 body 里的 model 选渠道，必须早于它。
//
// ## 计费与展示
//
// 改写只带 RouteOriginModel（沿用 applyRewrittenBodyKeepingOrigin：前面规则已经
// 写过原点就不覆盖）—— 客户买哪个名字就按哪个名字的价收、账单与任务里的模型名
// 也不变。目标 m1 与源档**同价同档**，所以换货不影响金额。

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"

	"github.com/gin-gonic/gin"
)

// seedance20DoubaoGate 是「一个对客模型 → 一条豆包主链路 + 一条 m1 兜底链」的
// 出口开关定义。两档只差三件事（公开名 / 兜底名 / 读哪个开关）。
type seedance20DoubaoGate struct {
	Model    string
	Fallback string
	Enabled  func() bool
	// AudioOnlyM1 为 true 时：请求带参考音频即强制走 Fallback（只有 m1 支持音频参考）。
	AudioOnlyM1 bool
}

var seedance20DoubaoGates = []seedance20DoubaoGate{
	{
		Model:       seedanceroute_setting.Seedance20FastDoubaoModel,
		Fallback:    seedanceroute_setting.Seedance20FastM1FallbackModel,
		Enabled:     seedanceroute_setting.IsSeedance20FastDoubaoPreferred,
		AudioOnlyM1: true,
	},
	{
		Model:    seedanceroute_setting.Seedance20StdDoubaoModel,
		Fallback: seedanceroute_setting.Seedance20StdM1FallbackModel,
		Enabled:  seedanceroute_setting.IsSeedance20StdDoubaoPreferred,
	},
}

// Seedance20DoubaoRoute 是「豆包优先」两个开关的出口执行者。
func Seedance20DoubaoRoute() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
			c.Next()
			return
		}
		// /remix 的模型由原任务决定，改名会破坏 remix 语义。
		if strings.HasSuffix(c.Request.URL.Path, "/remix") {
			c.Next()
			return
		}
		body, ok := readJSONRequestBody(c)
		if !ok {
			c.Next()
			return
		}
		modelName, _ := body["model"].(string)
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			c.Next()
			return
		}
		for _, gate := range seedance20DoubaoGates {
			if modelName != gate.Model {
				continue
			}
			// 默认优先豆包：只有「带参考音频」时才强制改走 m1（豆包 Fast 不支持音频参考），
			// 其余请求主链路原样发出，兜底交给提交失败回路。
			if gate.Enabled() && !(gate.AudioOnlyM1 && requestHasReferenceAudio(body)) {
				c.Next()
				return
			}
			body["model"] = gate.Fallback
			if !applyRewrittenBodyKeepingOrigin(c, body, gate.Model) {
				c.Next()
				return
			}
			if !gate.Enabled() {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由：豆包优先开关已关闭，%s 直走 %s（计费仍按 %s）",
					gate.Model, gate.Fallback, gate.Model))
			} else {
				logger.LogInfo(c, fmt.Sprintf(
					"条件路由：请求带参考音频（仅 m1 支持），%s 改走 %s（计费仍按 %s）",
					gate.Model, gate.Fallback, gate.Model))
			}
			c.Next()
			return
		}
		c.Next()
	}
}

// requestHasReferenceAudio 判断请求是否带参考音频（含 media 与各类顶层/元数据别名）。
// 用于 seedance-2.0fast 的音频条件路由：豆包 Fast 只收参考图，带音频必须落 m1。
// 与上游参数契约对齐，宁可宽判（多走 m1、价格相同）也不要漏判（音频被丢或本地 400）。
func requestHasReferenceAudio(body map[string]interface{}) bool {
	if len(collectRouteReferenceAudios(body)) > 0 {
		return true
	}
	// collectRouteReferenceAudios 只认 type=reference_audio；manwu adaptor 还认 type=audio，
	// 以及上游统一参数里的 referenceAudios / reference_audio(s) 键。
	for _, media := range []interface{}{body["media"]} {
		if hasAudioTypedMedia(media) {
			return true
		}
	}
	if metadata, ok := body["metadata"].(map[string]interface{}); ok {
		if hasAudioTypedMedia(metadata["media"]) {
			return true
		}
		if input, ok := metadata["input"].(map[string]interface{}); ok && hasAudioTypedMedia(input["media"]) {
			return true
		}
		if hasAudioValue(metadata) {
			return true
		}
	}
	return hasAudioValue(body)
}

func hasAudioTypedMedia(value interface{}) bool {
	media, ok := value.([]interface{})
	if !ok {
		return false
	}
	for _, item := range media {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		mediaType, _ := entry["type"].(string)
		if strings.EqualFold(strings.TrimSpace(mediaType), "audio") && strings.TrimSpace(stringValue(entry["url"])) != "" {
			return true
		}
	}
	return false
}

func hasAudioValue(body map[string]interface{}) bool {
	for _, key := range []string{"reference_audio", "reference_audios", "referenceAudios", "referenceAudio"} {
		if len(stringListValue(body[key])) > 0 || strings.TrimSpace(stringValue(body[key])) != "" {
			return true
		}
	}
	return false
}

func stringValue(value interface{}) string {
	text, _ := value.(string)
	return text
}
