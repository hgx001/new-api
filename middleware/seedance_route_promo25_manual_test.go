package middleware

// seedance2.5-特惠 手动优先路由回归（2026-12-25）。
//
// 锁七件事：
//  1. 开关默认关闭时与改造前逐字节一致（不干扰现有常驻 z-seedance-2.6 调度）；
//  2. 打开后优先于所有自动规则与常驻改派（默认目标 seedance-2.6-flash-m1）；
//  3. target = 源模型自身（seedance2.5-特惠）时**不改写** model，并跳过常驻改派；
//  4. 请求级 metadata.route_target 覆盖后台默认，总开关关则请求级也不生效；
//  5. 计费原点保持 seedance2.5-特惠，size 倍率按源模型 720P 口径覆盖；
//  6. 目标物理能力接不住 / 素材超限 / 目标无可用渠道 → 不硬塞（回落后续规则）；
//  7. 不影响其它源模型，也不受规则总开关 Enabled=false 的早退影响。

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// applyPromo25ManualPolicy 写一份贴近当前生产的策略，再叠加本功能开关与附加字段。
func applyPromo25ManualPolicy(t *testing.T, manualEnabled bool, manualTarget string, extra map[string]interface{}) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{
		"enabled":                true,
		"source_model":           "seedance2.5-特惠",
		"source_models":          []string{"seedance2.5-特惠"},
		"target_model":           "seedance-2-5",
		"trigger_seconds":        20,
		"promo25_manual_enabled": manualEnabled,
		"promo25_manual_target":  manualTarget,
		"source_overrides": map[string]interface{}{
			"seedance2.5-特惠": map[string]interface{}{
				"seconds_rule_enabled":   false,
				"short_rule_enabled":     false,
				"ratio_rule_enabled":     false,
				"frames_rule_enabled":    false,
				"ref_av_rule_enabled":    false,
				"ecommerce_rule_enabled": false,
				"promo_resident_model":   "z-seedance-2.6",
			},
		},
	}
	for key, value := range extra {
		payload[key] = value
	}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

func decodeRouteBody(t *testing.T, raw string) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(raw), &m))
	return m
}

func TestPromo25ManualDisabledKeepsExistingResidentBehavior(t *testing.T) {
	applyPromo25ManualPolicy(t, false, "seedance-2.6-flash-m1", nil)
	body := `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	// 开关关：照旧落常驻 z-seedance-2.6，手动目标 seedance-2.6-flash-m1 不生效
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "z-seedance-2.6", got["model"])
}

func TestPromo25ManualDefaultsToSeedance26FlashM1(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)
	body := `{"model":"seedance2.5-特惠","duration":12,"resolution":"480p","ratio":"16:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)

	assert.Equal(t, "seedance-2.6-flash-m1", got["model"])
	assert.Equal(t, float64(12), got["duration"], "时长必须显式落整数（m1 按秒计费，缺时长会被 adaptor 400）")
	assert.Equal(t, "720p", got["resolution"], "特惠对客恒定交付 720P")
	assert.Equal(t, "16:9", got["ratio"])
	assert.Equal(t, seedanceroute_setting.Promo25ManualSourceModel, rec.originModel,
		"计费原点必须是客户请求的特惠，不是目标模型")

	// 计费：size 倍率按源模型 720P 口径覆盖（1.0），秒数交给 m1 adaptor 自己算
	require.True(t, rec.hasBillingSize)
	assert.InDelta(t, 1.0, rec.billingSizeRatio, 1e-9)
	assert.False(t, rec.hasBillingSec, "秒数由 m1 adaptor 按源模型口径算（生成 + 参考视频）")
}

func TestPromo25ManualM1RewritesMetadataAndKeepsMedia(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)
	body := `{"model":"seedance2.5-特惠","seconds":"10","resolution":"480p",` +
		`"metadata":{"ratio":"9:16","resolution":"720p","duration":"10","seconds":"10",` +
		`"media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"},` +
		`{"type":"reference_video","url":"https://cdn.example.com/v.mp4"}],` +
		`"input":{"media":[{"type":"reference_audio","url":"https://cdn.example.com/a.mp3"}]}},` +
		`"prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)

	assert.Equal(t, "seedance-2.6-flash-m1", got["model"])
	assert.Equal(t, float64(10), got["duration"])
	assert.Equal(t, "720p", got["resolution"])
	assert.Equal(t, "9:16", got["ratio"], "metadata.ratio 应归一并抬到顶层")
	_, hasTopSeconds := got["seconds"]
	assert.False(t, hasTopSeconds, "seconds 字符串形态应换成 duration 整数")

	metadata, ok := got["metadata"].(map[string]interface{})
	require.True(t, ok)
	for _, removed := range []string{"ratio", "aspect_ratio", "resolution", "duration", "seconds"} {
		_, exists := metadata[removed]
		assert.False(t, exists, "metadata.%s 必须摘掉，避免盖过顶层归一结果", removed)
	}
	media, ok := metadata["media"].([]interface{})
	require.True(t, ok, "metadata.media 必须保留（含参考图与参考视频）")
	assert.Len(t, media, 2)
	input, ok := metadata["input"].(map[string]interface{})
	require.True(t, ok, "metadata.input.media（ArcReel 形状）必须保留")
	_, hasInputMedia := input["media"]
	assert.True(t, hasInputMedia)
}

func TestPromo25ManualTargetZSeedance26UsesYouzanContract(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "z-seedance-2.6", nil)
	body := `{"model":"seedance2.5-特惠","duration":12,"resolution":"480p","ratio":"16:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "z-seedance-2.6", got["model"])
	assert.Equal(t, float64(12), got["duration"])
	assert.Equal(t, "720P", got["resolution"], "特惠对客恒定交付 720P")
	assert.Equal(t, seedanceroute_setting.Promo25ManualSourceModel, rec.originModel)
}

func TestPromo25ManualTargetNativeStaysOnSourceLink(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance2.5-特惠", nil)
	body := `{"model":"seedance2.5-特惠","duration":8,"ratio":"21:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)
	// 不改写模型名、不常驻改派：原生走有赞 mw-sd2.5-flash
	assert.Equal(t, "seedance2.5-特惠", got["model"])
	assert.Empty(t, rec.originModel, "未改派时 RouteOriginModel 应为空（源链路原生计费）")
}

func TestPromo25ManualRequestTargetOverridesDefault(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)
	body := `{"model":"seedance2.5-特惠","duration":8,"ratio":"16:9","metadata":{"route_target":"z-seedance-2.6"},"prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "z-seedance-2.6", got["model"], "请求级 route_target 应覆盖后台默认目标")

	// 请求级指定留原链路
	bodyNative := `{"model":"seedance2.5-特惠","duration":8,"ratio":"16:9","metadata":{"route_target":"seedance2.5-特惠"},"prompt":"a cat"}`
	recNative := runRouteFull(t, bodyNative)
	assert.Equal(t, "seedance2.5-特惠", decodeRouteBody(t, recNative.body)["model"])

	// 非法请求值回落后台默认（seedance-2.6-flash-m1）
	body2 := `{"model":"seedance2.5-特惠","duration":8,"ratio":"16:9","metadata":{"route_target":"gpt-4o"},"prompt":"a cat"}`
	rec2 := runRouteFull(t, body2)
	assert.Equal(t, "seedance-2.6-flash-m1", decodeRouteBody(t, rec2.body)["model"])
}

func TestPromo25ManualM1SkipsWhenTargetCannotServe(t *testing.T) {
	// 4 秒低于特惠源商品售卖下界（5 秒）：m1 不接、常驻 z-seedance-2.6 也不接 → 留在源链路
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)
	recShort := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":4,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "seedance2.5-特惠", decodeRouteBody(t, recShort.body)["model"])

	// 31 秒超出 m1 上限 30 秒 → 不落 m1
	recLong := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":31,"ratio":"16:9","prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recLong.body)["model"])

	// 1080P：m1 虽支持，但特惠只交付 720P，保持源链路 fail-loud（不降档）
	rec1080 := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"resolution":"1080p","ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "seedance2.5-特惠", decodeRouteBody(t, rec1080.body)["model"])

	// 带首尾帧：MegaAI 适配器会把尾帧折进参考图 → 留在源链路
	recFrame := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","media":[{"type":"first_frame","url":"https://cdn.example.com/f.png"}],"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recFrame.body)["model"])

	// 画幅档位名 adaptive：m1 不接 → 不落 m1
	recAdaptive := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"metadata":{"ratio":"adaptive"},"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recAdaptive.body)["model"])

	// 画幅写在 size 字段且不在支持列表（5:4）→ 不落 m1
	recSizeRatio := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"size":"5:4","prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recSizeRatio.body)["model"])
}

func TestPromo25ManualM1SkipsWhenMediaUnsupported(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)

	// data URI 参考图：MegaAI 只收公网 http(s) → 不落 m1
	recData := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","images":["data:image/png;base64,AAAA"],"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recData.body)["model"])

	// 11 张参考图超出 m1 上限（10 张）→ 不落 m1
	imgs := `[`
	for i := 0; i < 11; i++ {
		if i > 0 {
			imgs += ","
		}
		imgs += `"https://cdn.example.com/` + string(rune('a'+i)) + `.png"`
	}
	imgs += `]`
	recMany := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","images":`+imgs+`,"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recMany.body)["model"])

	// 6 段参考视频超出 m1 上限（5 段）→ 不落 m1
	vids := `[`
	for i := 0; i < 6; i++ {
		if i > 0 {
			vids += ","
		}
		vids += `"https://cdn.example.com/v` + string(rune('a'+i)) + `.mp4"`
	}
	vids += `]`
	recVideos := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","videos":`+vids+`,"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2.6-flash-m1", decodeRouteBody(t, recVideos.body)["model"])
}

func TestPromo25ManualM1SkipsWhenTargetChannelUnavailable(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", nil)
	previousProbe := channelAvailabilityProbe
	channelAvailabilityProbe = func(c *gin.Context, model string) bool {
		return model != "seedance-2.6-flash-m1"
	}
	t.Cleanup(func() { channelAvailabilityProbe = previousProbe })

	// runRouteRaw 不会重置 channelAvailabilityProbe（runRouteFull 内部会 stub 成恒可用）。
	body, _ := runRouteRaw(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "z-seedance-2.6", decodeRouteBody(t, body)["model"],
		"m1 渠道不可用时回落常驻 z-seedance-2.6")
}

func TestPromo25ManualWorksWithoutGlobalEnabledAndOnlyForItsSource(t *testing.T) {
	// 规则总开关 enabled=false 时手动优先仍能生效
	applyPromo25ManualPolicy(t, true, "seedance-2.6-flash-m1", map[string]interface{}{"enabled": false})
	rec := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "seedance-2.6-flash-m1", decodeRouteBody(t, rec.body)["model"])

	// 其它源模型（活动版）不受本开关影响
	recOther := runRouteFull(t, `{"model":"seedance2.5-活动","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "seedance2.5-活动", decodeRouteBody(t, recOther.body)["model"])
}
