package middleware

// 「Seedance 2.0 两档 豆包优先 / 关掉直走 m1」中间件测试（2026-12-22）。
//
// 两档（seedance-2.0fast / seedance-2-0）各一个独立开关，互不连坐。

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/task/manwu"
	"github.com/QuantumNous/new-api/relay/channel/task/megabyai"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runRouteWithMiddlewares 起一个只挂指定中间件的引擎，断言响应 200 并返回记录。
func runRouteWithMiddlewares(t *testing.T, body string, middlewares ...gin.HandlerFunc) *routeRecorder {
	t.Helper()
	stubChannelAvailable(t, true)
	rec := &routeRecorder{}
	engine := newRouteEngine(rec, middlewares...)
	request := httptest.NewRequest("POST", "/v1/video/generations", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("status = %d, want 200 (body=%s)", response.Code, response.Body.String())
	}
	return rec
}

// setSeedance20FastDoubao 用 JSON 落一份只含本开关的策略（其它字段清空不影响本开关）。
func setSeedance20FastDoubao(t *testing.T, enabled *bool) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{"enabled": true}
	if enabled != nil {
		payload["seedance_20_fast_doubao_enabled"] = *enabled
	}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

// 默认（没配）= 优先豆包：请求体一个字节都不改。
func TestSeedance20FastDoubaoRouteKeepsBodyByDefault(t *testing.T) {
	setSeedance20FastDoubao(t, nil)

	rec := runRouteWithMiddlewares(t, `{"model":"seedance-2.0fast","prompt":"a cat","seconds":5}`,
		Seedance20DoubaoRoute())
	assert.Equal(t, seedanceroute_setting.Seedance20FastDoubaoModel, decodeBody(t, rec.body)["model"],
		"默认优先豆包：执行模型不变")
	assert.Equal(t, "", rec.originModel, "没改派就不写计费原点")
}

// 关闭豆包：执行模型改成 m1，计费原点记成对客模型。
func TestSeedance20FastDoubaoRouteFallsBackToM1WhenDisabled(t *testing.T) {
	off := false
	setSeedance20FastDoubao(t, &off)

	rec := runRouteWithMiddlewares(t, `{"model":"seedance-2.0fast","prompt":"a cat","seconds":5,"resolution":"720P"}`,
		Seedance20DoubaoRoute())

	assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, decodeBody(t, rec.body)["model"],
		"关闭豆包后直走 m1")
	assert.Equal(t, seedanceroute_setting.Seedance20FastDoubaoModel, rec.originModel,
		"计费/展示原点必须是客户请求的 seedance-2.0fast")
}

// 前面规则已经写过原点（改派进来的单）时不能被本中间件覆盖。
func TestSeedance20FastDoubaoRouteKeepsEarlierOrigin(t *testing.T) {
	off := false
	setSeedance20FastDoubao(t, &off)

	earlier := func(c *gin.Context) {
		c.Set(routeOriginModelKey, "seedance2.5-特惠")
		c.Next()
	}
	rec := runRouteWithMiddlewares(t, `{"model":"seedance-2.0fast","prompt":"a cat","seconds":5}`,
		earlier, Seedance20DoubaoRoute())

	assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, decodeBody(t, rec.body)["model"])
	assert.Equal(t, "seedance2.5-特惠", rec.originModel, "前面的计费原点是真相，不能被覆盖")
}

// 别的模型不受影响（开关只认这一个商品）。
func TestSeedance20FastDoubaoRouteIgnoresOtherModels(t *testing.T) {
	off := false
	setSeedance20FastDoubao(t, &off)

	rec := runRouteWithMiddlewares(t, `{"model":"seedance-2.0-fast-m1","prompt":"a cat","seconds":5}`,
		Seedance20DoubaoRoute())
	assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, decodeBody(t, rec.body)["model"])
	assert.Equal(t, "", rec.originModel, "不是本商品的请求不做标记")
}

// 契约一致性：setting 里重复写的两个模型名必须与两个 adaptor 的常量同值
// （setting 不能 import relay，只能重复字符串；这里把它钉住）。
func TestSeedance20FastModelNamesStayInSync(t *testing.T) {
	assert.Equal(t, manwu.ModelDoubao20Fast, seedanceroute_setting.Seedance20FastDoubaoModel,
		"发布名必须与 manwu adaptor 的豆包 Fast 常量一致")
	assert.Equal(t, megabyai.Seedance20FastM1Model, seedanceroute_setting.Seedance20FastM1FallbackModel,
		"兜底名必须与 megabyai adaptor 的 m1 常量一致")
}

// 标准版：默认优先豆包、关掉后直走 seedance-2.0-m1。
func TestSeedance20StdDoubaoRouteKeepsBodyByDefault(t *testing.T) {
	setSeedance20FastDoubao(t, nil)

	rec := runRouteWithMiddlewares(t, `{"model":"seedance-2-0","prompt":"a cat","seconds":5}`,
		Seedance20DoubaoRoute())
	assert.Equal(t, seedanceroute_setting.Seedance20StdDoubaoModel, decodeBody(t, rec.body)["model"],
		"默认优先豆包：标准版执行模型不变")
	assert.Equal(t, "", rec.originModel, "没改派就不写计费原点")
}

func TestSeedance20StdDoubaoRouteFallsBackToM1WhenDisabled(t *testing.T) {
	off := false
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{"enabled": true, "seedance_20_std_doubao_enabled": off}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})

	rec := runRouteWithMiddlewares(t,
		`{"model":"seedance-2-0","prompt":"a cat","seconds":5,"resolution":"480p"}`,
		Seedance20DoubaoRoute())

	assert.Equal(t, seedanceroute_setting.Seedance20StdM1FallbackModel, decodeBody(t, rec.body)["model"],
		"关闭标准版豆包后直走 seedance-2.0-m1")
	assert.Equal(t, seedanceroute_setting.Seedance20StdDoubaoModel, rec.originModel,
		"计费/展示原点必须是客户请求的 seedance-2-0")
}

// 两个开关互不连坐：关掉标准版，fast 档照旧优先豆包。
func TestSeedance20DoubaoSwitchesAreIndependent(t *testing.T) {
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{
		"enabled":                         true,
		"seedance_20_std_doubao_enabled":  false,
		"seedance_20_fast_doubao_enabled": true,
	}
	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := common.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})

	f := runRouteWithMiddlewares(t, `{"model":"seedance-2.0fast","prompt":"a cat","seconds":5}`,
		Seedance20DoubaoRoute())
	assert.Equal(t, seedanceroute_setting.Seedance20FastDoubaoModel, decodeBody(t, f.body)["model"],
		"fast 档仍优先豆包")

	s := runRouteWithMiddlewares(t, `{"model":"seedance-2-0","prompt":"a cat","seconds":5}`,
		Seedance20DoubaoRoute())
	assert.Equal(t, seedanceroute_setting.Seedance20StdM1FallbackModel, decodeBody(t, s.body)["model"],
		"标准版直走 m1")
}

// 契约一致性：setting 里重复写的模型名必须与两个 adaptor 的常量同值。
func TestSeedance20StdModelNamesStayInSync(t *testing.T) {
	assert.Equal(t, manwu.ModelDoubao20, seedanceroute_setting.Seedance20StdDoubaoModel,
		"标准版公开名必须与 manwu adaptor 常量一致")
	assert.Equal(t, megabyai.Seedance20M1Model, seedanceroute_setting.Seedance20StdM1FallbackModel,
		"标准版兜底名必须与 megabyai adaptor 常量一致")
}
