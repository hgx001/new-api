package controller

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
)

func TestSeedance26FlashYouzanFallbackChain(t *testing.T) {
	origin := seedanceroute_setting.Seedance26FlashModel
	primary := seedanceroute_setting.Seedance26FlashYouzanPrimaryModel
	promo := seedanceroute_setting.Seedance26FlashYouzanPromoModel
	m1 := seedanceroute_setting.Seedance26FlashM1Model

	// 720P：z-seedance-2.6 → 有赞 720P 特惠 → MegaAI m1
	target, ok := seedance26FlashFallbackTarget(primary, origin, "720p")
	assert.True(t, ok)
	assert.Equal(t, promo, target)
	target, ok = seedance26FlashFallbackTarget(promo, origin, "720p")
	assert.True(t, ok)
	assert.Equal(t, m1, target)
	_, ok = seedance26FlashFallbackTarget(m1, origin, "720p")
	assert.False(t, ok)

	// 1080P：特惠档只卖 720P，直接落 m1，不降到特惠
	target, ok = seedance26FlashFallbackTarget(primary, origin, "1080p")
	assert.True(t, ok)
	assert.Equal(t, m1, target)

	// 直连 z-seedance-2.6 / promo（非 seedance-2.6-flash 改派单）不兜底
	_, ok = seedance26FlashFallbackTarget(primary, "", "720p")
	assert.False(t, ok)
	_, ok = seedance26FlashFallbackTarget(primary, "seedance2.5-特惠", "720p")
	assert.False(t, ok)

	// 明确拒单走兜底；未知/限流/断开不兜底（防重复受理）
	for _, code := range []int{400, 401, 422, 500, 502, 503} {
		target, ok = shouldFallbackTaskError(&dto.TaskError{StatusCode: code}, primary, origin)
		assert.False(t, ok, "without body context promo fallback is skipped")
	}
	for _, code := range []int{408, 425, 429, 499, 504, 524} {
		_, ok = shouldFallbackTaskError(&dto.TaskError{StatusCode: code}, primary, origin)
		assert.False(t, ok, "status %d must not fall back", code)
	}
}

func TestSeedance26FlashFallbackResolutionFromSize(t *testing.T) {
	// 线上失败单常见只传 size="720x1280" 而不传 resolution；
	// 兜底判档必须也能认出 720P，否则会跳过有赞特惠档直接换到更贵的 m1。
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"model":"z-seedance-2.6","size":"720x1280"}`, "720p"},
		{`{"model":"z-seedance-2.6","size":"1280x720"}`, "720p"},
		{`{"model":"z-seedance-2.6","size":"720P"}`, "720p"},
		{`{"model":"z-seedance-2.6","resolution":"1080P","size":"1920x1080"}`, "1080p"},
		{`{"model":"z-seedance-2.6"}`, ""},
	} {
		assert.Equal(t, tc.want, fallbackTaskResolution([]byte(tc.body)), tc.body)
	}
	assert.Equal(t, "720p", resolveFallbackTier("720x1280"))
	assert.Equal(t, "1080p", resolveFallbackTier("1920x1080"))
	assert.Equal(t, "", resolveFallbackTier("auto"))
}
