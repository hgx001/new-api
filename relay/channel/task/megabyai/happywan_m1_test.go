package megabyai

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 上游 MegaAI /pricing 每档 +¥0.05；基准价（480P）× SizeRatios 必须精确等于对外各档秒价。
func TestHappywanM1Pricing(t *testing.T) {
	const usdCNY = 7.3
	cases := []struct {
		model   string
		baseUSD float64
		ratios  map[string]float64
		wantCNY map[string]float64
	}{
		{
			model:   HappywanM1Model,
			baseUSD: 0.17 / usdCNY,
			ratios:  happywanM1SizeRatios,
			wantCNY: map[string]float64{"480p": 0.17, "720p": 0.20, "1080p": 0.52},
		},
		{
			model:   HappywanPrimeM1Model,
			baseUSD: 0.23 / usdCNY,
			ratios:  happywanPrimeM1SizeRatios,
			wantCNY: map[string]float64{"480p": 0.23, "720p": 0.31, "1080p": 0.74},
		},
	}
	for _, tc := range cases {
		caps := capabilityFor(tc.model)
		assert.Equal(t, happywanM1Resolutions, caps.Resolutions)
		assert.Equal(t, 50, caps.MaxImages)
		assert.Equal(t, 10, caps.MaxVideos)
		assert.Equal(t, 10, caps.MaxAudios)
		assert.Equal(t, 4, caps.MinSeconds)
		assert.Equal(t, 45, caps.MaxSeconds)
		assert.True(t, megabyaiUnifiedContractModels[tc.model])
		assert.True(t, megabyaiPerSecondModels[tc.model])
		assert.True(t, megabyaiRefVideoSecondsBilledModels[tc.model])
		assert.Equal(t, tc.model, megabyaiUpstreamModels[tc.model])
		for res, want := range tc.wantCNY {
			require.Contains(t, tc.ratios, res)
			assert.InDelta(t, want, tc.baseUSD*tc.ratios[res]*usdCNY, 1e-9, "%s %s", tc.model, res)
			assert.InDelta(t, want, caps.SizeRatios[res]*tc.baseUSD*usdCNY, 1e-9, "%s %s", tc.model, res)
		}
	}
}
