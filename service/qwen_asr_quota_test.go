package service

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestQwenASRChargesExpectedQuota(t *testing.T) {
	// Price=7.3 CNY/USD; 500000 quota/USD. The upstream fixture is the
	// verified six-second response, and final quota rounds to whole units.
	// 2026-12-09 用户决定：公开名统一为 qwen3-asr-flash（渠道 model_mapping 转
	// 上游 qwen-audio-3.1-asr-flash），计费沿用 qwen3-asr-flash 的价
	// （ModelRatio 0.0132/7.3*500 = ¥13.2/百万输入 Token，CompletionRatio=0
	// → 输出 token 不计费）。下面的输入/输出 token 取自 3.1 上游对同一段
	// 音频的真实回执（290.124s → pt=3750 / ct=946）。
	for _, tc := range []struct {
		name              string
		input, output     int
		ratio, completion float64
		quota             int
	}{
		{"qwen3-asr-flash", 3750, 946, 0.0132 / 7.3 * 500, 0, 3390},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			info := &relaycommon.RelayInfo{OriginModelName: tc.name, StartTime: time.Now(), PriceData: types.PriceData{ModelRatio: tc.ratio, CompletionRatio: tc.completion, GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1}}}
			usage := &dto.Usage{PromptTokens: tc.input, CompletionTokens: tc.output, TotalTokens: tc.input + tc.output}
			summary := calculateTextQuotaSummary(ctx, info, usage)
			assert.Equal(t, tc.quota, summary.Quota)
		})
	}
}
