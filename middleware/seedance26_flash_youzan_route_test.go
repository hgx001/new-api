package middleware

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedance-2.6-flash 主力切到有赞 z-seedance-2.6（2026-12-28）：
//   - 720P / 1080P 改派到 z-seedance-2.6（有赞 ch17，上游 o-seedance-2.6-flash）；
//   - 480P / 未指定分辨率留在 MegaAI seedance-2.6-flash-m1；
//   - 计费原点仍是 seedance-2.6-flash，对客价/账不变；
//   - 不支持的画幅 / 首尾帧 / 超量素材一律不改派（避免必然 400）。
func runSeedance26FlashYouzanRoute(t *testing.T, body string) *routeRecorder {
	t.Helper()
	rec := &routeRecorder{}
	engine := newRouteEngine(rec, Seedance26FlashYouzanRoute())
	request := httptest.NewRequest("POST", "/v1/video/generations", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(httptest.NewRecorder(), request)
	return rec
}

func TestSeedance26FlashYouzanRoutePrimary(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{"720p", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","duration":5}`, "720p"},
		{"1080p uppercase", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"1080P","duration":5}`, "1080p"},
		{"size 1280x720", `{"model":"seedance-2.6-flash","prompt":"p","size":"1280x720","duration":5}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := runSeedance26FlashYouzanRoute(t, tc.body)
			var body map[string]interface{}
			require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
			assert.Equal(t, seedanceroute_setting.Seedance26FlashYouzanPrimaryModel, body["model"])
			assert.Equal(t, "seedance-2.6-flash", rec.originModel, "计费原点必须是客户请求的源模型")
			if tc.want != "" {
				assert.Equal(t, tc.want, body["resolution"], "有赞 z-seedance-2.6 只认小写档位")
			}
		})
	}
}

func TestSeedance26FlashYouzanRouteSkips480pAndIncompatible(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"480p", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"480p","duration":5}`},
		{"empty resolution", `{"model":"seedance-2.6-flash","prompt":"p","duration":5}`},
		{"adaptive ratio", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","ratio":"adaptive","duration":5}`},
		{"first frame", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","metadata":{"first_frame":"https://a.com/1.png"}}`},
		{"too many videos", `{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","media":[{"type":"reference_video","url":"https://a.com/1.mp4"},{"type":"reference_video","url":"https://a.com/2.mp4"},{"type":"reference_video","url":"https://a.com/3.mp4"},{"type":"reference_video","url":"https://a.com/4.mp4"},{"type":"reference_video","url":"https://a.com/5.mp4"},{"type":"reference_video","url":"https://a.com/6.mp4"}]}`},
		{"other model", `{"model":"seedance-2.6-m3","prompt":"p","resolution":"720p","duration":5}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := runSeedance26FlashYouzanRoute(t, tc.body)
			var body map[string]interface{}
			require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
			if tc.name == "other model" {
				assert.Equal(t, "seedance-2.6-m3", body["model"])
			} else {
				assert.Equal(t, "seedance-2.6-flash", body["model"], "不能改派")
			}
			assert.Empty(t, rec.originModel)
		})
	}
}

func TestSeedance26FlashYouzanRouteNoDoubleRewrite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := &routeRecorder{}
	engine := newRouteEngine(rec, func(c *gin.Context) {
		c.Set(string(routeOriginModelKey), "seedance2.5-特惠")
		c.Next()
	}, Seedance26FlashYouzanRoute())
	request := httptest.NewRequest("POST", "/v1/video/generations", bytes.NewBufferString(`{"model":"seedance-2.6-flash","prompt":"p","resolution":"720p","duration":5}`))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(httptest.NewRecorder(), request)
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
	assert.Equal(t, "seedance-2.6-flash", body["model"], "已被前置路由改派过就不再二次改写")
	assert.Equal(t, "seedance2.5-特惠", rec.originModel)
}

func TestSeedance26FlashYouzanRouteSwitchOff(t *testing.T) {
	policy := seedanceroute_setting.WithSeedance26FlashYouzanRoute(false, seedanceroute_setting.Seedance26FlashM1Model)
	encoded, err := common.Marshal(policy)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		on, marshalErr := common.Marshal(seedanceroute_setting.WithSeedance26FlashYouzanRoute(true, seedanceroute_setting.Seedance26FlashTargetOptionDefault))
		require.NoError(t, marshalErr)
		require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(on)))
	})
	for _, res := range []string{"720p", "1080P"} {
		rec := runSeedance26FlashYouzanRoute(t, `{"model":"seedance-2.6-flash","prompt":"p","resolution":"`+res+`","duration":5}`)
		var body map[string]interface{}
		require.NoError(t, common.Unmarshal([]byte(rec.body), &body))
		assert.Equal(t, "seedance-2.6-flash", body["model"], "有赞优先关掉后 720P/1080P 留在 MegaAI m1")
		assert.Empty(t, rec.originModel)
	}
}
