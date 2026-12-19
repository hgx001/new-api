package controller

// sd-seedance-2.0fast 手动改派的管理接口回归（2026-12-19）。
//
// 锁三件事：
//  1. 打开开关并指定目标时，其它路由配置不被清空（基于 current 克隆）；
//  2. 非法目标 → 400，且不落库、开关不受影响；
//  3. 只传 enabled 时目标保持原值；目标为空时开关归一为关（不留「开着但没目标」）。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
)

func seedTiktokFastReroutePolicy(t *testing.T) {
	t.Helper()
	previous := seedanceroute_setting.Get()
	payload := map[string]interface{}{
		"enabled":                     true,
		"source_model":                "seedance2.5-特惠",
		"source_models":               []string{"seedance2.5-特惠"},
		"short_trigger_seconds":       15,
		"tiktok_fast_reroute_enabled": false,
		"tiktok_fast_reroute_target":  "",
	}
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	require.NoError(t, seedanceroute_setting.UpdateFromJSONString(string(encoded)))
	t.Cleanup(func() {
		restored, _ := json.Marshal(previous)
		_ = seedanceroute_setting.UpdateFromJSONString(string(restored))
	})
}

func callTiktokFastRerouteAdmin(t *testing.T, body string) (*httptest.ResponseRecorder, map[string]interface{}, seedanceroute_setting.Policy) {
	t.Helper()
	originalProbe := failoverChannelProbe
	failoverChannelProbe = func(*gin.Context, string) bool { return true }
	t.Cleanup(func() { failoverChannelProbe = originalProbe })

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/video-route/policy/tiktok-fast-reroute",
		bytes.NewBufferString(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	var saved seedanceroute_setting.Policy
	save := func(p seedanceroute_setting.Policy) error {
		saved = p
		encoded, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return seedanceroute_setting.UpdateFromJSONString(string(encoded))
	}
	setTiktokFastRerouteAdmin(ctx, save, func(*gin.Context, string, map[string]interface{}) {})

	var out map[string]interface{}
	if recorder.Body.Len() > 0 {
		var envelope struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err == nil {
			out = envelope.Data
		}
	}
	return recorder, out, saved
}

// 打开 + 指定 Mini 档：落库生效，且其它路由配置保持不变。
func TestTiktokFastRerouteAdminEnablesTarget(t *testing.T) {
	seedTiktokFastReroutePolicy(t)

	recorder, out, saved := callTiktokFastRerouteAdmin(t,
		`{"enabled":true,"target":"sd-seedance-2.0mini"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, true, out["tiktok_fast_reroute_enabled"])
	assert.Equal(t, "sd-seedance-2.0mini", out["tiktok_fast_reroute_target"])

	assert.Equal(t, true, saved.TiktokFastRerouteEnabled)
	assert.Equal(t, "sd-seedance-2.0mini", saved.TiktokFastRerouteTarget)
	// 其它配置不能被清空（克隆 current 起步）。
	assert.Equal(t, "seedance2.5-特惠", saved.SourceModel)
	assert.Equal(t, 15, saved.ShortTriggerSeconds)
}

// 非法目标 → 400，且不落库（开关、目标都保持原状）。
func TestTiktokFastRerouteAdminRejectsUnknownTarget(t *testing.T) {
	seedTiktokFastReroutePolicy(t)

	recorder, _, saved := callTiktokFastRerouteAdmin(t,
		`{"enabled":true,"target":"sd-seedance-9.9"}`)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Equal(t, false, saved.TiktokFastRerouteEnabled)
	assert.Equal(t, "", saved.TiktokFastRerouteTarget)
}

// 只传 enabled（切档后单独开/关）：目标保持原值。
func TestTiktokFastRerouteAdminKeepsTargetWhenOnlyToggling(t *testing.T) {
	seedTiktokFastReroutePolicy(t)
	if _, _, _ = callTiktokFastRerouteAdmin(t, `{"enabled":true,"target":"sd-seedance-2.0"}`); t.Failed() {
		t.Fatal("seed enable failed")
	}

	recorder, _, saved := callTiktokFastRerouteAdmin(t, `{"enabled":false}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, false, saved.TiktokFastRerouteEnabled)
	assert.Equal(t, "sd-seedance-2.0", saved.TiktokFastRerouteTarget)

	recorder, _, saved = callTiktokFastRerouteAdmin(t, `{"enabled":true}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, true, saved.TiktokFastRerouteEnabled)
	assert.Equal(t, "sd-seedance-2.0", saved.TiktokFastRerouteTarget)
}

// 目标清空时开关归一为关：「开着但没目标」是永不生效的配置。
func TestTiktokFastRerouteAdminDisablesWhenTargetCleared(t *testing.T) {
	seedTiktokFastReroutePolicy(t)
	if _, _, _ = callTiktokFastRerouteAdmin(t, `{"enabled":true,"target":"sd-seedance-2.0mini"}`); t.Failed() {
		t.Fatal("seed enable failed")
	}

	recorder, _, saved := callTiktokFastRerouteAdmin(t, `{"target":""}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, false, saved.TiktokFastRerouteEnabled)
	assert.Equal(t, "", saved.TiktokFastRerouteTarget)
}

// 两个字段都没给 → 400，不改任何状态。
func TestTiktokFastRerouteAdminRequiresSomething(t *testing.T) {
	seedTiktokFastReroutePolicy(t)
	recorder, _, saved := callTiktokFastRerouteAdmin(t, `{}`)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Equal(t, false, saved.TiktokFastRerouteEnabled)
}
