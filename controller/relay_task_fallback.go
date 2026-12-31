package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/task/megabyai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/happywanm1route_setting"
	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// 任务提交失败兜底（2026-12-20 用户口径）：
//
//	seedance2.5-特惠 → z-seedance-2.6 提交失败时，再重新发一次到 seedance-2.6-m3，
//	提高成功率。
//
// 为什么放在 controller 的重试回路里、且要整轮换渠道：z-seedance-2.6 与
// seedance-2.6-m3 是两个不同渠道（有赞 type 63 / MegaAI type 64），必须重选
// 渠道 + 换 adaptor，任务落库的 channel_id / platform 才是 m3 的真实值
// （否则轮询会打到错误上游）。
//
// 安全边界（与项目硬约束一致）：
//   - 上游报错即未受理（2026-12-23 用户拍板）：4xx 拒绝与 5xx 错误都兜底；
//     只有 408/425/429/499/504/524 这类「提交结果未知/限流/客户端断开」不重提，
//     防止上游已受理后被重提造成重复扣费；
//   - 只对条件路由改派到 z-seedance-2.6 的请求生效，直连请求不兜底（m3 是另一套单价）；
//   - 兜底后计费仍按源模型 seedance2.5-特惠 口径：秒数（含参考视频秒数）与
//     size 倍率（720P = 1.0）都用失败前算好的源口径覆盖目标 adaptor 的倍率。

const taskFallbackRouteOriginTehui = "seedance2.5-特惠"

// taskSubmitFallbackTarget 返回执行模型失败后允许兜底的目标模型。
//
// 两套兜底，互不干扰：
//
//  1. seedance-2.0fast（豆包官网 Fast，2026-12-22 新增）：**直连与改派进来的单都适用**。
//     这个商品从第一天起就是「豆包优先、失败落 m1」的两链路设计，两条链路规格
//     与价格完全一致（4–15 秒、480p/720p、¥0.11/¥0.18 每秒），所以兜底不改账单。
//     与下面那条的区别：这里**不要求** routeOrigin（直连也要兜底）。
//  2. 特惠 → z-seedance-2.6 → m3（2026-12-20）：只对条件路由改派过来的单生效，
//     直连 z-seedance-2.6 不兜底（m3 是另一套单价）。
//
// seedance-2.6-flash 的 m3 兜底已在 2026-12-28 移除：720P/1080P 主力改派有赞
// z-seedance-2.6，480P 留 MegaAI m1，失败直接返回原错误，不做二次重提。
func taskSubmitFallbackTarget(execModel, routeOrigin string) (string, bool) {
	if strings.TrimSpace(execModel) == seedanceroute_setting.Seedance20FastDoubaoModel {
		return seedanceroute_setting.Seedance20FastM1FallbackModel, true
	}
	if strings.TrimSpace(execModel) == seedanceroute_setting.Seedance20StdDoubaoModel {
		// 2.0 标准版（2026-12-22 用户口径「同样的」）：同价同档（480p ¥0.13 /
		// 720p ¥0.25），兜底 seedance-2.0-m1 不改账单。
		return seedanceroute_setting.Seedance20StdM1FallbackModel, true
	}
	if strings.TrimSpace(execModel) != seedanceroute_setting.PromoResidentZSeedance26Model {
		return "", false
	}
	if strings.TrimSpace(routeOrigin) != taskFallbackRouteOriginTehui {
		return "", false
	}
	return megabyai.Seedance26M3Model, true
}

// seedance26FlashFallbackTarget 是 seedance-2.6-flash 的有赞 720P 特惠兜底链：
//
//	z-seedance-2.6 → z-seedance-2.6-flash-720p-promo（仅 720P）
//	              → seedance-2.6-flash-m1（MegaAI）
//
// 只对从 seedance-2.6-flash 改派进来的单生效（直连 z-seedance-2.6 / promo 不兜底，
// 它们是另一套单价）；计费原点恒为 seedance-2.6-flash。
// 1080P 走不了 720P 特惠档，直接落 m1，绝不静默降档。
func seedance26FlashFallbackTarget(execModel, routeOrigin, resolution string) (string, bool) {
	if strings.TrimSpace(routeOrigin) != seedanceroute_setting.Seedance26FlashModel {
		return "", false
	}
	switch strings.TrimSpace(execModel) {
	case seedanceroute_setting.Seedance26FlashYouzanPrimaryModel:
		if strings.EqualFold(strings.TrimSpace(resolution), "720p") || strings.TrimSpace(resolution) == "720" {
			return seedanceroute_setting.Seedance26FlashYouzanPromoModel, true
		}
		return seedanceroute_setting.Seedance26FlashM1Model, true
	case seedanceroute_setting.Seedance26FlashYouzanPromoModel:
		return seedanceroute_setting.Seedance26FlashM1Model, true
	}
	return "", false
}

// happywanM1FallbackTarget 是 happywan / happywan-prime 主力 m1 的失败兜底：
//
//	happywan-m1        → happywan（有赞 ch17）
//	happywan-prime-m1  → happywan-prime（有赞 ch17）
//
// 只对从源模型改派进来的单生效（直连 m1 不兜底，它是另一套单价）；
// 用户 2026-12-31 口径：接受常驻模型上游成本，按「兜底成功」计熔断。
// 计费原点在首轮已锁成源模型，第二轮沿用同一口径，不改账单。
func happywanM1FallbackTarget(execModel, routeOrigin string) (string, bool) {
	switch strings.TrimSpace(execModel) {
	case happywanm1route_setting.TargetHappyWanM1:
		if strings.TrimSpace(routeOrigin) == happywanm1route_setting.SourceHappyWan {
			return happywanm1route_setting.SourceHappyWan, true
		}
	case happywanm1route_setting.TargetHappyWanPrimeM1:
		if strings.TrimSpace(routeOrigin) == happywanm1route_setting.SourceHappyWanPrime {
			return happywanm1route_setting.SourceHappyWanPrime, true
		}
	}
	return "", false
}

// recordHappyWanM1FallbackSuccess 只有在 m1 拒单、常驻模型重提成功时调用，
// 作为熔断的唯一计数信号（见 happywanm1route_setting）。
func recordHappyWanM1FallbackSuccess(execModel, routeOrigin, reason string) {
	if _, ok := happywanM1FallbackTarget(execModel, routeOrigin); !ok {
		return
	}
	// 熔断按「主力 m1 目标模型」记账（中间件按它判定是否跳过改派），
	// 不是按兜底目标（源模型）记账。
	target := strings.TrimSpace(execModel)
	opened, until := happywanm1route_setting.RecordFallbackSuccess(target, time.Now().Unix(), reason)
	if opened {
		logger.LogWarn(nil, fmt.Sprintf("[SYS] happywan m1 主力熔断：%s 暂停改派至 %s（至 %s，原因：%s）",
			routeOrigin, target, time.Unix(until, 0).Format("2006-01-02 15:04:05"), reason))
	}
}

// shouldFallbackTaskError 判断这次失败是否既允许兜底、又确定没被上游受理。
//
// 2026-12-23 用户口径：上游只要报错就说明没有受理，4xx / 5xx 都应触发兜底
// （此前只认 4xx，导致 503「No available channel」这类明确拒单不兜底）。
// 仅排除「提交结果未知/限流/客户端断开」的状态码，避免重复扣费与绕过限流。
func shouldFallbackTaskError(taskErr *dto.TaskError, execModel, routeOrigin string) (string, bool) {
	return shouldFallbackTaskErrorWithContext(nil, taskErr, execModel, routeOrigin)
}

// shouldFallbackTaskErrorWithContext 在读得到请求体时额外允许 seedance-2.6-flash 的
// 有赞 720P 特惠兜底链（目标选择依赖分辨率）。
func shouldFallbackTaskErrorWithContext(c *gin.Context, taskErr *dto.TaskError, execModel, routeOrigin string) (string, bool) {
	target, ok := taskSubmitFallbackTarget(execModel, routeOrigin)
	if !ok {
		target, ok = happywanM1FallbackTarget(execModel, routeOrigin)
	}
	if !ok && c != nil {
		if storage, storageErr := common.GetBodyStorage(c); storageErr == nil {
			if raw, rawErr := storage.Bytes(); rawErr == nil {
				target, ok = seedance26FlashFallbackTarget(execModel, routeOrigin, fallbackTaskResolution(raw))
			}
		}
	}
	if !ok || taskErr == nil || taskErr.LocalError {
		return "", false
	}
	status := taskErr.StatusCode
	switch status {
	case http.StatusRequestTimeout, // 408：提交结果未知，可能已受理
		http.StatusTooEarly,        // 425
		http.StatusTooManyRequests, // 429：保留限流语义，不绕过
		service.ClientClosedRequestStatusCode,
		http.StatusGatewayTimeout, // 504：提交结果未知，可能已受理
		524:                       // Cloudflare 超时：提交结果未知，可能已受理
		return "", false
	}
	// 上游明确返回错误（4xx 拒单 / 5xx 报错）都说明未受理，可以重提。
	if status >= http.StatusBadRequest && status < 600 {
		return target, true
	}
	return "", false
}

// buildFallbackTaskBody 按 seedance-2.6-m3 的入参口径准备兜底请求体。
//
// 参数差异核对（2026-12-20）：
//   - 两边契约相近（duration / ratio / resolution / media 均可直接解析）；
//   - m3 统一参数合同下发 resolution 用小写档位（720p/1080p），而改派中间件写的
//     是 720P —— 这里显式归一，避免依赖目标解析器的大小写兼容；
//   - m3 只认 720p/1080p，特惠改派已把 1080P 挡在源链路，兜底只会见到 720P；
//   - media / metadata（含 metadata.input.media）/ videos / audios 原样保留，
//     m3 adaptor 会翻译成 referenceImages / referenceVideos / referenceAudios；
//   - 比例六档（含 21:9）一并透传。
func buildFallbackTaskBody(raw []byte, targetModel string) ([]byte, error) {
	// 值类型必须是 json.RawMessage，不能用 interface{}：
	// json.Unmarshal 到 interface{} 会把所有数字变成 float64，`seed` 这类
	// 64 位整数（或超长小数）会在此丢精度 —— 客户传 seed 1234567890123456789，
	// 重发后会变成 1234567890123456800，成片与预期不一致且不可复现。
	// RawMessage 原样保留每个字段的字节，只替换本函数需要动的两个键。
	var body map[string]json.RawMessage
	if err := common.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body == nil {
		return nil, fmt.Errorf("invalid task request body")
	}
	encodedModel, err := common.Marshal(targetModel)
	if err != nil {
		return nil, err
	}
	body["model"] = encodedModel
	if rawResolution, ok := body["resolution"]; ok {
		var value string
		if err := common.Unmarshal(rawResolution, &value); err == nil {
			if normalized := normalizeFallbackResolution(value); normalized != "" {
				encoded, marshalErr := common.Marshal(normalized)
				if marshalErr != nil {
					return nil, marshalErr
				}
				body["resolution"] = encoded
			}
		}
	}
	if targetModel == seedanceroute_setting.Seedance26FlashYouzanPromoModel {
		encoded, marshalErr := common.Marshal("720p")
		if marshalErr != nil {
			return nil, marshalErr
		}
		body["resolution"] = encoded
	}
	return common.Marshal(body)
}

func normalizeFallbackResolution(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "":
		return ""
	case "480", "720", "1080":
		return value + "p"
	case "auto":
		// 豆包链路允许 auto（画幅自适应），m1（MegaAI 统一参数契约）没有这个档；
		// 原样下发会被上游拒。空串 = 该解析器走自己的默认（缺省画幅），不影响计费
		// （比例不参与计价）。
		return ""
	default:
		return value
	}
}

// applyTaskSubmitFallback 把请求、执行模型与源模型计费口径切换到兜底目标。
//
// 返回 false 表示缺必要信息、不切换（调用方继续返回原错误）。
// fallbackTaskResolution 从待重提的请求体里读客户的分辨率（已归一为小写档位名）。
//
// 只用于「兜底目标是否支持这个档位」的闸门判定，不参与计费：
// 计费口径已经在第一轮由源模型定死（ContextKeyRouteBillingSizeRatio）。
func fallbackTaskResolution(raw []byte) string {
	var probe struct {
		Resolution string `json:"resolution"`
		Size       string `json:"size"`
		Metadata   struct {
			Resolution string `json:"resolution"`
			Size       string `json:"size"`
		} `json:"metadata"`
	}
	if err := common.Unmarshal(raw, &probe); err != nil {
		return ""
	}
	for _, candidate := range []string{
		probe.Resolution, probe.Metadata.Resolution, probe.Size, probe.Metadata.Size,
	} {
		if tier := resolveFallbackTier(candidate); tier != "" {
			return tier
		}
	}
	return ""
}

// resolveFallbackTier 把档位写法（720P / 720 / 720p）与像素尺寸（720x1280 /
// 1280x720 / 1920x1080）统一归一成小写档位名，供兜底链判档使用。
//
// 为什么必须认 size：有赞 720P 改派常见写法是只传 size="720x1280" 而不传
// resolution（实测 2026-12-29 线上失败单即如此）；只查 resolution 会把 720P
// 误判成空档，直接跳过有赞 720P 特惠兜底、白白换到更贵的 m1。
func resolveFallbackTier(raw string) string {
	if tier := normalizeFallbackResolution(raw); tier == "480p" || tier == "720p" || tier == "1080p" {
		return tier
	}
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "*", "x")
	parts := strings.Split(normalized, "x")
	if len(parts) != 2 {
		return ""
	}
	w, errW := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, errH := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return ""
	}
	short := w
	if h < short {
		short = h
	}
	switch {
	case short <= 600:
		return "480p"
	case short <= 900:
		return "720p"
	default:
		return "1080p"
	}
}

func applyTaskSubmitFallback(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam, taskErr *dto.TaskError) bool {
	if c == nil || c.Request == nil || info == nil || retryParam == nil {
		return false
	}
	target, ok := shouldFallbackTaskErrorWithContext(c, taskErr, info.OriginModelName, info.RouteOriginModel)
	if !ok {
		return false
	}
	if info.PriceData.OtherRatios == nil {
		return false
	}
	// 没有失败前源模型口径的秒数/倍率就不能兜底：否则第二轮会按目标模型自己的
	// 计价口径扣费（两边价表一旦漂移就是静默错价）。
	sourceSeconds := info.PriceData.OtherRatios["seconds"]
	sourceSize := info.PriceData.OtherRatios["size"]
	if sourceSeconds <= 0 || sourceSize <= 0 {
		return false
	}
	// 直连单的 RouteOriginModel 是空的：兜底后必须把客户请求的模型记成原点，
	// 否则任务/日志/计费都会变目标模型名（客户会看到「我买 A，账单写 B」）。
	// 已经由条件路由写过原点（改派进来的单）就不覆盖 —— 那个原点是计费真相。
	//
	// ⚠️ 必须同时写 context key：第二轮的 RelayTaskSubmit 会用
	// `info.RouteOriginModel = ContextKeyRouteOriginModel` **无条件覆盖**结构体上的值。
	// 只改结构体的话兜底成功后任务/响应里的模型会变成目标模型
	//（2026-12-22 实测：POST /v1/videos 回了 seedance-2.0-fast-m1）。
	if strings.TrimSpace(info.RouteOriginModel) == "" {
		info.RouteOriginModel = info.OriginModelName
		common.SetContextKey(c, constant.ContextKeyRouteOriginModel, info.RouteOriginModel)
	}

	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return false
	}
	raw, err := storage.Bytes()
	if err != nil {
		return false
	}
	newRaw, err := buildFallbackTaskBody(raw, target)
	if err != nil {
		return false
	}
	newStorage, err := common.CreateBodyStorage(newRaw)
	if err != nil {
		return false
	}

	common.SetContextKey(c, constant.ContextKeyRouteBillingSecondsOverride, sourceSeconds)
	common.SetContextKey(c, constant.ContextKeyRouteBillingSizeRatio, sourceSize)

	info.OriginModelName = target
	retryParam.ModelName = target

	c.Set(common.KeyBodyStorage, newStorage)
	c.Request.Body = io.NopCloser(newStorage)
	c.Request.ContentLength = int64(len(newRaw))
	return true
}

// tryTaskSubmitFallback 执行一次兜底提交：重选 m3 渠道 → 重跑 RelayTaskSubmit。
//
// 返回 (result, true) 表示兜底成功；否则返回 (nil, false)，调用方保留原错误返回。
func tryTaskSubmitFallback(c *gin.Context, info *relaycommon.RelayInfo, originalErr *dto.TaskError) (*relay.TaskSubmitResult, bool) {
	if info == nil || originalErr == nil {
		return nil, false
	}
	fallbackModel, ok := shouldFallbackTaskErrorWithContext(c, originalErr, info.OriginModelName, info.RouteOriginModel)
	if !ok {
		return nil, false
	}

	origModel := info.OriginModelName
	origUpstream := info.UpstreamModelName
	origAction := info.Action
	origMeta := info.ChannelMeta
	origRouteOrigin := info.RouteOriginModel
	origRouteOriginKey := common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel)
	origOriginalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
	oldOverride, hadOverride := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSecondsOverride)
	oldSize, hadSize := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSizeRatio)

	// 失败时要能原样回到首轮状态（后续同模型重试不能被兜底改写污染）。
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, false
	}
	origRaw, err := storage.Bytes()
	if err != nil {
		return nil, false
	}
	fallbackRetry := &service.RetryParam{
		Ctx:         c,
		TokenGroup:  info.TokenGroup,
		ModelName:   fallbackModel,
		RequestPath: c.Request.URL.Path,
		Retry:       common.GetPointer(0),
	}
	// applyTaskSubmitFallback 内部按 info.OriginModelName 判定来源模型，必须在它之前保存。
	if !applyTaskSubmitFallback(c, info, fallbackRetry, originalErr) {
		return nil, false
	}

	restoreFailure := func() {
		info.OriginModelName = origModel
		info.UpstreamModelName = origUpstream
		info.Action = origAction
		info.ChannelMeta = origMeta
		info.RouteOriginModel = origRouteOrigin
		common.SetContextKey(c, constant.ContextKeyRouteOriginModel, origRouteOriginKey)
		c.Set(string(constant.ContextKeyOriginalModel), origOriginalModel)
		if hadOverride {
			common.SetContextKey(c, constant.ContextKeyRouteBillingSecondsOverride, oldOverride)
		} else {
			common.SetContextKey(c, constant.ContextKeyRouteBillingSecondsOverride, nil)
		}
		if hadSize {
			common.SetContextKey(c, constant.ContextKeyRouteBillingSizeRatio, oldSize)
		} else {
			common.SetContextKey(c, constant.ContextKeyRouteBillingSizeRatio, nil)
		}
		if restored, restoreErr := common.CreateBodyStorage(origRaw); restoreErr == nil {
			c.Set(common.KeyBodyStorage, restored)
			c.Request.Body = io.NopCloser(restored)
			c.Request.ContentLength = int64(len(origRaw))
		}
	}

	channel, channelErr := getChannel(c, info, fallbackRetry)
	if channelErr != nil || channel == nil {
		logger.LogWarn(c, fmt.Sprintf(
			"[SYS] 任务提交兜底：%s 失败后改发 %s，但目标无可用渠道，保留原错误（%d）",
			origModel, fallbackModel, originalErr.StatusCode))
		restoreFailure()
		return nil, false
	}
	addUsedChannel(c, channel.Id)

	// 兜底渠道本轮不刷新首轮失败已记过的渠道错误；只按兜底自身结果记账。
	result, fallbackErr := relay.RelayTaskSubmit(c, info)
	if fallbackErr == nil && result != nil {
		logger.LogInfo(c, fmt.Sprintf(
			"[SYS] 任务提交兜底：%s 提交失败（%d），改发 %s 成功",
			origModel, originalErr.StatusCode, fallbackModel))
		recordHappyWanM1FallbackSuccess(origModel, origRouteOrigin,
			fmt.Sprintf("m1 上游 HTTP %d 拒单", originalErr.StatusCode))
		return result, true
	}
	if fallbackErr != nil && !fallbackErr.LocalError {
		processChannelError(c,
			*types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey,
				common.GetContextKeyString(c, constant.ContextKeyChannelKey), channel.GetAutoBan()),
			types.NewOpenAIError(fallbackErr.Error, types.ErrorCodeBadResponseStatusCode, fallbackErr.StatusCode))
	}
	status := 0
	if fallbackErr != nil {
		status = fallbackErr.StatusCode
	}
	logger.LogWarn(c, fmt.Sprintf(
		"[SYS] 任务提交兜底：%s 提交失败（%d）后改发 %s 仍失败（%d），保留原错误",
		origModel, originalErr.StatusCode, fallbackModel, status))
	restoreFailure()
	return nil, false
}
