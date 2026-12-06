package youzanwan3

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wan3.0-video-px（2026-12-05 接入，2026-12-06 上架为独立商品）的契约照上游
// api.youzan666.vip/docs + /api/pricing：
//   - 时长 2–30 整数秒，缺省 5；
//   - 对外**固定 720P**（¥4.5/条），显式 480P / 1080P 由校验 400；
//   - 画幅 16:9 / 9:16 / 1:1 / 4:3 / 3:4 / **adaptive**，缺省 16:9；
//   - 素材 10 图 / 5 视频 / 5 音频、合计 20；**只支持首帧、不支持尾帧**；
//   - **按条计费**：ModelPrice ¥4.5/条（0.6164383561643836 USD），
//     size 倍率恒 1，与时长无关。
//
// 这组测试钉住六件容易回退的事：
//  1. 时长下界是 2 秒（不是 hk-wan3 的 4 秒、也不是标准版的 10 秒）；
//  2. 分辨率固定 720P：不传落 720P，显式 480P / 1080P 被 Validate 400；
//  3. 画幅认 adaptive（不是 hk / mw 的 auto）；
//  4. 尾帧必须拒、首帧必须放、参考音视频不能被老闸门拦掉；
//  5. 计费口径：直连按条（size=1、无 seconds），改派来的按源模型（seconds + size）；
//  6. 改派来的请求不做 px 的分辨率硬校验（特惠的 480P 升档语义保留）。

func TestWan30PxDurationBounds(t *testing.T) {
	cases := []struct {
		name    string
		req     relaycommon.TaskSubmitReq
		want    int
		wantRej bool
	}{
		{name: "未传默认 5 秒", req: relaycommon.TaskSubmitReq{Model: wan30PxModel}, want: 5},
		{name: "显式 2 秒合法（下界）", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 2}, want: 2},
		{name: "显式 3 秒合法（hk-wan3 会拒、px 不能拒）", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 3}, want: 3},
		{name: "显式 30 秒合法（上界）", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 30}, want: 30},
		{name: "低于 2 秒 400", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 1}, wantRej: true},
		{name: "高于 30 秒 400", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 31}, wantRej: true},
		{name: "seconds 字符串写法", req: relaycommon.TaskSubmitReq{Model: wan30PxModel, Seconds: "12"}, want: 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			taskErr := validateExplicitDurationForModel(tc.req)
			if tc.wantRej {
				require.NotNil(t, taskErr, "越界时长必须 400，不能夹紧")
				assert.Equal(t, 400, taskErr.StatusCode)
				return
			}
			require.Nil(t, taskErr)
			assert.Equal(t, tc.want, resolveDurationForModel(tc.req, tc.req.Model))
		})
	}
}

// TestWan30PxResolutionFixedTo720P 上架后只卖 720P：
// 不传 / 乱写落缺省 720P；显式 480P / 1080P 由 validateWan30PxExplicitResolution 400。
func TestWan30PxResolutionFixedTo720P(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"720P", "720P"},
		{"720p", "720P"},
		{"", "720P"},   // 缺省
		{"4K", "720P"}, // 不认的档位 → 缺省（显示层语义）
	}
	for _, tc := range cases {
		req := relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: tc.raw}
		assert.Equal(t, tc.want, resolveResolutionForModel(req, req.Model), "resolution=%q", tc.raw)
	}
}

// TestWan30PxExplicitOtherResolutionRejected 直连 px 显式要 480P / 1080P
// 必须 400：固定档商品「传了别的档还给片」等于价格口径失控。
func TestWan30PxExplicitOtherResolutionRejected(t *testing.T) {
	cases := []struct {
		name  string
		req   relaycommon.TaskSubmitReq
		meta  map[string]interface{}
		valid bool
	}{
		{
			name:  "显式 480P 拒",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: "480P"},
			valid: false,
		},
		{
			name:  "显式 1080P 拒（metadata 写法同拒）",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: "1080p"},
			valid: false,
		},
		{
			name:  "metadata 里藏 1080P 同样拒",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Metadata: map[string]interface{}{"resolution": "1080P"}},
			valid: false,
		},
		{
			name:  "显式 720P 放行",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: "720P"},
			valid: true,
		},
		{
			name:  "不传分辨率放行（落缺省 720P）",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel},
			valid: true,
		},
		{
			name:  "乱写（4K）不拦：resolve 落缺省 720P，与全站口径一致",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: "4K"},
			valid: true,
		},
		{
			name:  "改派来的请求不拦（特惠的 480P 升档语义保留）",
			req:   relaycommon.TaskSubmitReq{Model: wan30PxModel, Resolution: "480P"},
			valid: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var info *relaycommon.RelayInfo
			if tc.name == "改派来的请求不拦（特惠的 480P 升档语义保留）" {
				info = &relaycommon.RelayInfo{RouteOriginModel: "seedance2.5-特惠"}
			}
			taskErr := validateWan30PxExplicitResolution(tc.req, info)
			if tc.valid {
				assert.Nil(t, taskErr)
			} else {
				require.NotNil(t, taskErr, "必须 400")
				assert.Equal(t, 400, taskErr.StatusCode)
			}
		})
	}
}

// TestWan30PxRatioWhitelist 认 adaptive、不认 auto / 21:9；
// 非法写法回退 16:9 而不是 400（画幅不是计费硬参数）。
func TestWan30PxRatioWhitelist(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"16:9", "16:9"},
		{"9:16", "9:16"},
		{"1:1", "1:1"},
		{"4:3", "4:3"},
		{"3:4", "3:4"},
		{"adaptive", "adaptive"},
		{"auto", "16:9"}, // hk-wan3 / mw 的写法，px 不认
		{"21:9", "16:9"},
		{"", "16:9"},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, resolveRatio(relaycommon.TaskSubmitReq{Model: wan30PxModel, Ratio: tc.raw}), "ratio=%q", tc.raw)
	}
}

// TestWan30PxMediaContract px 支持参考图/视频/音频与**首帧**，但不支持尾帧。
func TestWan30PxMediaContract(t *testing.T) {
	image := relaycommon.TaskMedia{Type: "reference_image", URL: "https://example.com/a.jpg"}
	video := relaycommon.TaskMedia{Type: "reference_video", URL: "https://example.com/a.mp4"}
	audio := relaycommon.TaskMedia{Type: "reference_audio", URL: "https://example.com/a.mp3"}
	first := relaycommon.TaskMedia{Type: "first_frame", URL: "https://example.com/f.jpg"}
	last := relaycommon.TaskMedia{Type: "last_frame", URL: "https://example.com/l.jpg"}

	require.NoError(t, validateMedia([]relaycommon.TaskMedia{image, video, audio}, wan30PxModel),
		"px 支持参考视频/音频，不能被标准版的老闸门拦掉")
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{first}, wan30PxModel),
		"px 支持首帧")
	require.NoError(t, validateMedia([]relaycommon.TaskMedia{first, image}, wan30PxModel),
		"文档没写首帧与参考素材互斥，不拦（不确定就不拦）")

	require.Error(t, validateMedia([]relaycommon.TaskMedia{last}, wan30PxModel),
		"px 不支持尾帧，必须本地 400")
	require.Error(t, validateMedia([]relaycommon.TaskMedia{first, last}, wan30PxModel),
		"带尾帧的组合同样拒绝")
	require.Error(t, validateMedia([]relaycommon.TaskMedia{first, first}, wan30PxModel),
		"首帧只能一张")
}

// TestWan30PxRequestBodyShape 锁定 seconds 整数 + 小写 resolution + ratio + audio。
func TestWan30PxRequestBodyShape(t *testing.T) {
	body, err := (&TaskAdaptor{}).buildRequestBody(relaycommon.TaskSubmitReq{
		Model:      wan30PxModel,
		Prompt:     "雨夜霓虹街道，镜头缓慢推进",
		Seconds:    "6",
		Resolution: "720P",
		Ratio:      "9:16",
		Images:     []string{"https://example.com/a.jpg"},
	})
	require.NoError(t, err)

	var parsed map[string]interface{}
	require.NoError(t, common.Unmarshal(body, &parsed))
	assert.Equal(t, wan30PxModel, parsed["model"], "公开名 == 上游 ID")
	assert.Equal(t, "720p", parsed["resolution"], "分辨率按文档示例下发小写")
	assert.Equal(t, "9:16", parsed["ratio"])
	assert.Equal(t, float64(6), parsed["seconds"], "seconds 下发整数")
	assert.Equal(t, true, parsed["audio"], "成片音轨显式开（业务口径必须有声）")
	assert.NotContains(t, parsed, "duration", "只发一个时长字段，避免 seconds/duration 不一致")
	assert.NotContains(t, parsed, "size", "px 不接受 size")
	require.NotNil(t, parsed["media"])
}

// TestWan30PxBillingIsPerCall 直连 px 时按条计费：只报 size 倍率（固定 720P → 恒 1），
// **绝不带 seconds** —— 带了会把 ¥4.5 一条乘成 ¥4.5×秒数。
func TestWan30PxBillingIsPerCall(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	billing := func(req relaycommon.TaskSubmitReq) map[string]float64 {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", req)
		return adaptor.EstimateBilling(c, &relaycommon.RelayInfo{OriginModelName: wan30PxModel})
	}

	got := billing(relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 10})
	assert.InDelta(t, 1.0, got["size"], 1e-9, "固定 720P 单档 → 倍率恒 1")
	assert.NotContains(t, got, "seconds", "按条计费不能带秒数")

	got = billing(relaycommon.TaskSubmitReq{Model: wan30PxModel, Duration: 10, Resolution: "720P"})
	assert.InDelta(t, 1.0, got["size"], 1e-6)
	assert.NotContains(t, got, "seconds")
}

// TestWan30PxBillingFromRoutedRequestKeepsSourceSeconds 是本轮最关键的一条：
// 促销族常驻改派到 px 后，请求体里的 model 已是 px，而客户买的是
// seedance2.5-特惠（按秒 ¥0.20/秒）。此时必须回到**源模型口径**，
// 把客户请求的秒数补进 seconds —— 否则 30 秒的 ¥6 单会被算成一条固定价。
func TestWan30PxBillingFromRoutedRequestKeepsSourceSeconds(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adaptor := &TaskAdaptor{}

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	// 路由层改写后的请求体：model=px、resolution 钉成 720P、seconds=客户请求值
	c.Set("task_request", relaycommon.TaskSubmitReq{
		Model:      wan30PxModel,
		Duration:   30,
		Resolution: "720P",
	})
	got := adaptor.EstimateBilling(c, &relaycommon.RelayInfo{
		OriginModelName:  wan30PxModel,
		RouteOriginModel: "seedance2.5-特惠",
	})

	assert.InDelta(t, 30, got["seconds"], 1e-9, "改派来的请求必须按客户请求的秒数计费")
	assert.InDelta(t, 1.0, got["size"], 1e-9, "倍率按源模型 720P（特惠 = 1.0），不是 px 的按条倍率")
}

// TestWan30PxUpstreamIdentity 公开名 == 上游 ID，不能被别名映射吃掉。
func TestWan30PxUpstreamIdentity(t *testing.T) {
	upstream, err := upstreamModelFor(wan30PxModel)
	require.NoError(t, err)
	assert.Equal(t, wan30PxModel, upstream)
}

// TestWan30PxNotPromoAlias 锁定 px 不会落进促销族的 mw 分支：
// 促销族直连仍走 mw-sd2.5-flash 契约，px 是它自己的商品。
func TestWan30PxNotPromoAlias(t *testing.T) {
	assert.False(t, isPromoFamilyModel(wan30PxModel))
	assert.False(t, isPromoResidentMw(wan30PxModel))
	assert.True(t, isWan30PxModel(wan30PxModel))
}
