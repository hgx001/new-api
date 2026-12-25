package middleware

// seedance2.5-特惠 手动优先路由回归（2026-12-25）。
//
// 锁七件事：
//  1. 开关默认关闭时与改造前逐字节一致（不干扰现有常驻 z-seedance-2.6 调度）；
//  2. 打开后优先于所有自动规则与常驻改派（包括 resident 配的是另一个模型时）；
//  3. target = 源模型自身（seedance2.5-特惠）时**不改写** model，并跳过常驻改派；
//  4. 请求级 metadata.route_target 覆盖后台默认，总开关关则请求级也不生效；
//  5. 计费原点保持 seedance2.5-特惠、豆包目标计费秒数正确；
//  6. 目标物理能力接不住 / 目标无可用渠道 / 豆包链路已关 → 不硬塞（回落后续规则）；
//  7. 不影响其它源模型，也不受规则总开关 Enabled=false 的早退影响。

import (
	"strconv"
	"testing"
	"time"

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
		"enabled":                  true,
		"source_model":             "seedance2.5-特惠",
		"source_models":            []string{"seedance2.5-特惠"},
		"target_model":             "seedance-2-5",
		"trigger_seconds":          20,
		"promo25_manual_enabled":   manualEnabled,
		"promo25_manual_target":    manualTarget,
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
	applyPromo25ManualPolicy(t, false, "seedance-2-5", nil)
	body := `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	// 开关关：照旧落常驻 z-seedance-2.6，手动目标 seedance-2-5 不生效
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "z-seedance-2.6", got["model"])
}

func TestPromo25ManualEnabledOverridesResident(t *testing.T) {
	// 常驻是 z-seedance-2.6，手动选 hk-wan3 → 必须落 hk-wan3 而不是常驻
	applyPromo25ManualPolicy(t, true, "hk-wan3", nil)
	body := `{"model":"seedance2.5-特惠","duration":12,"resolution":"480p","ratio":"16:9","prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "hk-wan3", got["model"])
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

func TestPromo25ManualDoubao25AndFastAndStd(t *testing.T) {
	cases := []struct {
		name     string
		target   string
		seconds  int
		wantSec  float64
		wantChk  string
	}{
		{"豆包2.5长单", "seedance-2-5-flash", 22, 22, "seedance-2-5-flash"},
		{"豆包Fast短单", "seedance-2.0fast", 10, 10, "seedance-2.0fast"},
		{"豆包标准版短单", "seedance-2-0", 10, 10, "seedance-2-0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applyPromo25ManualPolicy(t, true, tc.target, nil)
			body := `{"model":"seedance2.5-特惠","seconds":"` + strconv.Itoa(tc.seconds) +
				`","resolution":"720p","ratio":"16:9","media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"}],"prompt":"a cat"}`
			rec := runRouteFull(t, body)
			got := decodeRouteBody(t, rec.body)
			assert.Equal(t, tc.target, got["model"])
			assert.Equal(t, seedanceroute_setting.Promo25ManualSourceModel, rec.originModel,
				"计费原点必须是客户请求的特惠，不是目标模型")
			require.True(t, rec.hasBillingSec)
			assert.Equal(t, tc.wantSec, rec.billingSeconds)
			images, ok := got["input_reference"].([]interface{})
			require.True(t, ok)
			assert.Len(t, images, 1)
		})
	}
}

func TestPromo25ManualRequestTargetOverridesDefault(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "z-seedance-2.6", nil)
	body := `{"model":"seedance2.5-特惠","duration":8,"ratio":"16:9","metadata":{"route_target":"seedance2.5-特惠"},"prompt":"a cat"}`
	rec := runRouteFull(t, body)
	got := decodeRouteBody(t, rec.body)
	assert.Equal(t, "seedance2.5-特惠", got["model"], "请求级 route_target 应覆盖后台默认目标")

	// 非法请求值回落后台默认
	body2 := `{"model":"seedance2.5-特惠","duration":8,"ratio":"16:9","metadata":{"route_target":"gpt-4o"},"prompt":"a cat"}`
	rec2 := runRouteFull(t, body2)
	assert.Equal(t, "z-seedance-2.6", decodeRouteBody(t, rec2.body)["model"])
}

func TestPromo25ManualSkipsWhenTargetCannotServe(t *testing.T) {
	// 选豆包 Fast（4–15s），来 25 秒单 → 不能硬塞给 Fast，落回常驻 z-seedance-2.6
	applyPromo25ManualPolicy(t, true, "seedance-2.0fast", nil)
	rec := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":25,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "z-seedance-2.6", decodeRouteBody(t, rec.body)["model"])

	// 选豆包 2.5，带首尾帧 → 首尾帧会被豆包降级成参考图，不能改派
	applyPromo25ManualPolicy(t, true, "seedance-2-5-flash", nil)
	recFrame := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","media":[{"type":"first_frame","url":"https://cdn.example.com/f.png"}],"prompt":"a cat"}`)
	assert.NotEqual(t, "seedance-2-5-flash", decodeRouteBody(t, recFrame.body)["model"])
}

func TestPromo25ManualSkipsWhenDoubaoLinkOff(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "seedance-2-5-flash", map[string]interface{}{
		"doubao_link_off_until": time.Now().Add(time.Hour).Unix(),
	})
	rec := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":20,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "z-seedance-2.6", decodeRouteBody(t, rec.body)["model"])
}

func TestPromo25ManualSkipsWhenTargetChannelUnavailable(t *testing.T) {
	applyPromo25ManualPolicy(t, true, "hk-wan3", nil)
	previousProbe := channelAvailabilityProbe
	channelAvailabilityProbe = func(c *gin.Context, model string) bool {
		return model != "hk-wan3"
	}
	t.Cleanup(func() { channelAvailabilityProbe = previousProbe })

	// runRouteRaw 不会重置 channelAvailabilityProbe（runRouteFull 内部会 stub 成恒可用）。
	body, _ := runRouteRaw(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.NotEqual(t, "hk-wan3", decodeRouteBody(t, body)["model"])
}

func TestPromo25ManualWorksWithoutGlobalEnabledAndOnlyForItsSource(t *testing.T) {
	// 规则总开关 enabled=false 时手动优先仍能生效
	applyPromo25ManualPolicy(t, true, "z-seedance-2.6", map[string]interface{}{"enabled": false})
	rec := runRouteFull(t, `{"model":"seedance2.5-特惠","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "z-seedance-2.6", decodeRouteBody(t, rec.body)["model"])

	// 其它源模型（活动版）不受本开关影响
	recOther := runRouteFull(t, `{"model":"seedance2.5-活动","duration":10,"ratio":"16:9","prompt":"a cat"}`)
	assert.Equal(t, "seedance2.5-活动", decodeRouteBody(t, recOther.body)["model"])
}
