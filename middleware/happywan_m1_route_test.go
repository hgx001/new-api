package middleware

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/happywanm1route_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happywan / happywan-prime 主力切 MegaAI m1（2026-12-28）：
//   - happywan        → happywan-m1
//   - happywan-prime  → happywan-prime-m1
//   - 排在 HappyWanOrbiRoute 之前，优先级最高（RouteOriginModel 保留源模型计费口径）
//   - 源缺省参数显式钉死（m1 缺省 480p / 源缺省 720P），4 秒下界不满足则放行
func runHappyWanM1Route(t *testing.T, path, body string) *routeRecorder {
	t.Helper()
	rec := &routeRecorder{}
	engine := newRouteEngine(rec, HappyWanM1Route())
	request := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(httptest.NewRecorder(), request)
	return rec
}

func TestHappyWanM1RoutePrimary(t *testing.T) {
	stubChannelAvailable(t, true)
	for _, tc := range []struct {
		name, source, target string
	}{
		{"happywan", "happywan", "happywan-m1"},
		{"happywan-prime", "happywan-prime", "happywan-prime-m1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := runHappyWanM1Route(t, "/v1/video/generations",
				`{"model":"`+tc.source+`","prompt":"p","seconds":5,"resolution":"720P"}`)
			var body map[string]interface{}
			require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
			assert.Equal(t, tc.target, body["model"])
			assert.Equal(t, tc.source, rec.originModel, "计费原点仍是客户请求的源模型")
			assert.EqualValues(t, 5, body["seconds"])
			assert.Equal(t, "720P", body["resolution"], "源缺省档位要钉死，避免 m1 降成 480p")
		})
	}
}

func TestHappyWanM1RouteForcesSourceBillingSizeRatio(t *testing.T) {
	stubChannelAvailable(t, true)
	// 目标 MegaAI m1 的档位倍率（720P 0.20/0.17、1080P 0.52/0.17）与源模型
	// happywan 的档位倍率（720P 0.31/0.18、1080P 0.57/0.18）不同。
	// 改派时必须把源模型口径的 size 倍率记进 context，否则 720P 会被少收。
	for _, tc := range []struct {
		source, resolution string
		want               float64
	}{
		{"happywan", "480P", 1.0},
		{"happywan", "720P", 0.31 / 0.18},
		{"happywan", "1080P", 0.57 / 0.18},
		{"happywan-prime", "720P", 0.466 / 0.258},
		{"happywan-prime", "1080P", 0.869 / 0.258},
	} {
		t.Run(tc.source+"_"+tc.resolution, func(t *testing.T) {
			rec := runHappyWanM1Route(t, "/v1/video/generations",
				`{"model":"`+tc.source+`","prompt":"p","seconds":5,"resolution":"`+tc.resolution+`"}`)
			assert.True(t, rec.hasBillingSize, "必须显式覆盖目标 adaptor 的 size 倍率")
			assert.InDelta(t, tc.want, rec.billingSizeRatio, 1e-9)
		})
	}
}

func TestHappyWanM1RoutePinsSourceDefaults(t *testing.T) {
	stubChannelAvailable(t, true)
	// 源模型缺省：15 秒 / 720P / adaptive；m1 缺省 4 秒 / 480P，必须显式钉死。
	rec := runHappyWanM1Route(t, "/v1/video/generations", `{"model":"happywan","prompt":"p"}`)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "happywan-m1", body["model"])
	assert.EqualValues(t, 15, body["seconds"])
	assert.Equal(t, "720P", body["resolution"])
	assert.Equal(t, "adaptive", body["ratio"])
	assert.Equal(t, "happywan", rec.originModel)
}

func TestHappyWanM1RouteSkipCases(t *testing.T) {
	stubChannelAvailable(t, true)
	for _, tc := range []struct {
		name, path, body string
	}{
		{"below_min_seconds", "/v1/video/generations", `{"model":"happywan","prompt":"p","seconds":2}`},
		{"remix", "/v1/videos/task_x/remix", `{"model":"happywan","prompt":"p","seconds":5}`},
		{"other_model", "/v1/video/generations", `{"model":"o-happywan","prompt":"p","seconds":5}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := runHappyWanM1Route(t, tc.path, tc.body)
			var body map[string]interface{}
			require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
			assert.False(t, strings.HasSuffix(body["model"].(string), "-m1"), "不满足准入时放行原链路")
			assert.Empty(t, rec.originModel)
		})
	}
	stubChannelAvailable(t, false)
	rec := runHappyWanM1Route(t, "/v1/video/generations", `{"model":"happywan","prompt":"p","seconds":5}`)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "happywan", body["model"], "目标无可用渠道时不改派")
}

func TestHappyWanM1RouteSkipsWhenBreakerOpen(t *testing.T) {
	stubChannelAvailable(t, true)
	happywanm1route_setting.ResetBreaker("happywan-m1")
	defer happywanm1route_setting.ResetBreaker("happywan-m1")
	now := time.Now().Unix()
	happywanm1route_setting.RecordFallbackSuccess("happywan-m1", now, "m1 拒单")
	happywanm1route_setting.RecordFallbackSuccess("happywan-m1", now, "m1 拒单")

	rec := runHappyWanM1Route(t, "/v1/video/generations", `{"model":"happywan","prompt":"p","seconds":5}`)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "happywan", body["model"], "熔断期间留在常驻模型")
	assert.Empty(t, rec.originModel)

	// prime 独立熔断，不受标准版影响。
	recPrime := runHappyWanM1Route(t, "/v1/video/generations", `{"model":"happywan-prime","prompt":"p","seconds":5}`)
	require.NoError(t, common.Unmarshal([]byte(recPrime.body), &body))
	assert.Equal(t, "happywan-prime-m1", body["model"])
}

func TestHappyWanM1RouteRespectsEnabledOption(t *testing.T) {
	stubChannelAvailable(t, true)
	before := happywanm1route_setting.Get()
	defer func() { require.NoError(t, happywanm1route_setting.UpdateFromJSONString(marshalPolicy(before))) }()
	require.NoError(t, happywanm1route_setting.UpdateFromJSONString(`{"enabled":false}`))
	rec := runHappyWanM1Route(t, "/v1/video/generations", `{"model":"happywan","prompt":"p","seconds":5}`)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "happywan", body["model"])
}

func marshalPolicy(p happywanm1route_setting.Policy) string {
	encoded, err := common.Marshal(p)
	if err != nil {
		return `{}`
	}
	return string(encoded)
}

func TestHappyWanM1RouteNoDoubleRewrite(t *testing.T) {
	stubChannelAvailable(t, true)
	gin.SetMode(gin.TestMode)
	rec := &routeRecorder{}
	engine := newRouteEngine(rec, func(c *gin.Context) {
		c.Set(string(routeOriginModelKey), "seedance2.5-特惠")
		c.Next()
	}, HappyWanM1Route())
	request := httptest.NewRequest("POST", "/v1/video/generations", bytes.NewBufferString(`{"model":"happywan","prompt":"p","seconds":5}`))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(httptest.NewRecorder(), request)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "happywan", body["model"])
	assert.Equal(t, "seedance2.5-特惠", rec.originModel)
}
