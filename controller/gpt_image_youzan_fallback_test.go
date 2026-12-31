package controller

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyGPTImageYouzanFallback(t *testing.T) {
	setup := func() (*gin.Context, *relaycommon.RelayInfo, *service.RetryParam) {
		c, _ := gin.CreateTestContext(nil)
		info := &relaycommon.RelayInfo{OriginModelName: "gpt-image-2.6-flare", ChannelMeta: &relaycommon.ChannelMeta{}}
		info.ChannelMeta.UpstreamModelName = "gpt-image-2.6-flare"
		retry := &service.RetryParam{Ctx: c, ModelName: "gpt-image-2.6-flare"}
		return c, info, retry
	}

	c, info, retry := setup()
	err := types.NewErrorWithStatusCode(assert.AnError, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	require.True(t, applyGPTImageYouzanFallback(c, info, retry, err))
	assert.Equal(t, "o-gpt-image-2.6-flare", retry.ModelName)
	assert.Equal(t, "o-gpt-image-2.6-flare", info.ChannelMeta.UpstreamModelName)
	assert.Equal(t, "gpt-image-2.6-flare", info.OriginModelName, "计费原点不变")
	assert.Equal(t, -1, retry.GetRetry(), "循环自增后恰为 0")
	assert.Equal(t, "gpt-image-2.6-flare", common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel))
	assert.False(t, applyGPTImageYouzanFallback(c, info, retry, err), "只能兜底一次")

	// 408/429/524 等提交结果未知或限流语义不兜底
	for _, code := range []int{408, 425, 429, 499, 504, 524} {
		c, info, retry := setup()
		assert.False(t, applyGPTImageYouzanFallback(c, info, retry,
			types.NewErrorWithStatusCode(assert.AnError, types.ErrorCodeDoRequestFailed, code)), "status=%d", code)
	}
	// 本地校验错不兜底
	c, info, retry = setup()
	assert.False(t, applyGPTImageYouzanFallback(c, info, retry,
		types.NewErrorWithStatusCode(assert.AnError, types.ErrorCodeInvalidRequest, http.StatusBadRequest,
			types.ErrOptionWithSkipRetry())))

	// 非 GPT 图片模型不触发
	c, info, retry = setup()
	info.OriginModelName = "gpt-image-2.6-sunburst"
	require.True(t, applyGPTImageYouzanFallback(c, info, retry,
		types.NewErrorWithStatusCode(assert.AnError, types.ErrorCodeDoRequestFailed, http.StatusBadGateway)))
	assert.Equal(t, "o-gpt-image-2.6-sunburst", retry.ModelName)
}
