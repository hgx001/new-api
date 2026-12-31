package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// gptImageYouzanFallbackModels 是「对客 GPT 图片模型 → 有赞兜底上游模型」映射。
// 只换执行渠道与上游模型名，OriginModelName 与 PriceData 仍锁对客模型，
// 所以兜底命中后的扣费与展示价不变（用户 2026-12-31 口径）。
var gptImageYouzanFallbackModels = map[string]string{
	"gpt-image-2.6-flare":    "o-gpt-image-2.6-flare",
	"gpt-image-2.6-sunburst": "o-gpt-image-2.6-sunburst",
}

const gptImageFallbackUsedKey = "gpt_image_youzan_fallback_used"

// gptImageDefiniteFailure 只认「明确未受理」的失败：
// 排除本地校验错与 408/425/429/499/504/524（提交结果未知或限流语义）。
func gptImageDefiniteFailure(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) {
		return false
	}
	switch err.StatusCode {
	case http.StatusRequestTimeout, 425, http.StatusTooManyRequests, 499,
		http.StatusGatewayTimeout, 524:
		return false
	}
	return err.StatusCode >= http.StatusBadRequest && err.StatusCode < 600
}

// applyGPTImageYouzanFallback 在主链路明确失败后把本次重试切到有赞 GPT 图片兜底渠道。
// 只触发一次；不重发已受理任务，也不触碰已预扣的费用口径。
func applyGPTImageYouzanFallback(c *gin.Context, info *relaycommon.RelayInfo,
	retryParam *service.RetryParam, apiErr *types.NewAPIError) bool {
	if c == nil || info == nil || retryParam == nil || !gptImageDefiniteFailure(apiErr) {
		return false
	}
	if _, used := c.Get(gptImageFallbackUsedKey); used {
		return false
	}
	target, ok := gptImageYouzanFallbackModels[info.OriginModelName]
	if !ok {
		return false
	}
	c.Set(gptImageFallbackUsedKey, true)
	retryParam.ModelName = target
	retryParam.SetRetry(-1) // for 循环尾的自增会把它归零，只给兜底一次机会
	if info.ChannelMeta != nil {
		info.ChannelMeta.UpstreamModelName = target
	}
	common.SetContextKey(c, constant.ContextKeyRouteOriginModel, info.OriginModelName)
	return true
}
