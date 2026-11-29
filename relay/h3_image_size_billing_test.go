package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// h3-image 两档计费（2026-11-13 用户定稿，同日追加 3840×2160）：
//   - 普通尺寸 ¥0.05/张（基础 ModelPrice 不变）
//   - 只有**显式**传 size=4k、4096x4096 或 3840x2160 才按 4K 档 ¥0.10/张
//   - 其余一律普通档，包括 4096x2160、2160x3840、2k / 1k token
//
// 最危险的不是「漏收」，是「收了 4K 的钱却出 2K 的图」：GPU 网关的
// resolve_size() 不认识 "4k" token，也不认中文乘号 "×"，会静默退回默认
// 2048x2048。所以命中 4K 档时必须在转发前把 size 归一化成网关认识的
// ASCII 裸数字尺寸。

func TestIsH3Image4KSize(t *testing.T) {
	for _, size := range []string{
		"4k", "4K", " 4k ",
		"4096x4096", "4096X4096", "4096×4096",
		"3840x2160", "3840X2160", "3840×2160", " 3840×2160 ",
	} {
		assert.Truef(t, isH3Image4KSize(size), "size=%q 应命中 4K 档", size)
	}
	for _, size := range []string{
		"", "1k", "2k", "1024x1024", "2048x2048",
		"16:9", "4096x2160", "2160x3840", "4k-ultra", "4096x4097",
	} {
		assert.Falsef(t, isH3Image4KSize(size), "size=%q 不该命中 4K 档（仅显式 4K 参数）", size)
	}
}

// "4k" 是 token，网关不认，统一换成 4096x4096。
func TestPrepareH3ImageSizeNormalizes4KToken(t *testing.T) {
	for _, size := range []string{"4k", "4K", " 4k "} {
		got, is4K := prepareH3ImageSize("h3-image", size)
		assert.True(t, is4K, "size=%q 应命中 4K 档", size)
		assert.Equal(t, "4096x4096", got,
			"size=%q 必须归一化成网关认识的裸数字尺寸，否则客户付 4K 的钱拿 2K 的图", size)
	}
}

// 显式像素尺寸必须保住宽高比：3840x2160 是 16:9，硬改成 4096x4096 会压变形。
func TestPrepareH3ImageSizeKeepsExplicit4KPixels(t *testing.T) {
	cases := map[string]string{
		"3840x2160":   "3840x2160",
		"3840X2160":   "3840x2160",
		"3840×2160":   "3840x2160",
		" 3840×2160 ": "3840x2160",
		"4096x4096":   "4096x4096",
		"4096×4096":   "4096x4096",
	}
	for in, want := range cases {
		got, is4K := prepareH3ImageSize("h3-image", in)
		assert.Truef(t, is4K, "size=%q 应命中 4K 档", in)
		assert.Equalf(t, want, got, "size=%q 归一化后应保留宽高比", in)
	}
}

func TestPrepareH3ImageSizeLeavesNormalRequestsAlone(t *testing.T) {
	for _, size := range []string{"", "1024x1024", "2048x2048", "1:1", "2160x3840"} {
		got, is4K := prepareH3ImageSize("h3-image", size)
		assert.False(t, is4K, "size=%q 不该命中 4K 档", size)
		assert.Equal(t, size, got, "普通档 size 必须原样透传")
	}
}

// 守卫：这段逻辑只服务于 h3-image。别的图片模型传 "4k" 不能被改写，
// 也不能被误判成 4K 加价（gpt-image / qwen / seedream 各有自己的价表）。
func TestPrepareH3ImageSizeDoesNotTouchOtherModels(t *testing.T) {
	for _, model := range []string{
		"gpt-image-2.5-官方", "dall-e-3", "Nano Banana Pro",
		"qwen_image_21", "h3-image-v2", "",
	} {
		got, is4K := prepareH3ImageSize(model, "4k")
		assert.False(t, is4K, "model=%q 不该命中 h3-image 的 4K 档", model)
		assert.Equal(t, "4k", got, "model=%q 的 size 不能被改写", model)
	}
	got, is4K := prepareH3ImageSize("gpt-image-2.5-官方", "3840x2160")
	assert.False(t, is4K)
	assert.Equal(t, "3840x2160", got)
}

func TestApplyH3Image4KBilling(t *testing.T) {
	t.Run("按次价 + 4K → 2 倍", func(t *testing.T) {
		info := &relaycommon.RelayInfo{PriceData: types.PriceData{UsePrice: true}}
		applyH3Image4KBilling(info, true)
		require.Contains(t, info.PriceData.OtherRatios, h3Image4KRatioKey)
		assert.Equal(t, 2.0, info.PriceData.OtherRatios[h3Image4KRatioKey])
	})

	t.Run("按次价 + 普通档 → 不额外加价", func(t *testing.T) {
		info := &relaycommon.RelayInfo{PriceData: types.PriceData{UsePrice: true}}
		applyH3Image4KBilling(info, false)
		assert.NotContains(t, info.PriceData.OtherRatios, h3Image4KRatioKey)
	})

	t.Run("非按次价 → 不加价，避免把倍率乘进按量计费", func(t *testing.T) {
		info := &relaycommon.RelayInfo{PriceData: types.PriceData{UsePrice: false}}
		applyH3Image4KBilling(info, true)
		assert.NotContains(t, info.PriceData.OtherRatios, h3Image4KRatioKey)
	})
}

// n 倍率与 4K 倍率必须共存：service/text_quota.go 会遍历 OtherRatios 逐个相乘，
// n=2 且 4K 应扣 2 × 2 = 4 倍（¥0.20），任何一个被覆盖都会少收钱。
func TestH3Image4KBillingCoexistsWithNRatio(t *testing.T) {
	info := &relaycommon.RelayInfo{PriceData: types.PriceData{UsePrice: true}}
	info.PriceData.AddOtherRatio("n", 2)
	applyH3Image4KBilling(info, true)

	require.Equal(t, 2.0, info.PriceData.OtherRatios["n"])
	require.Equal(t, 2.0, info.PriceData.OtherRatios[h3Image4KRatioKey])
	product := 1.0
	for _, r := range info.PriceData.OtherRatios {
		product *= r
	}
	assert.Equal(t, 4.0, product)
}

// h3-image 的尺寸与张数必须按上游真实能力校验（2026-11-29 真机）：
//   - n=2 上游只返回 1 张，按次价也只扣 1 次 → 客户以为拿了两张，必须显式失败；
//   - size=5000x5000 被受理并真出了 4992x4992（27MB），越过 4096 上限。
//
// 两个都是「静默少给/静默放大」，属于不能悄悄换档的范畴，所以本地 400。
func TestValidateH3ImageRequest(t *testing.T) {
	u := func(v uint) *uint { return &v }

	cases := []struct {
		name    string
		model   string
		n       *uint
		size    string
		wantErr bool
	}{
		{name: "普通尺寸 n=1", model: "h3-image", n: u(1), size: "2048x2048"},
		{name: "未传 n", model: "h3-image", size: "2048x2048"},
		{name: "4K 档合法", model: "h3-image", n: u(1), size: "4096x4096"},
		{name: "4k token 合法", model: "h3-image", n: u(1), size: "4k"},
		{name: "16:9 4K 合法", model: "h3-image", n: u(1), size: "3840x2160"},
		{name: "n=2 必须拒", model: "h3-image", n: u(2), size: "2048x2048", wantErr: true},
		{name: "n=4 必须拒", model: "h3-image", n: u(4), size: "1024x1024", wantErr: true},
		{name: "超 4096 必须拒", model: "h3-image", n: u(1), size: "5000x5000", wantErr: true},
		{name: "单边超限必须拒", model: "h3-image", n: u(1), size: "4096x5000", wantErr: true},
		// 认不出的写法不改写、也不假装校验过，交给上游。
		{name: "无法解析的 size 不拦", model: "h3-image", n: u(1), size: "auto"},
		// 别的模型完全不受影响。
		{name: "其它模型的 n=4 不拦", model: "gpt-image-2.6-flare", n: u(4), size: "5000x5000"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := &dto.ImageRequest{Model: tc.model, N: tc.n, Size: tc.size}
			err := validateH3ImageRequest(tc.model, req)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestParseH3ImageSize(t *testing.T) {
	cases := []struct {
		size string
		w, h int
		ok   bool
	}{
		{"2048x2048", 2048, 2048, true},
		{"3840x2160", 3840, 2160, true},
		{"1k", 1024, 1024, true},
		{"2k", 2048, 2048, true},
		{"4k", 4096, 4096, true},
		{"auto", 0, 0, false},
		{"2048", 0, 0, false},
		{"0x100", 0, 0, false},
	}
	for _, tc := range cases {
		w, h, ok := parseH3ImageSize(tc.size)
		require.Equal(t, tc.ok, ok, "size=%q", tc.size)
		if tc.ok {
			require.Equal(t, tc.w, w, "size=%q width", tc.size)
			require.Equal(t, tc.h, h, "size=%q height", tc.size)
		}
	}
}
