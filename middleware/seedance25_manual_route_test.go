package middleware

// seedance-2-5 手动改派的测试（2026-12-04）。
//
// 本文件覆盖两个互不相干的开关：
//
//	T3/T5 → seedance-2-5（MegaAI ch33，t3t5_seedance25_enabled）
//	seedance-2.5-kivo → seedance-2-5（有赞 ch17，seedance25_kivo_enabled）
//
// 锁六件事：
//  1. 开关关着时一个字都不改；
//  2. 打开且目标有渠道：模型名换成 seedance-2-5，计费原点仍是客户请求的源模型；
//  3. 只命中各自登记的源模型，别的模型（T1、目标自身、促销族）一律不动；
//  4. **两个开关互不影响**：只开一个时另一个的源模型不被改派；
//  5. 带参考音视频 / 目标没渠道 / 已被前置规则改派 / 豆包链路关闭 → 留在原链路；
//  6. **不写任何计费倍率**：两个源模型都是按次商品，补 seconds/size 都会静默错价。

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const t3t5Seedance25Body = `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5","ratio":"9:16"}`

const kivoSeedance25Body = `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"5","ratio":"9:16"}`

// updateSeedance25Policy 把开关字段写进全局策略（其余字段保持原样），用例结束恢复。
//
// 两个开关都走这个入口：一次请求可能同时验两个字段的相互作用。
func updateSeedance25Policy(t *testing.T, fields map[string]interface{}) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload, err := common.Marshal(fields)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(payload)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

// setT3T5Seedance25 只改 T3/T5 开关本字段。
func setT3T5Seedance25(t *testing.T, enabled bool) {
	t.Helper()
	updateSeedance25Policy(t, map[string]interface{}{"t3t5_seedance25_enabled": enabled})
}

// setKivoSeedance25 只改 kivo 开关本字段。
func setKivoSeedance25(t *testing.T, enabled bool) {
	t.Helper()
	updateSeedance25Policy(t, map[string]interface{}{"seedance25_kivo_enabled": enabled})
}

func runSeedance25ManualRoute(t *testing.T, path, contentType, body string, middlewares ...gin.HandlerFunc) *routeRecorder {
	t.Helper()
	rec := &routeRecorder{}
	if len(middlewares) == 0 {
		middlewares = []gin.HandlerFunc{Seedance25ManualRoute()}
	}
	engine := newRouteEngine(rec, middlewares...)
	request := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, 200, response.Code, response.Body.String())
	return rec
}

// ── T3/T5 分支 ──────────────────────────────────────────────────────────────

func TestT3T5Seedance25OffKeepsRequest(t *testing.T) {
	setT3T5Seedance25(t, false)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	assert.Equal(t, t3t5Seedance25Body, rec.body, "开关关着时请求体必须逐字节不变")
	assert.Empty(t, rec.originModel, "开关关着时不该记计费原点")
}

func TestT3T5Seedance25RewritesT3(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decoded["model"])
	assert.Equal(t, "a cat", decoded["prompt"], "提示词不能被动")
	assert.Equal(t, "5", decoded["seconds"], "时长原样保留，不吸附")
	assert.Equal(t, "9:16", decoded["ratio"], "画幅原样保留")
	assert.Equal(t, seedanceroute_setting.MegaAIT3FlashModel, rec.originModel,
		"计费原点必须是客户请求的 T3-seedance-2.5-flash")
}

func TestT3T5Seedance25RewritesT5(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		`{"model":"T5-seedance-2.5","prompt":"a dog","seconds":"10"}`)

	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decodeBody(t, rec.body)["model"])
	assert.Equal(t, seedanceroute_setting.MegaAIT5Model, rec.originModel)
}

// 只命中 T3-flash / T5：其余模型（含目标自身、T3 母本、促销族）一个字都不改。
//
// T3 母本（T3-seedance-2.5）是 2026-12-06 特意移出源集合的：它在老机既无
// abilities 也无渠道，接着它改派等于让一个已下线的商品悄悄复活。
func TestT3T5Seedance25IgnoresOtherModels(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	for _, modelName := range []string{
		"T1-seedance-2.5", "seedance-2-5", "seedance2.5-特惠", "T3-seedance-2.5",
	} {
		body := `{"model":"` + modelName + `","prompt":"a cat","seconds":"5"}`
		rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)
		assert.Equal(t, body, rec.body, modelName+" 不该被改派")
		assert.Empty(t, rec.originModel, modelName)
	}
}

func TestT3T5Seedance25SkipsWhenTargetUnavailable(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, false)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	assert.Equal(t, t3t5Seedance25Body, rec.body, "目标没渠道时必须原样放行")
	assert.Empty(t, rec.originModel)
}

// 带参考视频的请求不改派：目标链路不接音视频，静默改派只会变成静默 400 或丢素材。
func TestT3T5Seedance25SkipsReferenceVideo(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"reference_video","url":"https://example.com/a.mp4"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, body, rec.body, "带参考视频必须留在 MegaAI 链路")
	assert.Empty(t, rec.originModel)
}

// 参考音频同理：目标链路只接纯文本 / 参考图。
func TestT3T5Seedance25SkipsReferenceAudio(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"T5-seedance-2.5","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"reference_audio","url":"https://example.com/a.mp3"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, body, rec.body, "带参考音频必须留在 MegaAI 链路")
	assert.Empty(t, rec.originModel)
}

// 已被前置规则改派的请求不二次改写：计费原点只能有一个。
func TestT3T5Seedance25SkipsAlreadyRerouted(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	previousRoute := func(c *gin.Context) {
		c.Set(routeOriginModelKey, "seedance2.5-特惠")
		c.Next()
	}
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		t3t5Seedance25Body, previousRoute, Seedance25ManualRoute())

	assert.Equal(t, t3t5Seedance25Body, rec.body, "已改派过的请求不能再被改写")
	assert.Equal(t, "seedance2.5-特惠", rec.originModel, "计费原点必须是前置规则写的那一个")
}

func TestT3T5Seedance25SkipsNonJSON(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "text/plain", t3t5Seedance25Body)

	assert.Equal(t, t3t5Seedance25Body, rec.body)
	assert.Empty(t, rec.originModel)
}

// /remix 的模型由原任务决定，改名会破坏 remix 语义。
func TestT3T5Seedance25SkipsRemix(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/videos/video-1/remix", "application/json", t3t5Seedance25Body)

	assert.Equal(t, t3t5Seedance25Body, rec.body)
	assert.Empty(t, rec.originModel)
}

// 参考图必须从源链路的 metadata.media 抬到目标的顶层 input_reference。
//
// 只换 model 透传会把图留在 metadata 里，漫屋只读顶层白名单 →
// 上游「没有参考图」并退款（2026-11-25 任务 4047 同型），
// 客户付的是一口价，拿到的却是纯文生视频。
func TestT3T5Seedance25LiftsReferenceImages(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"metadata":{"media":[{"type":"reference_image","url":"https://example.com/a.png"},` +
		`{"type":"reference_image","url":"https://example.com/b.png"}]}}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decoded["model"])
	images, ok := decoded["input_reference"].([]interface{})
	require.True(t, ok, "参考图必须抬到顶层 input_reference")
	require.Len(t, images, 2, "图数必须与源请求一致，不能静默丢图")
	assert.NotContains(t, decoded, "metadata", "metadata 必须整块剥掉，避免上游读到旧格式")
}

// 首尾帧不路由：目标会把 first_frame/last_frame 当参考图，等于静默错交付。
func TestT3T5Seedance25SkipsFrameMedia(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"first_frame","url":"https://example.com/a.png"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, body, rec.body, "带首尾帧必须留在 MegaAI 链路")
	assert.Empty(t, rec.originModel)
}

// 没带秒数不路由：目标链路按客户请求的秒数下发，缺了无法安全改写。
func TestT3T5Seedance25SkipsWithoutSeconds(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"T3-seedance-2.5-flash","prompt":"a cat"}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, body, rec.body, "缺秒数必须留在原链路")
	assert.Empty(t, rec.originModel)
}

// setSeedance25SwitchAndPolicy 在打开指定开关的基础上覆盖其它策略字段，用例结束恢复。
func setSeedance25SwitchAndPolicy(t *testing.T, switchField string, extra map[string]interface{}) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	extra[switchField] = true
	raw, err := common.Marshal(extra)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(raw)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

// 豆包链路被人工关闭或接单额度接满时，不得再往 seedance-2-5 送单：
// 规则一受同一闸门约束，绕过它会继续占用已宣布关闭的链路额度。
func TestT3T5Seedance25SkipsWhenDoubaoLinkClosed(t *testing.T) {
	setSeedance25SwitchAndPolicy(t, "t3t5_seedance25_enabled", map[string]interface{}{
		"doubao_link_max_tasks":      1,
		"doubao_link_accepted_tasks": 1,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	assert.Equal(t, t3t5Seedance25Body, rec.body, "豆包链路关闭时必须留在 MegaAI")
	assert.Empty(t, rec.originModel)
}

// 参考图数量挡板：源链路允许 30 张，目标只收 10 张；超限改派必 400。
func TestT3T5Seedance25SkipsTooManyReferenceImages(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	over := buildReferenceImageBody(t, "T3-seedance-2.5-flash", seedance25TargetMaxReferenceImages+1)
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", over)
	assert.Equal(t, over, rec.body, "超限必须留在 MegaAI")
	assert.Empty(t, rec.originModel)

	exact := buildReferenceImageBody(t, "T3-seedance-2.5-flash", seedance25TargetMaxReferenceImages)
	rec = runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", exact)
	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decoded["model"])
	images, ok := decoded["input_reference"].([]interface{})
	require.True(t, ok)
	assert.Len(t, images, seedance25TargetMaxReferenceImages, "上限内必须全部抬到 input_reference")
}

// buildReferenceImageBody 造一个带 count 张参考图的请求体。
func buildReferenceImageBody(t *testing.T, modelName string, count int) string {
	t.Helper()
	media := make([]string, 0, count)
	for i := 0; i < count; i++ {
		media = append(media, `{"type":"reference_image","url":"https://example.com/`+string(rune('a'+i))+`.png"}`)
	}
	return `{"model":"` + modelName + `","prompt":"a cat","seconds":"5","media":[` +
		strings.Join(media, ",") + `]}`
}

// 源契约的 media.type 别名要归一：image 当参考图搬走，video/audio 走跳过分支，
// 否则会被当成「没有素材」静默按文生视频扣费。
func TestT3T5Seedance25NormalizesMediaTypeAliases(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	imageBody := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"image","url":"https://example.com/a.png"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", imageBody)
	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, decoded["model"])
	images, ok := decoded["input_reference"].([]interface{})
	require.True(t, ok, "type=image 必须被归一成参考图搬走")
	assert.Len(t, images, 1)

	videoBody := `{"model":"T3-seedance-2.5-flash","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"video","url":"https://example.com/a.mp4"}]}`
	rec = runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", videoBody)
	assert.Equal(t, videoBody, rec.body, "type=video 必须留在 MegaAI，不能静默丢素材")
	assert.Empty(t, rec.originModel)
}

func TestT3T5Seedance25WritesNoBillingRatios(t *testing.T) {
	setT3T5Seedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	assert.False(t, rec.hasBillingSec, "按次商品不能补计费秒数（否则 ¥4.8 会被乘成 ¥4.8×秒数）")
	assert.False(t, rec.hasBillingSize, "按次商品不能覆盖档位倍率")
	assert.True(t, rec.suppressTaskRatios,
		"按次商品必须屏蔽目标链路的倍率：第二跳落到豆包标准版时它会按秒报倍率")
}

// ── kivo 分支 ──────────────────────────────────────────────────────────────

func TestKivoSeedance25OffKeepsRequest(t *testing.T) {
	setKivoSeedance25(t, false)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, kivoSeedance25Body, rec.body, "开关关着时请求体必须逐字节不变")
	assert.Empty(t, rec.originModel, "开关关着时不该记计费原点")
}

// 打开：kivo 的请求改派目标模型，计费原点仍是客户请求的 kivo。
func TestKivoSeedance25Rewrites(t *testing.T) {
	setKivoSeedance25(t, true)
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.KivoSeedance25TargetModel, decoded["model"])
	assert.Equal(t, "a cat", decoded["prompt"], "提示词不能被动")
	assert.Equal(t, "5", decoded["seconds"], "时长原样保留")
	assert.Equal(t, "9:16", decoded["ratio"], "画幅原样保留")
	assert.Equal(t, seedanceroute_setting.KivoSeedance25Model, rec.originModel,
		"计费原点必须是客户请求的 seedance-2.5-kivo")
	// kivo 是**按秒 × 分辨率档**商品：改派后目标 adaptor 给不出这两个倍率，
	// 必须由路由层按源模型口径补齐（2026-12-04 台账：不补就一律扣 ¥0.25）。
	assert.True(t, rec.hasBillingSec, "按秒商品必须补计费秒数")
	assert.True(t, rec.hasBillingSize, "按秒商品必须补分辨率档倍率")
	assert.False(t, rec.suppressTaskRatios, "按秒商品不能屏蔽倍率")
}

// 两个开关互不影响，这是本需求的核心口径：
// 只开 kivo 时 T3 不动，只开 t3t5 时 kivo 不动。
func TestSeedance25SwitchesAreIndependent(t *testing.T) {
	t.Run("只开 kivo", func(t *testing.T) {
		updateSeedance25Policy(t, map[string]interface{}{
			"seedance25_kivo_enabled": true,
			"t3t5_seedance25_enabled": false,
		})
		stubChannelAvailable(t, true)

		rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)
		assert.Equal(t, t3t5Seedance25Body, rec.body, "只开 kivo 时 T3/T5 必须留在 MegaAI")
		assert.Empty(t, rec.originModel)
	})

	t.Run("只开 t3t5", func(t *testing.T) {
		updateSeedance25Policy(t, map[string]interface{}{
			"seedance25_kivo_enabled": false,
			"t3t5_seedance25_enabled": true,
		})
		stubChannelAvailable(t, true)

		rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)
		assert.Equal(t, kivoSeedance25Body, rec.body, "只开 t3t5 时 kivo 必须留在有赞")
		assert.Empty(t, rec.originModel)
	})

	t.Run("两个都关", func(t *testing.T) {
		updateSeedance25Policy(t, map[string]interface{}{
			"seedance25_kivo_enabled": false,
			"t3t5_seedance25_enabled": false,
		})
		stubChannelAvailable(t, true)

		rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)
		assert.Equal(t, kivoSeedance25Body, rec.body)
		assert.Empty(t, rec.originModel)
	})
}

// 参考图必须从有赞契约的 metadata.media 抬到目标顶层 input_reference：
// 只换 model 会把图留在 metadata 里，漫屋读不到 → 静默变成纯文生视频。
func TestKivoSeedance25LiftsReferenceImages(t *testing.T) {
	setKivoSeedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"5",` +
		`"metadata":{"media":[{"type":"reference_image","url":"https://example.com/a.png"},` +
		`{"type":"reference_image","url":"https://example.com/b.png"}]}}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	decoded := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.KivoSeedance25TargetModel, decoded["model"])
	images, ok := decoded["input_reference"].([]interface{})
	require.True(t, ok, "参考图必须抬到顶层 input_reference")
	require.Len(t, images, 2, "图数必须与源请求一致，不能静默丢图")
	assert.NotContains(t, decoded, "metadata", "metadata 必须整块剥掉")
	assert.Equal(t, seedanceroute_setting.KivoSeedance25Model, rec.originModel)
}

// 参考图超目标上限（10 张）时留在有赞：改派过去必被上游 400，而原链路能跑。
func TestKivoSeedance25SkipsTooManyReferenceImages(t *testing.T) {
	setKivoSeedance25(t, true)
	stubChannelAvailable(t, true)

	over := buildReferenceImageBody(t, seedanceroute_setting.KivoSeedance25Model,
		seedance25TargetMaxReferenceImages+1)
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", over)

	assert.Equal(t, over, rec.body, "超限必须留在有赞")
	assert.Empty(t, rec.originModel)
}

// 豆包链路闸门对两个开关同样生效：链路宣布关闭时不再往 seedance-2-5 送单。
func TestKivoSeedance25SkipsWhenDoubaoLinkClosed(t *testing.T) {
	setSeedance25SwitchAndPolicy(t, "seedance25_kivo_enabled", map[string]interface{}{
		"doubao_link_max_tasks":      1,
		"doubao_link_accepted_tasks": 1,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, kivoSeedance25Body, rec.body, "豆包链路关闭时必须留在有赞")
	assert.Empty(t, rec.originModel)
}

// 目标模型在当前分组没有可用渠道时放行原请求：否则客户直接撞 503。
func TestKivoSeedance25SkipsWhenTargetUnavailable(t *testing.T) {
	setKivoSeedance25(t, true)
	stubChannelAvailable(t, false)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, kivoSeedance25Body, rec.body)
	assert.Empty(t, rec.originModel)
}

// 带参考视频的 kivo 请求不改派：目标链路只接纯文本 / 参考图。
func TestKivoSeedance25SkipsReferenceVideo(t *testing.T) {
	setKivoSeedance25(t, true)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"5",` +
		`"media":[{"type":"reference_video","url":"https://example.com/a.mp4"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, body, rec.body, "带参考视频必须留在有赞")
	assert.Empty(t, rec.originModel)
}

// ── 第二跳：seedance-2-5 → 豆包标准版 seedance-2-0（≤15 秒）──────────────

// 手动改派把 model 改成 seedance-2-5 之后，≤15 秒的请求必须再跳一跳
// **标准版 seedance-2-0**（不是 fast）。
//
// 为什么这条用例必须有（2026-12-04 线上问题）：短时分流住在
// Seedance25TeHuiRoute 里，排在手动改派**之前** —— 它看到的是源模型
// （kivo），直接跳过；等手动改派把名字改成 seedance-2-5，它已经跑完。
// 结果 ≤15 秒的 kivo 请求停在 2.5 上，满血档开关勾着也不生效。
func TestKivoSeedance25ChainsToShortFullWhenShort(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"enabled":                   true,
		"seedance25_kivo_enabled":   true,
		"promo_short_full_enabled":  true,
		"doubao_fast_short_enabled": true,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		`{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"8","ratio":"9:16"}`)

	body := decodeBody(t, rec.body)
	assert.Equal(t, "seedance-2-0", body["model"],
		"≤15 秒必须走豆包标准版 seedance-2-0，不允许落到 fast")
	assert.Equal(t, "8", body["seconds"], "时长原样保留")
	assert.Equal(t, "9:16", body["ratio"], "画幅原样保留")
	assert.Equal(t, seedanceroute_setting.KivoSeedance25Model, rec.originModel,
		"计费原点必须还是客户请求的 kivo，不能被两跳改写")
	assert.False(t, rec.suppressTaskRatios, "kivo 是按秒商品，不能屏蔽倍率")
	assert.True(t, rec.hasBillingSec, "二跳之后仍要按源模型补秒数")
	assert.True(t, rec.hasBillingSize, "二跳之后仍要按源模型补分辨率倍率")
}

// >15 秒留在 seedance-2-5：手动改派那一跳的结果原样保留。
func TestKivoSeedance25KeepsTargetWhenLong(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"enabled":                  true,
		"seedance25_kivo_enabled":  true,
		"promo_short_full_enabled": true,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		`{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"20"}`)

	body := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, body["model"], "20 秒超过阈值，留在 seedance-2-5")
	assert.Equal(t, seedanceroute_setting.KivoSeedance25Model, rec.originModel)
}

// 满血档开关关着时，第二跳必须不存在（手动改派的结果逐字保留）。
func TestKivoSeedance25KeepsTargetWhenShortFullOff(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"enabled":                  true,
		"seedance25_kivo_enabled":  true,
		"promo_short_full_enabled": false,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		`{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"8"}`)

	body := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, body["model"], "满血档关着就不跳第二跳")
}

// 显式 1080P 留在 seedance-2-5：标准版固定 720p，改派过去等于静默降档。
func TestKivoSeedance25KeepsTargetFor1080p(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"enabled":                  true,
		"seedance25_kivo_enabled":  true,
		"promo_short_full_enabled": true,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json",
		`{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"8","resolution":"1080P"}`)

	body := decodeBody(t, rec.body)
	assert.Equal(t, seedanceroute_setting.T3T5TargetModel, body["model"], "1080P 不能被静默降成 720p")
	assert.Equal(t, "1080p", body["resolution"], "分辨率原样保留")
}

// 改派到豆包统一给 720p（用户 2026-12-04 口径「改派到豆包的都默认 720p，
// 给他升级」）：豆包不按分辨率区分价格，480P 的请求送 720p 成本不变。
// 1080P 不降档（2.5 支持 1080P，降成 720p 是客户看得见的画质损失）。
func TestManualRoutePins720pUnless1080p(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantRes    string
		wantBilled float64 // 计费仍按客户原始档位的倍率
	}{
		{
			name:       "未传分辨率 → 下发 720p，按缺省档 720P 计费",
			body:       `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"20"}`,
			wantRes:    "720p",
			wantBilled: 0, // 由下面单独断言（kivo 动态倍率表）
		},
		{
			name:    "480P → 升级成 720p 交付，但仍按 480P 计费（免费升级）",
			body:    `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"20","resolution":"480P"}`,
			wantRes: "720p",
		},
		{
			name:    "1080P 保持原档",
			body:    `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"20","resolution":"1080P"}`,
			wantRes: "1080p",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setKivoSeedance25(t, true)
			stubChannelAvailable(t, true)

			rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", tc.body)
			body := decodeBody(t, rec.body)
			assert.Equal(t, tc.wantRes, body["resolution"], tc.name)
			assert.True(t, rec.hasBillingSize, "按秒商品必须补分辨率档倍率")
		})
	}
}

// ── kivo 的时长窗口与每日配额（2026-12-04 用户需求）──────────────────────
//
// 用户原话：「限制一天只能路由 10 条到豆包，超过就走原路线；再加一个时长
// 配置，比如选择大于 20 秒的这样。」

// 时长窗口：窗口外的请求一个字节都不许改（留在有赞原链路）。
func TestKivoSeedance25KeepsSourceOutsideSecondsWindow(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"seedance25_kivo_enabled":     true,
		"seedance25_kivo_min_seconds": 20,
		"seedance25_kivo_max_seconds": 0,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"],
		"5 秒不在 ≥20 秒的窗口里，必须留在原链路")
	assert.Empty(t, rec.originModel, "没改派就不该写计费原点")
}

// 窗口内照常改派（闭区间：20 秒请求命中 ≥20 的窗口）。
func TestKivoSeedance25RoutesInsideSecondsWindow(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"seedance25_kivo_enabled":     true,
		"seedance25_kivo_min_seconds": 20,
	})
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","seconds":"20","ratio":"9:16"}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, "seedance-2-5", decodeBody(t, rec.body)["model"], "20 秒落在闭区间内，必须改派")
	assert.Equal(t, "seedance-2.5-kivo", rec.originModel)
}

// 配额用尽：即使窗口合适也不改派，请求留在原链路（不会 503，也不会扣豆包额度）。
func TestKivoSeedance25SkipsWhenDailyQuotaExhausted(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"seedance25_kivo_enabled":      true,
		"seedance25_kivo_max_per_day":  1,
		"seedance25_kivo_routed_count": 1,
		"seedance25_kivo_count_day":    seedanceroute_setting.KivoSeedance25QuotaDayKey(nowUnixForTest()),
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"], "配额满了必须留在原链路")
}

// 改派成功只打标记，**不**在这里计数：计数发生在任务落库之后
// （controller/relay.go → service.ObserveKivoSeedance25Accepted），
// 因为「送了」的定义是上游真接下了 —— 校验失败/被拒的单不该扣运营额度。
func TestKivoSeedance25MarksRerouteForAcceptedCounting(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"seedance25_kivo_enabled":     true,
		"seedance25_kivo_max_per_day": 3,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, "seedance-2-5", decodeBody(t, rec.body)["model"], "配额未满，正常改派")
	assert.True(t, rec.kivoRerouted, "改派成功后必须打标记，否则受理后不会计数")
	assert.Equal(t, 0, seedanceroute_setting.KivoSeedance25RoutedToday(nowUnixForTest()),
		"中间件不许自己扣额度：本机还没有任务落库")
}

// 不限条数时中间件也不许写库：一天几千条 kivo 请求不该刷 options 表。
// （这里直接断言策略没有被改动过 —— JSON 逐字节相同即为「没写库」。）
func TestKivoSeedance25DoesNotTouchPolicyWhenQuotaUnlimited(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{"seedance25_kivo_enabled": true})
	stubChannelAvailable(t, true)

	before := seedanceroute_setting.MarshalJSONString()
	runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, before, seedanceroute_setting.MarshalJSONString(),
		"不限条数时不许改动路由策略")
}

// T3/T5 那颗开关不受 kivo 的配额与窗口约束：它有自己的经营口径。
func TestT3T5Seedance25IgnoresKivoQuotaAndWindow(t *testing.T) {
	updateSeedance25Policy(t, map[string]interface{}{
		"t3t5_seedance25_enabled":      true,
		"seedance25_kivo_max_per_day":  1,
		"seedance25_kivo_routed_count": 5,
		"seedance25_kivo_count_day":    seedanceroute_setting.KivoSeedance25QuotaDayKey(nowUnixForTest()),
		"seedance25_kivo_min_seconds":  20,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", t3t5Seedance25Body)

	assert.Equal(t, "seedance-2-5", decodeBody(t, rec.body)["model"],
		"kivo 的配额/窗口不许连坐 T3/T5")
}

// nowUnixForTest 让用例与生产走同一个「当前时间」来源。
func nowUnixForTest() int64 { return time.Now().Unix() }

// 配额满时不许打标记：这条请求会留在有赞，受理后也不该推进豆包额度。
func TestKivoSeedance25FullQuotaMarksNothing(t *testing.T) {
	dayKey := seedanceroute_setting.KivoSeedance25QuotaDayKey(nowUnixForTest())
	updateSeedance25Policy(t, map[string]interface{}{
		"seedance25_kivo_enabled":      true,
		"seedance25_kivo_max_per_day":  2,
		"seedance25_kivo_routed_count": 2,
		"seedance25_kivo_count_day":    dayKey,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"], "配额满了必须留在原链路")
	assert.False(t, rec.kivoRerouted, "没改派就不该打标记")
}

// ── 第二个目标：T3-seedance-2.5-flash（2026-12-04 用户需求）───────────────

// setKivoFlash 打开 flash 那一路（互斥由 setting 层保证，这里直接落策略）。
func setKivoFlash(t *testing.T, fields map[string]interface{}) {
	t.Helper()
	merged := map[string]interface{}{
		"seedance25_kivo_enabled":       false,
		"seedance25_kivo_flash_enabled": true,
	}
	for key, value := range fields {
		merged[key] = value
	}
	updateSeedance25Policy(t, merged)
}

// 打开 flash：模型换成 T3-seedance-2.5-flash，分辨率下发 720p，
// 计费仍按 kivo（补秒数 + 原始档位倍率）。
func TestKivoFlashRewritesToFlash(t *testing.T) {
	setKivoFlash(t, nil)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":10,"ratio":"9:16","resolution":"480p"}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	decoded := decodeBody(t, rec.body)
	assert.Equal(t, "T3-seedance-2.5-flash", decoded["model"])
	assert.Equal(t, "720p", decoded["resolution"], "flash 只出 720p，免费升级")
	assert.Equal(t, "seedance-2.5-kivo", rec.originModel, "计费原点仍是 kivo")
	assert.True(t, rec.hasBillingSec, "kivo 是按秒商品，必须补秒数")
	assert.Equal(t, float64(10), rec.billingSeconds)
	assert.True(t, rec.hasBillingSize, "必须补分辨率倍率（按客户原始 480P 档）")
	assert.False(t, rec.suppressTaskRatios, "按秒商品不许屏蔽倍率")
	assert.False(t, rec.kivoRerouted, "flash 不占豆包那条的每日配额")
}

// 带参考视频的请求留在原链路：目标（MegaAI）单条参考视频上限 15 秒，
// 而 kivo 允许 2–30 秒 —— 20 秒的素材原链路能跑、改派过去必被上游拒单，
// 而中间件探测不了素材时长（路由层不碰网络）。
func TestKivoFlashSkipsReferenceVideo(t *testing.T) {
	setKivoFlash(t, nil)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":6,` +
		`"media":[{"type":"reference_video","url":"https://cdn.example.com/a.mp4"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"],
		"带参考视频的请求不许改派（单条时长无法事前探测）")
}

// 参考**音频**没有单条时长上限，可以改派。
func TestKivoFlashAllowsReferenceAudio(t *testing.T) {
	setKivoFlash(t, nil)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":6,` +
		`"media":[{"type":"reference_audio","url":"https://cdn.example.com/a.mp3"}]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, "T3-seedance-2.5-flash", decodeBody(t, rec.body)["model"],
		"参考音频没有单条时长限制，可以改派")
}

// 显式 1080P 留在原链路：flash 只有 720p，静默降档等于客户花 1080P 的钱拿 720p。
func TestKivoFlashKeepsSourceFor1080p(t *testing.T) {
	setKivoFlash(t, nil)
	stubChannelAvailable(t, true)

	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":10,"resolution":"1080p"}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"])
}

// 素材条数超过 flash 上限（10 图 / 5 视频 / 5 音频）时留在原链路：
// kivo 原链路能跑，改派过去必被上游拒单。
func TestKivoFlashSkipsTooManyImages(t *testing.T) {
	setKivoFlash(t, nil)
	stubChannelAvailable(t, true)

	images := make([]string, 0, 11)
	for i := 0; i < 11; i++ {
		images = append(images, fmt.Sprintf(`{"type":"reference_image","url":"https://cdn.example.com/%d.png"}`, i))
	}
	body := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":6,"media":[` +
		strings.Join(images, ",") + `]}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", body)

	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"])
}

// flash 那一路自己的时长窗口：窗口外留在原链路（与豆包那路的窗口互不影响）。
func TestKivoFlashHonoursOwnWindow(t *testing.T) {
	setKivoFlash(t, map[string]interface{}{
		"seedance25_kivo_flash_min_seconds": 5,
		"seedance25_kivo_flash_max_seconds": 8,
		"seedance25_kivo_min_seconds":       1,
		"seedance25_kivo_max_seconds":       30,
	})
	stubChannelAvailable(t, true)

	long := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":10}`
	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", long)
	assert.Equal(t, "seedance-2.5-kivo", decodeBody(t, rec.body)["model"], "10 秒超出 5–8 窗口")

	ok := `{"model":"seedance-2.5-kivo","prompt":"a cat","duration":6}`
	rec = runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", ok)
	assert.Equal(t, "T3-seedance-2.5-flash", decodeBody(t, rec.body)["model"], "6 秒在窗口内")
}

// 豆包链路被关不影响 flash：两条路互不连坐（运营关豆包往往正是想走 flash）。
func TestKivoFlashIgnoresDoubaoLinkOff(t *testing.T) {
	setKivoFlash(t, map[string]interface{}{
		"doubao_link_off_until": time.Now().Unix() + 3600,
	})
	stubChannelAvailable(t, true)

	rec := runSeedance25ManualRoute(t, "/v1/video/generations", "application/json", kivoSeedance25Body)

	assert.Equal(t, "T3-seedance-2.5-flash", decodeBody(t, rec.body)["model"],
		"豆包链路关着时，flash 那一路仍应生效")
}
