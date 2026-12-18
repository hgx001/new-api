package middleware

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/happywanroute_setting"
)

// happywan 成本分流的中间件测试（2026-12-18）。
//
// 断言口径只有两条：
//
//	1. 该分流的请求：body 的 model 换成目标名，且 seconds / resolution / ratio
//	   被钉成**源模型口径**的值（防止目标上游按自己的缺省降档）；
//	2. 不该分流的请求：body **逐字不变**（不部分改写、不猜）。
//
// ⚠️ 全程不发起真实生成，也不探测素材：渠道可用性用 stubChannelAvailable
// （seedance 测试里已有的探针桩）覆盖，素材探测不属于中间件职责。

// setupHappyWanRoute 打开分流开关，测试结束恢复默认配置并清掉熔断状态。
func setupHappyWanRoute(t *testing.T) {
	t.Helper()
	before := happywanroute_setting.Get()
	payload := map[string]interface{}{
		"enabled": true,
		"pairs": map[string]string{
			happywanroute_setting.SourceHappyWan:      happywanroute_setting.TargetHappyWanOrbi,
			happywanroute_setting.SourceHappyWanPrime: happywanroute_setting.TargetZHappyWanPrime,
		},
	}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, happywanroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		encoded, err := common.Marshal(before)
		if err == nil {
			_ = happywanroute_setting.UpdateFromJSONString(string(encoded))
		}
		happywanroute_setting.ResetBreaker(happywanroute_setting.TargetHappyWanOrbi)
		happywanroute_setting.ResetBreaker(happywanroute_setting.TargetZHappyWanPrime)
	})
}

// happyWanRouteResult 是 runOnce 的返回载体。
type happyWanRouteResult struct {
	body    map[string]interface{}
	origin  string
	changed bool
}

// runOnce 跑一遍中间件，直接拿回 body 与 origin（方便断言）。
func runOnce(t *testing.T, body map[string]interface{}, targetAvailable bool) happyWanRouteResult {
	t.Helper()
	gin.SetMode(gin.TestMode)
	stubChannelAvailable(t, targetAvailable)
	encoded, err := common.Marshal(body)
	require.NoError(t, err)

	var got happyWanRouteResult
	engine := gin.New()
	engine.Use(HappyWanOrbiRoute())
	engine.POST("/v1/videos", func(c *gin.Context) {
		raw, err := common.GetBodyStorage(c)
		if err != nil {
			c.String(500, "storage: %v", err)
			return
		}
		bytesRaw, err := raw.Bytes()
		if err != nil {
			c.String(500, "bytes: %v", err)
			return
		}
		var parsed map[string]interface{}
		require.NoError(t, json.Unmarshal(bytesRaw, &parsed))
		got.body = parsed
		got.origin = RouteOriginModel(c)
		got.changed = !bytes.Equal(bytesRaw, encoded)
		c.String(200, "ok")
	})
	request := httptest.NewRequest("POST", "/v1/videos", bytes.NewBuffer(encoded))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	require.Equal(t, 200, response.Code)
	return got
}

// 分流成功：model 改名 + 三个缺省被钉成源模型口径。
func TestHappyWanOrbiRouteRewritesDefaults(t *testing.T) {
	setupHappyWanRoute(t)

	got := runOnce(t, map[string]interface{}{
		"model":  "happywan",
		"prompt": "窗边的纸页在风里翻动。",
	}, true)

	assert.Equal(t, "happywan-orbi", got.body["model"])
	assert.Equal(t, "happywan", got.origin, "计费原点必须是客户请求的源模型")
	assert.Equal(t, float64(15), got.body["seconds"], "源缺省 15 秒必须钉死（orbi 缺省 10 秒）")
	assert.Equal(t, "720P", got.body["resolution"], "源缺省 720P 必须钉死（orbi 缺省 480P）")
	assert.Equal(t, "adaptive", got.body["ratio"], "源缺省 adaptive 必须钉死（orbi 缺省 16:9）")
}

// z-prime：显式画幅才分流，且秒数按源缺省 15 秒钉死。
func TestHappyWanOrbiRouteZPrimeExplicitRatio(t *testing.T) {
	setupHappyWanRoute(t)

	got := runOnce(t, map[string]interface{}{
		"model":      "happywan-prime",
		"prompt":     "夜里的霓虹。",
		"ratio":      "9:16",
		"resolution": "1080p",
		"seconds":    20,
	}, true)

	assert.Equal(t, "z-happywan-prime", got.body["model"])
	assert.Equal(t, float64(20), got.body["seconds"], "客户显式秒数原样保留")
	assert.Equal(t, "1080P", got.body["resolution"])
	assert.Equal(t, "9:16", got.body["ratio"])
	assert.Equal(t, "happywan-prime", got.origin)
}

// 不该分流的形态：body 必须逐字不变（不能部分改写）。
func TestHappyWanOrbiRouteKeepsOriginal(t *testing.T) {
	setupHappyWanRoute(t)

	cases := []struct {
		name string
		body map[string]interface{}
	}{
		{
			name: "happywan 5 秒（orbi 下界 10 秒）",
			body: map[string]interface{}{"model": "happywan", "prompt": "短镜头。", "seconds": 5},
		},
		{
			name: "happywan 带参考音频",
			body: map[string]interface{}{"model": "happywan", "prompt": "配音镜头。", "media": []interface{}{
				map[string]interface{}{"type": "reference_audio", "url": "https://example.com/a.mp3"},
			}},
		},
		{
			name: "happywan 两段参考视频（orbi 只收 1 段）",
			body: map[string]interface{}{"model": "happywan", "prompt": "多段参考。", "media": []interface{}{
				map[string]interface{}{"type": "reference_video", "url": "https://example.com/a.mp4"},
				map[string]interface{}{"type": "reference_video", "url": "https://example.com/b.mp4"},
			}},
		},
		{
			name: "happywan 带首尾帧（源链路本来就 400）",
			body: map[string]interface{}{"model": "happywan", "prompt": "首尾帧。", "media": []interface{}{
				map[string]interface{}{"type": "first_frame", "url": "https://example.com/a.jpg"},
			}},
		},
		{
			name: "happywan-prime 没传画幅（源缺省 adaptive，z-prime 不支持）",
			body: map[string]interface{}{"model": "happywan-prime", "prompt": "没给画幅。"},
		},
		{
			name: "happywan-prime 画幅 4:3（z-prime 只支持 16:9 / 9:16）",
			body: map[string]interface{}{"model": "happywan-prime", "prompt": "方图。", "ratio": "4:3"},
		},
		{
			name: "无关模型",
			body: map[string]interface{}{"model": "wan3.0-video", "prompt": "别的模型。"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runOnce(t, tc.body, true)
			assert.False(t, got.changed, "不该分流的请求必须逐字不变")
			assert.Equal(t, "", got.origin)
		})
	}
}

// 目标模型没有可用渠道 → 不分流（改写后重试不会退回源模型）。
func TestHappyWanOrbiRouteSkipsWhenTargetUnavailable(t *testing.T) {
	setupHappyWanRoute(t)

	got := runOnce(t, map[string]interface{}{"model": "happywan", "prompt": "正常镜头。"}, false)
	assert.False(t, got.changed)
	assert.Equal(t, "", got.origin)
}

// 熔断打开时直接不分流（不再先撞一次）。
func TestHappyWanOrbiRouteSkipsWhenBreakerOpen(t *testing.T) {
	setupHappyWanRoute(t)
	now := time.Now().Unix()
	// 阈值默认 2：喂两次「兜底成功」就会打开熔断。
	happywanroute_setting.RecordFallbackSuccess(happywanroute_setting.TargetHappyWanOrbi, now, "上游 400 拒单")
	opened, _ := happywanroute_setting.RecordFallbackSuccess(happywanroute_setting.TargetHappyWanOrbi, now, "上游 400 拒单")
	require.True(t, opened)
	open, _, _ := happywanroute_setting.BreakerOpen(happywanroute_setting.TargetHappyWanOrbi, now)
	require.True(t, open, "熔断应处于生效态")

	got := runOnce(t, map[string]interface{}{"model": "happywan", "prompt": "正常镜头。"}, true)
	assert.False(t, got.changed, "熔断期间不分流")
	assert.Equal(t, "", got.origin)

	happywanroute_setting.ResetBreaker(happywanroute_setting.TargetHappyWanOrbi)
}

// 关闭总开关时完全不分流。
func TestHappyWanOrbiRouteDisabled(t *testing.T) {
	before := happywanroute_setting.Get()
	encoded, err := common.Marshal(map[string]interface{}{"enabled": false})
	require.NoError(t, err)
	require.NoError(t, happywanroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		encoded, err := common.Marshal(before)
		if err == nil {
			_ = happywanroute_setting.UpdateFromJSONString(string(encoded))
		}
	})

	got := runOnce(t, map[string]interface{}{"model": "happywan", "prompt": "正常镜头。"}, true)
	assert.False(t, got.changed)
	assert.Equal(t, "", got.origin)
}
