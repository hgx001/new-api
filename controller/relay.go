package controller

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/task/manwu"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	if strings.Contains(c.Request.URL.Path, "embed") {
		err = relay.GeminiEmbeddingHandler(c, info)
	} else {
		err = relay.GeminiHelper(c, info)
	}
	return err
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {

	requestId := c.GetString(common.RequestIdKey)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		ws          *websocket.Conn
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
			return
		}
		defer ws.Close()
	}

	defer func() {
		if newAPIError != nil {
			logger.LogError(c, fmt.Sprintf("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			newAPIError.SetMessage(common.MessageWithRequestId(newAPIError.Error(), requestId))
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, newAPIError.ToOpenAIError())
			case types.RelayFormatClaude:
				c.JSON(newAPIError.StatusCode, gin.H{
					"type":  "error",
					"error": newAPIError.ToClaudeError(),
				})
			default:
				c.JSON(newAPIError.StatusCode, gin.H{
					"error": newAPIError.ToOpenAIError(),
				})
			}
		}
	}()

	request, err := helper.GetAndValidateRequest(c, relayFormat)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest)
		}
		return
	}

	relayInfo, err := relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}

	needSensitiveCheck := setting.ShouldCheckPromptSensitive()
	needCountToken := constant.CountToken
	// Avoid building huge CombineText (strings.Join) when token counting and sensitive check are both disabled.
	var meta *types.TokenCountMeta
	if needSensitiveCheck || needCountToken {
		meta = request.GetTokenCountMeta()
	} else {
		meta = fastTokenCountMetaForPricing(request)
	}

	if needSensitiveCheck && meta != nil {
		contains, words := service.CheckSensitiveText(meta.CombineText)
		if contains {
			logger.LogWarn(c, fmt.Sprintf("user sensitive words detected: %s", strings.Join(words, ", ")))
			newAPIError = types.NewError(err, types.ErrorCodeSensitiveWordsDetected)
			return
		}
	}

	tokens, err := service.EstimateRequestToken(c, meta, relayInfo)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeCountTokenFailed)
		return
	}

	relayInfo.SetEstimatePromptTokens(tokens)

	priceData, err := helper.ModelPriceHelper(c, relayInfo, tokens, meta)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest))
		return
	}

	// common.SetContextKey(c, constant.ContextKeyTokenCountMeta, meta)

	if priceData.FreeModel {
		logger.LogInfo(c, fmt.Sprintf("模型 %s 免费，跳过预扣费", relayInfo.OriginModelName))
	} else {
		newAPIError = service.PreConsumeBilling(c, priceData.QuotaToPreConsume, relayInfo)
		if newAPIError != nil {
			return
		}
	}

	defer func() {
		// Only return quota if downstream failed and quota was actually pre-consumed
		if newAPIError != nil {
			newAPIError = service.NormalizeViolationFeeError(newAPIError)
			if relayInfo.Billing != nil {
				relayInfo.Billing.Refund(c)
			}
			service.ChargeViolationFeeIfNeeded(c, relayInfo, newAPIError)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		relayInfo.RetryIndex = retryParam.GetRetry()
		channel, channelErr := getChannel(c, relayInfo, retryParam)
		if channelErr != nil {
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			break
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		switch relayFormat {
		case types.RelayFormatOpenAIRealtime:
			newAPIError = relay.WssHelper(c, relayInfo)
		case types.RelayFormatClaude:
			newAPIError = relay.ClaudeHelper(c, relayInfo)
		case types.RelayFormatGemini:
			newAPIError = geminiRelayHandler(c, relayInfo)
		default:
			newAPIError = relayHandler(c, relayInfo)
		}

		if newAPIError == nil {
			relayInfo.LastError = nil
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		processChannelError(c, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError)

		if applyGPTImageYouzanFallback(c, relayInfo, retryParam, newAPIError) {
			continue
		}

		if !shouldRetry(c, newAPIError, common.RetryTimes-retryParam.GetRetry()) {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
	if newAPIError != nil {
		gopool.Go(func() {
			perfmetrics.RecordRelaySample(relayInfo, false, 0)
		})
	}
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol TODO add other protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam) (*model.Channel, *types.NewAPIError) {
	if info.ChannelMeta == nil {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		return &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}, nil
	}
	channel, selectGroup, err := service.CacheGetRandomSatisfiedChannel(retryParam)

	info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)

	if err != nil {
		return nil, types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, info.OriginModelName, err.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if channel == nil {
		return nil, types.NewError(fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, info.OriginModelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, info.OriginModelName)
	if newAPIError != nil {
		return nil, newAPIError
	}
	return channel, nil
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if openaiErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return operation_setting.ShouldRetryByStatusCode(code)
}

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError) {
	logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.Error())))
	// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
	// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
	if service.ShouldDisableChannel(err) && channelError.AutoBan {
		gopool.Go(func() {
			service.DisableChannel(channelError, err.ErrorWithStatusCode())
		})
	}

	if constant.ErrorLogEnabled && types.IsRecordErrorLog(err) {
		// 保存错误日志到mysql中
		userId := c.GetInt("id")
		tokenName := c.GetString("token_name")
		modelName := c.GetString("original_model")
		tokenId := c.GetInt("token_id")
		userGroup := c.GetString("group")
		channelId := c.GetInt("channel_id")
		other := make(map[string]interface{})
		if c.Request != nil && c.Request.URL != nil {
			other["request_path"] = c.Request.URL.Path
		}
		// 客户原始请求参数摘要：错误日志同样需要看到「他到底传了什么」，
		// 否则 422/502 只能靠猜（例如参考视频是否真的存在、时长多少）。
		if requestParams := relaycommon.GetTaskRequestParams(c); len(requestParams) > 0 {
			other["request_params"] = requestParams
		}
		// 条件路由改派过：日志的 model_name 用**用户请求的源模型**，
		// 实际执行的目标模型放进 other（管理员可见、客户侧由 formatUserLogs 抹掉）。
		// 否则客户在错误日志里看到「调 A 报 B 的错」，等于暴露改派本身。
		if routeOrigin := common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel); routeOrigin != "" {
			other["route_target_model"] = modelName
			modelName = routeOrigin
		}
		other["error_type"] = err.GetErrorType()
		other["error_code"] = err.GetErrorCode()
		other["status_code"] = err.StatusCode
		other["channel_id"] = channelId
		other["channel_name"] = c.GetString("channel_name")
		other["channel_type"] = c.GetInt("channel_type")
		adminInfo := make(map[string]interface{})
		adminInfo["use_channel"] = c.GetStringSlice("use_channel")
		isMultiKey := common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey)
		if isMultiKey {
			adminInfo["is_multi_key"] = true
			adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
		}
		service.AppendChannelAffinityAdminInfo(c, adminInfo)
		other["admin_info"] = adminInfo
		startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
		if startTime.IsZero() {
			startTime = time.Now()
		}
		useTimeSeconds := int(time.Since(startTime).Seconds())
		model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), userGroup, other)
	}

}

func RelayMidjourney(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", err.Error()),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *dto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	case relayconstant.RelayModeSwapFace:
		mjErr = relay.RelaySwapFace(c, relayInfo)
	default:
		mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = "当前分组负载已饱和，请稍后再试，或升级账户以提升服务质量。"
			statusCode = http.StatusTooManyRequests
		}
		c.JSON(statusCode, gin.H{
			"description": fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, fmt.Sprintf("relay error (channel #%d, status code %d): %s", channelId, statusCode, fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)))
	}
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

func RelayTask(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, &dto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}

	if taskErr := relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskError(c, taskErr)
		return
	}

	var result *relay.TaskSubmitResult
	var taskErr *dto.TaskError
	defer func() {
		if taskErr != nil && relayInfo.Billing != nil {
			relayInfo.Billing.Refund(c)
		}
	}()

	retryParam := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  relayInfo.TokenGroup,
		ModelName:   relayInfo.OriginModelName,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}

	// 任务提交失败兜底（2026-12-20 用户口径）：2.5 特惠改派到 z-seedance-2.6 的
	// 请求确定未受理地失败后，整轮换渠道/adaptor 重发一次到 seedance-2.6-m3。
	// 成功时才覆盖 result / 清掉 taskErr；失败会恢复首轮状态，继续原有重试判定。
	fallbackUsed := false
	fallbackApplied := false

	for ; retryParam.GetRetry() <= common.RetryTimes; retryParam.IncreaseRetry() {
		var channel *model.Channel

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			channel = lockedCh
			if retryParam.GetRetry() > 0 {
				if setupErr := middleware.SetupContextForSelectedChannel(c, channel, relayInfo.OriginModelName); setupErr != nil {
					taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
					break
				}
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam)
			if channelErr != nil {
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", http.StatusInternalServerError)
				break
			}
		}

		addUsedChannel(c, channel.Id)
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		c.Request.Body = io.NopCloser(bodyStorage)

		result, taskErr = relay.RelayTaskSubmit(c, relayInfo)
		if taskErr == nil {
			break
		}

		if !taskErr.LocalError {
			processChannelError(c,
				*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
					common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
				types.NewOpenAIError(taskErr.Error, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode))
		}

		if !fallbackUsed {
			if _, eligible := shouldFallbackTaskErrorWithContext(c, taskErr, relayInfo.OriginModelName, relayInfo.RouteOriginModel); eligible {
				fallbackUsed = true
				if fallbackResult, ok := tryTaskSubmitFallback(c, relayInfo, taskErr); ok {
					result = fallbackResult
					taskErr = nil
					fallbackApplied = true
					break
				}
			}
		}

		if !shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry()) {
			break
		}
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := fmt.Sprintf("重试：%s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	// ── 成功：结算 + 日志 + 插入任务 ──
	if taskErr == nil {
		if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
			common.SysError("settle task billing error: " + settleErr.Error())
		}
		service.LogTaskConsumption(c, relayInfo)

		task := model.InitTask(result.Platform, relayInfo)
		task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
		task.PrivateData.BillingSource = relayInfo.BillingSource
		task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
		task.PrivateData.TokenId = relayInfo.TokenId
		task.PrivateData.NodeName = common.NodeName
		task.PrivateData.BillingContext = &model.TaskBillingContext{
			ModelPrice:      relayInfo.PriceData.ModelPrice,
			GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
			ModelRatio:      relayInfo.PriceData.ModelRatio,
			OtherRatios:     relayInfo.PriceData.OtherRatios,
			OriginModelName: relayInfo.OriginModelName,
			// 按次判定用**客户请求的源模型**：改派后计费仍按源模型的按秒价走，
			// 不能因为目标链路是按次模型就把差额结算一并关掉。
			//
			// ⚠️ 判据与计费链同源（constant.IsTaskPerCallModel）：
			//   - 能力组按次成员（seedance2.5-活动 等）：显式按次档，
			//     即使生产漏配 ModelPrice 导致 UsePrice=false，也必须跳过差额结算；
			//   - TASK_PRICE_PATCH 命中的模型：站内既有的按次先例（sora 等）。
			//
			// UsePrice 那半边保留不动：它覆盖的是「配了 ModelPrice 的任务」，
			// 母本（按秒）也命中它 —— 那是既有行为，本次不动，避免少收/多收。
			PerCallBilling: constant.IsTaskPerCallModel(relayInfo.BillingModelName()) || relayInfo.PriceData.UsePrice,
		}
		task.Quota = result.Quota
		task.Data = result.TaskData
		task.Action = relayInfo.Action
		if insertErr := task.Insert(); insertErr != nil {
			common.SysError("insert task error: " + insertErr.Error())
		} else {
			// 提交快照落库：tasks 表只存最终状态，事后追查「这次请求带了什么」
			// （尤其参考图到底有没有发出去）只能靠这条记录。
			model.AddTaskLog(task.TaskID, result.UpstreamTaskID,
				model.TaskLogStageSubmit, model.TaskLogLevelInfo,
				"task submitted", buildTaskSubmitSnapshot(c, relayInfo, result.Quota))
			if fallbackApplied {
				// 兜底来源/目标按**本次实际发生的**那一次填（两套兜底见
				// shouldFallbackTaskError 的注释：特惠→z-2.6→m3 与
				// seedance-2.0fast→m1）。写死成某一套会让另一套的日志说假话。
				model.AddTaskLog(task.TaskID, result.UpstreamTaskID,
					model.TaskLogStageSubmit, model.TaskLogLevelInfo,
					fmt.Sprintf("task submit fallback: %s -> %s",
						relayInfo.RouteOriginModel, relayInfo.OriginModelName),
					map[string]any{
						"fallback_from": relayInfo.RouteOriginModel,
						"fallback_to":   relayInfo.OriginModelName,
						"route_origin":  relayInfo.RouteOriginModel,
					})
			}
		}

		// 豆包链路接单计数（2026-11-13 老板定）。
		//
		// 打在**受理成功之后**：任务已经落库 = 上游真接下了这一单 = 额度真被消耗。
		// 打在请求进来时会把校验失败、渠道不可用、被上游拒绝的请求也算进去，
		// 额度白扣，运营看到「才接 2 单就关了」却找不到是哪两单。
		//
		// 判据用 relayInfo.OriginModelName（= **实际执行**的模型）：
		// 改派到豆包的请求，客户买的是 seedance2.5-特惠，实际跑的是 seedance-2-5 ——
		// 只有按实际执行的模型判定，才知道这一单是否消耗了豆包额度。
		//
		// ⚠️ 未配上限时这一步是零开销（不计数、不写库），见 service 层的早退。
		service.ObserveDoubaoLinkAccepted(relayInfo.OriginModelName)

		// kivo 改派的每日条数计数（2026-12-04 用户需求）。
		//
		// 同样打在任务落库之后：这条配额管的是「今天往豆包送了多少条 kivo」，
		// 送的定义是「上游真接下了」—— 本地校验失败（如空 prompt 400）、
		// 目标无渠道、被上游拒绝的单都不该扣运营的额度。
		//
		// 标记由 middleware/seedance25_manual_route.go 在改写成功后写入：
		// 那里才知道这条请求是不是 kivo 改派（促销族的改派不占这个额度）。
		if isKivoSeedance25Rerouted(c) {
			service.ObserveKivoSeedance25Accepted()
		}

		// T3-flash / T5 改派的每日条数计数（2026-12-06 用户需求）。
		//
		// 与 kivo 同口径、各算各的额度：标记由 middleware/seedance25_manual_route.go
		// 在改写成功后写入，计数只有在这里（任务落库之后）才发生 ——
		// 「送了」= 上游真接下了，本地 400 与被上游拒绝的单不扣运营额度。
		if isT3T5Seedance25Rerouted(c) {
			service.ObserveT3T5Seedance25Accepted()
		}
	}

	if taskErr != nil {
		// 失败也留一条：重试会换 channel 再来一次，只有这里能看出
		// 「哪几次尝试、分别死在哪个渠道、上游原文是什么」。
		//
		// 校验阶段（例如参考图不可用）就失败时还没有公开 task id，
		// 用 request id 兜底 —— 否则这类 400 在库里完全没有痕迹。
		logTaskId := relayInfo.PublicTaskID
		if logTaskId == "" {
			if requestId := c.GetString(common.RequestIdKey); requestId != "" {
				logTaskId = "req:" + requestId
			}
		}
		model.AddTaskLog(logTaskId, "",
			model.TaskLogStageSubmit, model.TaskLogLevelError,
			taskErr.Message, map[string]any{
				"status_code":     taskErr.StatusCode,
				"error_code":      taskErr.Code,
				"local_error":     taskErr.LocalError,
				"channel_id":      relayInfo.ChannelId,
				"channel_type":    channelTypeOf(relayInfo),
				"model":           relayInfo.OriginModelName,
				"attempt":         len(c.GetStringSlice("use_channel")),
				"task_id_missing": relayInfo.PublicTaskID == "",
			})
		respondTaskError(c, taskErr)
	}
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *dto.TaskError) {
	if taskErr.StatusCode == http.StatusTooManyRequests {
		taskErr.Message = "当前分组上游负载已饱和，请稍后再试"
	}
	// 别名模型：上游原文（"model aliyun:wan-3.0 does not support ..."）不能直接回给客户端，
	// 否则等于告诉用户真实上游是谁；上游地址（渠道域名 / 存储域名）同样不能给。
	// 只在出口层改写，重试与 AutoBan 判定读到的仍是原文。
	//
	// 开关按**用户请求的源模型**判断，不是改派后的目标模型：规则一改派到
	// seedance-2-5 时目标不在别名白名单里，用目标判断会整段跳过脱敏，
	// 上游原文与地址就原样回给客户端了。
	redactModel := c.GetString("original_model")
	if routeOrigin := common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel); routeOrigin != "" {
		redactModel = routeOrigin
	}
	taskErr.Message = model.RedactUpstreamText(taskErr.Message, redactModel)
	// 地址对所有模型一律摘：地址是最硬的渠道证据，客户拿到就能直接访问上游。
	taskErr.Message = model.RedactUpstreamAddress(taskErr.Message)
	// 内部改派线路代号（"T3 线路提交失败：…"）换成中性表述
	//（2026-12-08 老板口径）—— 提交失败时这一句是客户直接看到的。
	taskErr.Message = model.RedactInternalRouteShell(taskErr.Message)
	// 网络层错误码（net::ERR_HTTP2_PROTOCOL_ERROR 等）也遮掉：
	// 客户看到的是「提交失败」，不需要知道我们用的是什么传输层。
	taskErr.Message = model.RedactNetworkError(taskErr.Message)
	// 上游平台展示名（"TikTok 远端为图生视频链路…"）同样不出出口（2026-12-09）：
	// Worker / ArcReel 的拒绝文案会直接写平台名，白标站点不能让客户看到上游是谁。
	// 只在出口删词，AutoBan / 重试判定读到的仍是原文。
	taskErr.Message = model.RedactUpstreamPlatformWords(taskErr.Message)
	c.JSON(taskErr.StatusCode, taskErr)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *dto.TaskError, retryTimes int) bool {
	if taskErr == nil {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	// 上游渠道账户余额/额度耗尽：必须切换到同模型下一优先级的备选渠道重试，
	// 不能因为状态码是 400 就直接失败（余额类错误常见形状就是 400+余额不足）。
	// 本地参数错误均为 LocalError，不会误入此分支。
	if !taskErr.LocalError && service.IsUpstreamAccountBalanceError(taskErr.StatusCode, taskErr.Message) {
		return true
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	// 幂等任务提交（manwu/ArcReel 链路）：408/504/524 意味着「提交结果未知」——
	// 请求可能已被 ArcReel 收下并开始计费/执行。这类失败不重试会造成用户侧
	// 无单无扣、上游白烧额度（gen-78754689fdc325f5ce17510c 事故：nginx 504 后
	// ArcReel 迟到落库，用户 0 消费、我们烧 10 小时 Picsart 额度）。幂等键已按
	// 请求固定（adaptor 的 CtxKeyManwuIdempotencyKey），ArcReel 靠
	// (user_id, idempotency_key) 唯一索引 + 幂等重放防重，重试是安全的。
	// 其他渠道（非幂等提交）保持原有语义：408/504/524 依旧不重试。
	if taskErr.StatusCode == http.StatusRequestTimeout ||
		taskErr.StatusCode == http.StatusGatewayTimeout ||
		taskErr.StatusCode == 524 {
		if v, ok := c.Get(manwu.CtxKeyTaskSubmitIdempotent); ok {
			if idem, isBool := v.(bool); isBool && idem {
				return true
			}
		}
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.LocalError {
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}

// isKivoSeedance25Rerouted 判断「这条请求是 kivo 改派去豆包的」。
//
// 标记由 middleware/seedance25_manual_route.go 在请求体改写成功后写入；
// 只有打上标记的请求才计入 kivo 的每日条数上限（促销族改派不占这个额度）。
func isKivoSeedance25Rerouted(c *gin.Context) bool {
	value, ok := common.GetContextKey(c, constant.ContextKeyKivoSeedance25Rerouted)
	if !ok {
		return false
	}
	rerouted, _ := value.(bool)
	return rerouted
}

// isT3T5Seedance25Rerouted 判断「这条请求是 T3-flash / T5 改派去豆包的」。
//
// 标记由 middleware/seedance25_manual_route.go 在请求体改写成功后写入；
// 只有打上标记的请求才计入 T3/T5 的每日条数上限（kivo 与促销族改派不占这个额度）。
func isT3T5Seedance25Rerouted(c *gin.Context) bool {
	value, ok := common.GetContextKey(c, constant.ContextKeyT3T5Seedance25Rerouted)
	if !ok {
		return false
	}
	rerouted, _ := value.(bool)
	return rerouted
}
