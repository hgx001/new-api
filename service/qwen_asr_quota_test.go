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
	for _, tc := range []struct {
		name              string
		input, output     int
		ratio, completion float64
		quota             int
	}{
		{"qwen-audio-3.1-asr-flash", 78, 16, 0.8 / 7.3 / 2, 2.7 / 0.8, 7},
		{"qwen3-asr-flash", 100, 0, 0.0132 / 7.3 * 500, 0, 90},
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
