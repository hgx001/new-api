package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type TaskSubmitResult struct {
	UpstreamTaskID string
	TaskData       []byte
	Platform       constant.TaskPlatform
	Quota          int
	//PerCallPrice   types.PriceData
}

// ResolveOriginTask 处理基于已有任务的提交（remix / continuation）：
// 查找原始任务、从中提取模型名称、将渠道锁定到原始任务的渠道
// （通过 info.LockedChannel，重试时复用同一渠道并轮换 key），
// 以及提取 OtherRatios（时长、分辨率）。
// 该函数在控制器的重试循环之前调用一次，其结果通过 info 字段和上下文持久化。
func ResolveOriginTask(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	// 检测 remix action
	path := c.Request.URL.Path
	if strings.Contains(path, "/v1/videos/") && strings.HasSuffix(path, "/remix") {
		info.Action = constant.TaskActionRemix
	}

	// 提取 remix 任务的 video_id
	if info.Action == constant.TaskActionRemix {
		videoID := c.Param("video_id")
		if strings.TrimSpace(videoID) == "" {
			return service.TaskErrorWrapperLocal(fmt.Errorf("video_id is required"), "invalid_request", http.StatusBadRequest)
		}
		info.OriginTaskID = videoID
	}

	if info.OriginTaskID == "" {
		return nil
	}

	// 查找原始任务
	originTask, exist, err := model.GetByTaskId(info.UserId, info.OriginTaskID)
	if err != nil {
		return service.TaskErrorWrapper(err, "get_origin_task_failed", http.StatusInternalServerError)
	}
	if !exist {
		return service.TaskErrorWrapperLocal(errors.New("task_origin_not_exist"), "task_not_exist", http.StatusBadRequest)
	}

	// 从原始任务推导模型名称
	if info.OriginModelName == "" {
		if originTask.Properties.OriginModelName != "" {
			info.OriginModelName = originTask.Properties.OriginModelName
		} else if originTask.Properties.UpstreamModelName != "" {
			info.OriginModelName = originTask.Properties.UpstreamModelName
		} else {
			var taskData map[string]interface{}
			_ = common.Unmarshal(originTask.Data, &taskData)
			if m, ok := taskData["model"].(string); ok && m != "" {
				info.OriginModelName = m
			}
		}
	}

	// 锁定到原始任务的渠道（重试时复用同一渠道，轮换 key）
	ch, err := model.GetChannelById(originTask.ChannelId, true)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "channel_not_found", http.StatusBadRequest)
	}
	if ch.Status != common.ChannelStatusEnabled {
		return service.TaskErrorWrapperLocal(errors.New("the channel of the origin task is disabled"), "task_channel_disable", http.StatusBadRequest)
	}
	info.LockedChannel = ch

	if originTask.ChannelId != info.ChannelId {
		key, _, newAPIError := ch.GetNextEnabledKey()
		if newAPIError != nil {
			return service.TaskErrorWrapper(newAPIError, "channel_no_available_key", newAPIError.StatusCode)
		}
		common.SetContextKey(c, constant.ContextKeyChannelKey, key)
		common.SetContextKey(c, constant.ContextKeyChannelType, ch.Type)
		common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, ch.GetBaseURL())
		common.SetContextKey(c, constant.ContextKeyChannelId, originTask.ChannelId)

		info.ChannelBaseUrl = ch.GetBaseURL()
		info.ChannelId = originTask.ChannelId
		info.ChannelType = ch.Type
		info.ApiKey = key
	}

	// 提取 remix 参数（时长、分辨率 → OtherRatios）
	if info.Action == constant.TaskActionRemix {
		if originTask.PrivateData.BillingContext != nil {
			// 新的 remix 逻辑：直接从原始任务的 BillingContext 中提取 OtherRatios（如果存在）
			for s, f := range originTask.PrivateData.BillingContext.OtherRatios {
				info.PriceData.AddOtherRatio(s, f)
			}
		} else {
			// 旧的 remix 逻辑：直接从 task data 解析 seconds 和 size（如果存在）
			var taskData map[string]interface{}
			_ = common.Unmarshal(originTask.Data, &taskData)
			secondsStr, _ := taskData["seconds"].(string)
			seconds, _ := strconv.Atoi(secondsStr)
			if seconds <= 0 {
				seconds = 4
			}
			sizeStr, _ := taskData["size"].(string)
			if info.PriceData.OtherRatios == nil {
				info.PriceData.OtherRatios = map[string]float64{}
			}
			info.PriceData.OtherRatios["seconds"] = float64(seconds)
			info.PriceData.OtherRatios["size"] = 1
			if sizeStr == "1792x1024" || sizeStr == "1024x1792" {
				info.PriceData.OtherRatios["size"] = 1.666667
			}
		}
	}

	return nil
}

// RelayTaskSubmit 完成 task 提交的全部流程（每次尝试调用一次）：
// 刷新渠道元数据 → 确定 platform/adaptor → 验证请求 →
// 估算计费(EstimateBilling) → 计算价格 → 预扣费（仅首次）→
// 构建/发送/解析上游请求 → 提交后计费调整(AdjustBillingOnSubmit)。
// 控制器负责 defer Refund 和成功后 Settle。
func RelayTaskSubmit(c *gin.Context, info *relaycommon.RelayInfo) (*TaskSubmitResult, *dto.TaskError) {
	info.InitChannelMeta(c)

	// 记录条件路由改派前的源模型名：**计费与展示都以它为优先**。
	// 客户请求哪个模型就按哪个模型收费（老板 2026-10-30 定稿），改派只是内部调度。
	// 详见 constant.ContextKeyRouteOriginModel 与 RelayInfo.BillingModelName。
	info.RouteOriginModel = common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel)
	info.PromptCompressFrom = common.GetContextKeyInt(c, constant.ContextKeyPromptCompressFrom)
	info.PromptCompressTo = common.GetContextKeyInt(c, constant.ContextKeyPromptCompressTo)

	// 1. 确定 platform → 创建适配器 → 验证请求
	platform := constant.TaskPlatform(c.GetString("platform"))
	if platform == "" {
		platform = GetTaskPlatform(c)
	}
	adaptor := GetTaskAdaptor(platform)
	if adaptor == nil {
		return nil, service.TaskErrorWrapperLocal(fmt.Errorf("invalid api platform: %s", platform), "invalid_api_platform", http.StatusBadRequest)
	}
	adaptor.Init(info)
	if taskErr := adaptor.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return nil, taskErr
	}

	// 2. 确定模型名称
	modelName := info.OriginModelName
	if modelName == "" {
		modelName = service.CoverTaskActionToModelName(platform, info.Action)
	}

	// 2.5 应用渠道的模型映射（与同步任务对齐）
	info.OriginModelName = modelName
	info.UpstreamModelName = modelName
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		return nil, service.TaskErrorWrapperLocal(err, "model_mapping_failed", http.StatusBadRequest)
	}

	// 3. 预生成公开 task ID（仅首次）
	if info.PublicTaskID == "" {
		info.PublicTaskID = model.GenerateTaskID()
	}

	// 4. 价格计算：基础模型价格
	info.OriginModelName = modelName
	priceData, err := helper.ModelPriceHelperPerCall(c, info)
	if err != nil {
		return nil, service.TaskErrorWrapper(err, "model_price_error", http.StatusBadRequest)
	}
	info.PriceData = priceData

	// 5. 计费估算：让适配器根据用户请求提供 OtherRatios（时长、分辨率等）
	//    必须在 ModelPriceHelperPerCall 之后调用（它会重建 PriceData）。
	//    ResolveOriginTask 可能已在 remix 路径中预设了 OtherRatios，此处合并。
	//
	//    ⚠️ 按次档（¥4.5/次）**不接收任何倍率** —— 详见 mergeEstimatedRatios。
	mergeEstimatedRatios(info, adaptor.EstimateBilling(c, info))

	// 5.5 改派过：补上「源模型口径的计费秒数」
	//
	// 计费已按客户请求的源模型算，而源模型（seedance2.5-特惠）是按秒计价的。
	// 改派到豆包后 adaptor 换成 manwu，它对按次模型返回 nil 倍率 —— 没有 seconds，
	// 30 秒的请求会只按 1 秒收钱（¥0.20 而不是 ¥6.00）。
	applyRouteBillingSeconds(c, info)

	// 5.6 改派过：用「源模型口径的 size 倍率」覆盖目标 adaptor 给的倍率
	//
	// 与 5.5 是同一个问题的两面：计费按源模型算（seedance2.5-特惠 的 1080P
	// 是 1.5 倍），而规则六的改派目标 wan3.0-video 三档同价、adaptor 给 1.0。
	// 不覆盖就会按 ¥0.20/秒 收 1080P（应收 ¥0.30），少收 33%。
	applyRouteBillingSizeRatio(c, info)

	// 5.7 改派到「一口价交付」的链路时，清空目标 adaptor 给的倍率
	//
	// 与 5.5 / 5.6 相反方向：那两条是「补源模型口径的倍率」，
	// 这条是「源模型本身就是一口价，任何倍率都不该乘」。
	//
	// 触发场景（2026-11-14）：规则五把 seedance-2-5（¥3.50/次）降级到
	// CapCut cp-seedance-2.5flash —— CapCut adaptor 一律返回 {"seconds": N}，
	// 不清理的话 5 秒的单子会被乘成 ¥17.50（超收 5 倍，且账单上看不出来）。
	suppressRouteTaskRatios(c, info)

	// 6. 将 OtherRatios 应用到基础额度
	//
	// 必须先把所有倍率乘完再取整，不能边遍历边 int()：OtherRatios 是 map，
	// Go 的 map 迭代顺序是随机的，逐项截断会让**同一个请求两次扣费得到不同结果**。
	// 2026-10-05 生产实测（wan3.0-smart 1080p/5 秒，seconds=5 与 size=0.30/0.28 都不是 1）：
	//   base=int(0.038356164383561646*500000)=19178
	//   size 先  → int(19178*0.30/0.28)=20547 → *5 = 102735
	//   seconds 先 → int(19178*5)=95990 → *0.30/0.28 = 102739
	// 同一请求 3 次里出现了 102739、102739、102735 两个值，且每级截断误差会累积。
	// service/task_billing.go 与 service/text_quota.go 都是单次累乘后取整，与此保持一致。
	applyBillingRatios(info)

	// 7. 预扣费（仅首次 — 重试时 info.Billing 已存在，跳过）
	if info.Billing == nil && !info.PriceData.FreeModel {
		info.ForcePreConsume = true
		if apiErr := service.PreConsumeBilling(c, info.PriceData.Quota, info); apiErr != nil {
			return nil, service.TaskErrorFromAPIError(apiErr)
		}
	}

	// 8. 构建请求体
	requestBody, err := adaptor.BuildRequestBody(c, info)
	if err != nil {
		return nil, buildRequestErrorToTaskError(c, err)
	}

	// 9. 发送请求
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return nil, doRequestErrorToTaskError(c, err)
	}
	if resp != nil && resp.StatusCode != http.StatusOK {
		responseBody, _ := io.ReadAll(resp.Body)
		message := string(responseBody)
		statusCode := resp.StatusCode
		if service.IsSubmitOutcomeUnknown(nil, message) {
			statusCode = service.SubmitOutcomeUnknownStatusCode
		}
		return nil, service.TaskErrorWrapper(fmt.Errorf("%s", message), "fail_to_fetch_task", statusCode)
	}

	// 10. 返回 OtherRatios 给下游（header 必须在 DoResponse 写 body 之前设置）
	otherRatios := info.PriceData.OtherRatios
	if otherRatios == nil {
		otherRatios = map[string]float64{}
	}
	ratiosJSON, _ := common.Marshal(otherRatios)
	c.Header("X-New-Api-Other-Ratios", string(ratiosJSON))

	// 11. 解析响应
	upstreamTaskID, taskData, taskErr := adaptor.DoResponse(c, resp, info)
	if taskErr != nil {
		return nil, taskErr
	}

	// 11. 提交后计费调整：让适配器根据上游实际返回调整 OtherRatios
	//
	// ⚠️ 按次档**不参与**这一步（见 resolveSubmitQuota）：一口价的额度就是一口价，
	// 上游回执里再带出什么倍率都不能改写它。
	finalQuota := resolveSubmitQuota(info, adaptor.AdjustBillingOnSubmit(info, taskData))

	return &TaskSubmitResult{
		UpstreamTaskID: upstreamTaskID,
		TaskData:       taskData,
		Platform:       platform,
		Quota:          finalQuota,
	}, nil
}

// buildRequestErrorToTaskError 把「构建请求体」阶段的失败翻译成下游错误。
//
// 三种情形必须分开，因为重试与渠道健康判定都读这同一个结构：
//   - UserError（能力越界、入参非法、参考图不合格）：400 + LocalError。
//     直接降级成 500 有两个坏后果：① 归咎渠道，500 会触发重试与 AutoBan，
//     一个用户传错参数就能把渠道打掉；② 客户端拿到「服务端错误」而不是可读原因。
//   - 客户端断开（context.Canceled / taskcommon.ErrClientDisconnected）：
//     499 + LocalError。2026-11-13 threeFatAi 的生产故障就是落到了下面的 500，
//     一个断线客户端被重试成两遍完整素材下载，还让 processChannelError 记渠道一次错。
//   - 其余按本端 bug 处理：500，该重试、该告警。
func buildRequestErrorToTaskError(c *gin.Context, err error) *dto.TaskError {
	var userErr *taskcommon.UserError
	if errors.As(err, &userErr) {
		return service.TaskErrorWrapperLocal(userErr.Err, userErr.Code, http.StatusBadRequest)
	}
	if taskcommon.IsClientDisconnected(err) || requestContextCanceled(c) {
		return service.TaskErrorWrapperLocal(err, "client_disconnected", service.ClientClosedRequestStatusCode)
	}
	return service.TaskErrorWrapper(err, "build_request_failed", http.StatusInternalServerError)
}

// doRequestErrorToTaskError 把「向上游发请求」阶段的失败翻译成下游错误。
//
// 客户端先断开时上游请求同样被取消，IsSubmitOutcomeUnknown 会对 context.Canceled
// 返回 true，于是原本会走 408 非 LocalError —— 408 虽然不重试，但非 LocalError
// 仍会进 processChannelError（记渠道一次错，可累计到 AutoBan）。断线是本端事件，
// 必须在判断「结果未知」之前摘出来。
func doRequestErrorToTaskError(c *gin.Context, err error) *dto.TaskError {
	if taskcommon.IsClientDisconnected(err) || requestContextCanceled(c) {
		return service.TaskErrorWrapperLocal(err, "client_disconnected", service.ClientClosedRequestStatusCode)
	}
	// 提交超时/请求中断属于「结果未知」：上游可能已受理，重试会重复提交计费，
	// 用 408 告诉重试策略不要换渠道重发。
	statusCode := http.StatusInternalServerError
	if service.IsSubmitOutcomeUnknown(err, err.Error()) {
		statusCode = service.SubmitOutcomeUnknownStatusCode
	}
	return service.TaskErrorWrapper(err, "do_request_failed", statusCode)
}

// requestContextCanceled 判断下游连接是否已经断开。
//
// net/http 在客户端关闭连接时取消 request ctx，所以即使适配器把错误包成了
// 别的东西，这里也能兜住。只看 Canceled：DeadlineExceeded 是我们自己等太久。
func requestContextCanceled(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	return errors.Is(c.Request.Context().Err(), context.Canceled)
}

// isPerCallBilling 判断「这个请求是不是按次计费」。
//
// 口径 = **计费模型名**（RelayInfo.BillingModelName = 客户请求的源模型），
// 不是实际执行的模型。改派后两者不同 ——
//   - 源模型按次、执行模型按秒 → 按次（不乘倍率，避免 ¥4.5 变 ¥135）
//   - 源模型按秒、执行模型按次 → 按秒（必须乘倍率，否则 ¥0.20 变 ¥0.20 而不是 ¥6.00）
//
// 判据本身在 constant.IsTaskPerCallModel（覆盖能力组按次成员 +
// TASK_PRICE_PATCH 环境变量命中），这样计费、日志、轮询三处用同一口径。
func isPerCallBilling(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	return constant.IsTaskPerCallModel(info.BillingModelName())
}

// mergeEstimatedRatios 把 adaptor 估算出来的倍率并入 PriceData。
//
// ⚠️ **按次档不接收任何倍率**（2026-11-02 上架 seedance2.5-活动 时加的）：
//
//	按次档的售价是**一口价**（¥4.5/次），不乘时长倍率、不乘分辨率倍率。
//	而 adaptor 是**按目标渠道**写的，它不知道源模型是按次档 ——
//	改派到 wan3 链路时，wan3 adaptor 会按自己的习惯返回：
//	    {"seconds": 30, "size": 1.0}
//	这份倍率一旦并进来，¥4.5 就会被乘 30 = **¥135**。
//
//	为什么 applyRouteBillingSeconds 拦不住：它只在 adaptor **没给** seconds 时补秒数，
//	**不会删除** adaptor 自己给的。这两条路径必须分别堵。
//
//	为什么不能只靠 TASK_PRICE_PATCH 环境变量：那需要改 compose env 并**重启容器**
//	（它是 env 不是 option，见 common/init.go），代码层兜底不依赖运维动作。
func mergeEstimatedRatios(info *relaycommon.RelayInfo, ratios map[string]float64) {
	if info == nil {
		return
	}
	// 按次档：一口价不受任何倍率影响。
	//
	// ⚠️ 这里**同时清空**已有的倍率，不只是「不新增」：清空是**防御性**的第二道防线。
	//	上一道是「按次档根本不产生倍率」（下面的 isPerCallBilling 判断）。
	//
	//	为什么还要清空：倍率可能从 EstimateBilling 之外的路径进来 —— 比如
	//	applyRouteBillingSeconds 按改派补的秒数，或将来新增的倍率来源。
	//	留着它们会：
	//	  - 让预扣额度变成 ¥4.5 × 30 = ¥135（超收 30 倍）；
	//	  - 让 recalcQuotaFromRatios 把基础额度算成 308219 / 30（少收三分之二）。
	//
	//	（当前链路上 PriceData 在 ModelPriceHelperPerCall 处被整体重建，
	//	所以进到这里时 OtherRatios 一定是空的 —— 这道防线是给未来的。）
	if isPerCallBilling(info) {
		info.PriceData.OtherRatios = nil
		return
	}
	if len(ratios) == 0 {
		return
	}
	for k, v := range ratios {
		info.PriceData.AddOtherRatio(k, v)
	}
}

// applyBillingRatios 把倍率乘到预扣额度上。
//
// ⚠️ **按次档不乘任何倍率**：预扣额度必须**原样**等于 ModelPrice 算出的额度。
//
//	判据与 mergeEstimatedRatios 同源（constant.IsTaskPerCallModel），
//	覆盖能力组按次成员 + TASK_PRICE_PATCH 环境变量命中。
func applyBillingRatios(info *relaycommon.RelayInfo) {
	if info == nil {
		return
	}
	if isPerCallBilling(info) {
		return
	}
	info.PriceData.Quota = applyTaskOtherRatios(info.PriceData.Quota, info.PriceData.OtherRatios)
}

// resolveSubmitQuota 处理提交后的计费调整，返回最终额度。
//
// ⚠️ **按次档不参与重算**（2026-11-02 上架 seedance2.5-活动 时加的）：
//
//	这条路径最阴险 —— recalcQuotaFromRatios 会先**除掉**已有的 OtherRatios
//	还原「基础额度」，再乘上 adaptor 返回的新倍率。按次档的额度本来就没乘过倍率
//	（308219 = ¥4.5/次），若 OtherRatios 里残留着 seconds=30，基础额度会被算成
//	308219 / 30 = 10273 —— **客户被少收三分之二的钱**，而账单上写着 ¥4.5。
//
//	对按次档来说「一口价就是一口价」：上游回执里再带出什么倍率都不能改写它。
func resolveSubmitQuota(info *relaycommon.RelayInfo, adjustedRatios map[string]float64) int {
	if info == nil {
		return 0
	}
	if isPerCallBilling(info) {
		return info.PriceData.Quota
	}
	if len(adjustedRatios) == 0 {
		return info.PriceData.Quota
	}
	// 基于调整后的 ratios 重新计算 quota
	finalQuota := recalcQuotaFromRatios(info, adjustedRatios)
	info.PriceData.OtherRatios = adjustedRatios
	info.PriceData.Quota = finalQuota
	return finalQuota
}

// recalcQuotaFromRatios 根据 adjustedRatios 重新计算 quota。
// 公式: baseQuota × ∏(ratio) — 其中 baseQuota 是不含 OtherRatios 的基础额度。
func recalcQuotaFromRatios(info *relaycommon.RelayInfo, ratios map[string]float64) int {
	// 从 PriceData 获取不含 OtherRatios 的基础价格
	originalQuota := info.PriceData.Quota
	// 先除掉原有的 OtherRatios 恢复基础额度。
	//
	// 不变量：**结果与 map 遍历顺序无关**。倍率先累乘、最后只做一次截断，而不是
	// 边遍历边 int(float64(q)/ra) —— Go map 的迭代顺序随机，三个及以上倍率时同一
	// 请求会重算出两个不同额度（实测 {seconds:3, size:1.1, extra:1.3} 在 2000 次
	// 采样里落到 47894 与 47896），而 tasks 表只记最后一次，差额无人认领也无处对账。
	// 与 applyTaskOtherRatios 是同一个坑，见 commit 860b5402。
	divisor := 1.0
	for _, ra := range info.PriceData.OtherRatios {
		if ra != 1.0 && ra > 0 {
			divisor *= ra
		}
	}
	baseQuota := originalQuota
	if divisor != 1.0 {
		baseQuota = int(float64(originalQuota) / divisor)
	}
	// 应用新的 ratios
	return applyTaskOtherRatios(baseQuota, ratios)
}

var fetchRespBuilders = map[int]func(c *gin.Context) (respBody []byte, taskResp *dto.TaskError){
	relayconstant.RelayModeSunoFetchByID:  sunoFetchByIDRespBodyBuilder,
	relayconstant.RelayModeSunoFetch:      sunoFetchRespBodyBuilder,
	relayconstant.RelayModeVideoFetchByID: videoFetchByIDRespBodyBuilder,
}

func RelayTaskFetch(c *gin.Context, relayMode int) (taskResp *dto.TaskError) {
	respBuilder, ok := fetchRespBuilders[relayMode]
	if !ok {
		taskResp = service.TaskErrorWrapperLocal(errors.New("invalid_relay_mode"), "invalid_relay_mode", http.StatusBadRequest)
	}

	respBody, taskErr := respBuilder(c)
	if taskErr != nil {
		return taskErr
	}
	if len(respBody) == 0 {
		respBody = []byte("{\"code\":\"success\",\"data\":null}")
	}

	c.Writer.Header().Set("Content-Type", "application/json")
	_, err := io.Copy(c.Writer, bytes.NewBuffer(respBody))
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "copy_response_body_failed", http.StatusInternalServerError)
		return
	}
	return
}

func sunoFetchRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	userId := c.GetInt("id")
	var condition = struct {
		IDs    []any  `json:"ids"`
		Action string `json:"action"`
	}{}
	err := c.BindJSON(&condition)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "invalid_request", http.StatusBadRequest)
		return
	}
	var tasks []any
	if len(condition.IDs) > 0 {
		taskModels, err := model.GetByTaskIds(userId, condition.IDs)
		if err != nil {
			taskResp = service.TaskErrorWrapper(err, "get_tasks_failed", http.StatusInternalServerError)
			return
		}
		for _, task := range taskModels {
			tasks = append(tasks, TaskModel2Dto(task))
		}
	} else {
		tasks = make([]any, 0)
	}
	respBody, err = common.Marshal(dto.TaskResponse[[]any]{
		Code: "success",
		Data: tasks,
	})
	return
}

func sunoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("id")
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2Dto(originTask),
	})
	return
}

func videoFetchByIDRespBodyBuilder(c *gin.Context) (respBody []byte, taskResp *dto.TaskError) {
	taskId := c.Param("task_id")
	if taskId == "" {
		taskId = c.GetString("task_id")
	}
	userId := c.GetInt("id")

	originTask, exist, err := model.GetByTaskId(userId, taskId)
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError)
		return
	}
	if !exist {
		taskResp = service.TaskErrorWrapperLocal(errors.New("task_not_exist"), "task_not_exist", http.StatusBadRequest)
		return
	}

	isOpenAIVideoAPI := strings.HasPrefix(c.Request.RequestURI, "/v1/videos/")

	// Gemini/Vertex 支持实时查询：用户 fetch 时直接从上游拉取最新状态
	if realtimeResp := tryRealtimeFetch(originTask, isOpenAIVideoAPI); len(realtimeResp) > 0 {
		respBody = realtimeResp
		return
	}

	// OpenAI Video API 格式: 走各 adaptor 的 ConvertToOpenAIVideo
	if isOpenAIVideoAPI {
		adaptor := GetTaskAdaptor(originTask.Platform)
		if adaptor == nil {
			taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("invalid channel id: %d", originTask.ChannelId), "invalid_channel_id", http.StatusBadRequest)
			return
		}
		if converter, ok := adaptor.(channel.OpenAIVideoConverter); ok {
			openAIVideoData, err := converter.ConvertToOpenAIVideo(originTask)
			if err != nil {
				taskResp = service.TaskErrorWrapper(err, "convert_to_openai_video_failed", http.StatusInternalServerError)
				return
			}
			// 别名模型：converter 返回的是上游原始回执（上游模型名 + 上游成片直链 +
			// 上游成本），必须换成对外口径，别名才不会被反推出真实上游。
			respBody = redactAliasOpenAIVideo(originTask, openAIVideoData)
			return
		}
		taskResp = service.TaskErrorWrapperLocal(fmt.Errorf("not_implemented:%s", originTask.Platform), "not_implemented", http.StatusNotImplemented)
		return
	}

	// 通用 TaskDto 格式
	respBody, err = common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: TaskModel2Dto(originTask),
	})
	if err != nil {
		taskResp = service.TaskErrorWrapper(err, "marshal_response_failed", http.StatusInternalServerError)
	}
	return
}

// tryRealtimeFetch 尝试从上游实时拉取 Gemini/Vertex 任务状态。
// 仅当渠道类型为 Gemini 或 Vertex 时触发；其他渠道或出错时返回 nil。
// 当非 OpenAI Video API 时，还会构建自定义格式的响应体。
func tryRealtimeFetch(task *model.Task, isOpenAIVideoAPI bool) []byte {
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		return nil
	}
	if channelModel.Type != constant.ChannelTypeVertexAi && channelModel.Type != constant.ChannelTypeGemini {
		return nil
	}

	baseURL := channelModel.GetBaseURL()
	proxy := channelModel.GetSetting().Proxy
	adaptor := GetTaskAdaptor(constant.TaskPlatform(strconv.Itoa(channelModel.Type)))
	if adaptor == nil {
		return nil
	}

	resp, err := adaptor.FetchTask(baseURL, channelModel.Key, map[string]any{
		"task_id": task.GetUpstreamTaskID(),
		"action":  task.Action,
	}, proxy)
	if err != nil || resp == nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}

	ti, err := adaptor.ParseTaskResult(body)
	if err != nil || ti == nil {
		return nil
	}

	snap := task.Snapshot()

	// 将上游最新状态更新到 task
	if ti.Status != "" {
		task.Status = model.TaskStatus(ti.Status)
	}
	if ti.Progress != "" {
		task.Progress = ti.Progress
	}
	if strings.HasPrefix(ti.Url, "data:") {
		// data: URI — kept in Data, not ResultURL
	} else if ti.Url != "" {
		task.PrivateData.ResultURL = ti.Url
	} else if task.Status == model.TaskStatusSuccess {
		// No URL from adaptor — construct proxy URL using public task ID
		task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
	}

	if !snap.Equal(task.Snapshot()) {
		_, _ = task.UpdateWithStatus(snap.Status)
	}

	// OpenAI Video API 由调用者的 ConvertToOpenAIVideo 分支处理
	if isOpenAIVideoAPI {
		return nil
	}

	// 非 OpenAI Video API: 构建自定义格式响应
	format := detectVideoFormat(body)
	out := map[string]any{
		"error":    nil,
		"format":   format,
		"metadata": nil,
		"status":   mapTaskStatusToSimple(task.Status),
		"task_id":  task.TaskID,
		// url 走对外口径：GetResultURL() 在没有产物时会回退到 FailReason 原文，
		// 那是失败原因不是下载地址，原样给下游等于换个字段报出真实上游。
		"url": publicResultURL(task, task.GetResultURL()),
	}
	respBody, _ := common.Marshal(dto.TaskResponse[any]{
		Code: "success",
		Data: out,
	})
	return respBody
}

// detectVideoFormat 从 Gemini/Vertex 原始响应中探测视频格式
func detectVideoFormat(rawBody []byte) string {
	var raw map[string]any
	if err := common.Unmarshal(rawBody, &raw); err != nil {
		return "mp4"
	}
	respObj, ok := raw["response"].(map[string]any)
	if !ok {
		return "mp4"
	}
	vids, ok := respObj["videos"].([]any)
	if !ok || len(vids) == 0 {
		return "mp4"
	}
	v0, ok := vids[0].(map[string]any)
	if !ok {
		return "mp4"
	}
	mt, ok := v0["mimeType"].(string)
	if !ok || mt == "" || strings.Contains(mt, "mp4") {
		return "mp4"
	}
	return mt
}

// mapTaskStatusToSimple 将内部 TaskStatus 映射为简化状态字符串
func mapTaskStatusToSimple(status model.TaskStatus) string {
	switch status {
	case model.TaskStatusSuccess:
		return "succeeded"
	case model.TaskStatusFailure:
		return "failed"
	case model.TaskStatusQueued, model.TaskStatusSubmitted:
		return "queued"
	default:
		return "processing"
	}
}

// TaskModel2Dto 面向下游客户端：别名模型必须遮住真实上游。
func TaskModel2Dto(task *model.Task) *dto.TaskDto {
	out := buildTaskDto(task)
	// 文案脱敏对**所有模型**生效（老板口径：有渠道的直接说「上游」）：
	// 地址一律摘掉，供应商词（youzan / aliyun / dashscope …）一律换成「上游」。
	// 上游模型名只在别名模型下替换 —— 非别名模型提到客户自己买的模型名是正常的。
	//
	// 内部改派线路代号（"T3 线路生成失败：…" / "改派线路产物物化失败：…"）
	// 与网络层错误码（net::ERR_HTTP2_PROTOCOL_ERROR …）也一并换成中性表述
	//（2026-12-08 老板口径）。
	//
	// 为什么必须在这里也做一次：任务失败原因是**客户直接可见**的字段
	// （客户在自己任务列表里看 fail_reason）。生产实测 tasks 表里
	// fail_reason = "T3 线路生成失败：…" / "改派线路产物物化失败：…"，
	// 不脱敏就等于把内部调度代号递到客户手上。
	out.FailReason = model.RedactUpstreamPlatformWords(model.RedactNetworkError(model.RedactInternalRouteShell(model.RedactUpstreamText(out.FailReason, task.PublicModelName()))))
	redactAliasTaskUpstream(out, task)
	// 模型名单独兜一层，不受别名白名单约束：条件路由改派过就必须换回源模型名，
	// 哪怕目标模型不是别名（规则一 → seedance-2-5 就不在白名单里）。
	redactRouteOriginModel(out, task)
	// 渠道痕迹最后清：channel_id / platform / upstream_model_name 都是货源线索，
	// 客户不需要知道任务跑在哪条渠道上。
	redactChannelInfo(out, task)
	// 内部占位符 → 本站 /content 代理地址。
	//
	// 为什么必须换：占位符（cos-proxy://…）是**内部协议**，客户端拿到没法下载。
	// 它出现在「下载地址」字段里等于交付失败 —— 而用户已经为这条成片付过钱了。
	//
	// 为什么放在这里而不是 buildTaskDto：管理员界面（TaskModel2DtoForAdmin）
	// 要看到库里的原文（排查产物落在哪个桶/路径），不在这儿换。
	//
	// 别名模型的 ResultURL 已在上一步重设成本站代理地址，不是占位符，这里不动。
	if taskcommon.IsResultURLProxyMarker(out.ResultURL) {
		out.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
	}
	// result_url 兜底脱敏：GetResultURL() 在没有产物时会**回退到 FailReason 原文**，
	// 而 FailReason 里带的是上游原文（"youzan wan3 rejected ... https://…"）。
	// 那是失败原因，不是下载地址 —— 换个字段继续报出真实上游等于没脱敏。
	//
	// 成功任务的 result_url 是**交付地址**，不能动：客户要拿它下载成片，
	// 摘了等于交付失败（非别名模型的直链切不切本站代理，见 pending 决策）。
	out.ResultURL = publicResultURL(task, out.ResultURL)
	return out
}

// publicResultURL 计算对外可见的成片地址。
//
// 分状态处理：
//
//   - 成功：原样保留。result_url 是客户下载成片的地址，摘掉等于交付失败。
//     （别名模型的地址在 redactAliasTaskUpstream 里已改成本站 /content 代理，
//     天然不含上游域名。）
//   - 非成功：**置空**。GetResultURL() 在没有产物时会回退到 FailReason 原文，
//     那是失败原因不是下载地址，留着等于换个字段继续报出真实上游
//     （"youzan wan3 rejected ... https://dashscope-result.oss-*.aliyuncs.com/…"）。
//     失败原因由 fail_reason 字段承载，那边已经脱敏过。
//
// 口径与别名模型一致（redactAliasTaskUpstream 对非成功任务也是置空），
// 避免出现「别名模型藏了、非别名模型没藏」的差别待遇。
func publicResultURL(task *model.Task, current string) string {
	if task == nil {
		return current
	}
	if task.Status == model.TaskStatusSuccess {
		return current
	}
	return ""
}

// TaskModel2DtoForAdmin 面向管理员界面：保留上游原文，方便排查真实货源。
// 管理员手里的原文来自数据库与 GetAllLogs，这里不用遮。
func TaskModel2DtoForAdmin(task *model.Task) *dto.TaskDto {
	return buildTaskDto(task)
}

func buildTaskDto(task *model.Task) *dto.TaskDto {
	return &dto.TaskDto{
		ID:         task.ID,
		CreatedAt:  task.CreatedAt,
		UpdatedAt:  task.UpdatedAt,
		TaskID:     task.TaskID,
		Platform:   string(task.Platform),
		UserId:     task.UserId,
		Group:      task.Group,
		ChannelId:  task.ChannelId,
		Quota:      task.Quota,
		Action:     task.Action,
		Status:     string(task.Status),
		FailReason: task.FailReason,
		ResultURL:  task.GetResultURL(),
		ResultText: task.PrivateData.ResultText,
		SubmitTime: task.SubmitTime,
		StartTime:  task.StartTime,
		FinishTime: task.FinishTime,
		Progress:   task.Progress,
		Properties: task.Properties,
		Username:   task.Username,
		Data:       task.Data,
	}
}

// redactAliasTaskUpstream 把「上游别名模型」的真实上游从下游可见字段里抹掉。
//
// 为什么要抹：别名模型对外是 seedance2.5-特惠，但下游能从这些字段反推真实货源：
//   - properties.upstream_model_name = 上游模型名（wan-3.0）
//   - data = 上游原始回执（上游任务号、上游成本 billing_amount、上游成片地址）
//   - fail_reason = 上游失败文案
//   - result_url = 成片直链（上游存储域名 + hailuo-video 货源目录）
//
// 只在出口层（DTO 构造）做：数据库里保留原文，管理员排障仍能看到真实上游；
// 换渠道重试与 AutoBan 判定读的是上游原文，不受影响。
func redactAliasTaskUpstream(out *dto.TaskDto, task *model.Task) {
	// 口径按**用户请求的源模型**判断，不是改派后的目标模型。
	//
	// 为什么：条件路由把 seedance2.5-特惠 改派到 seedance-2-5（规则一）时，
	// 目标模型不在 upstreamAliasModels 里 —— 用 OriginModelName 判断会直接 return，
	// 于是 data（含上游 OSS 签名直链）、fail_reason、result_url 全部原样漏给下游。
	// 用户请求的既然是别名，对外就该按别名口径遮，改派一次不能把白名单绕过去。
	origin := task.PublicModelName()
	if !model.IsUpstreamAliasModel(origin) {
		return
	}
	// properties：上游模型名直接换成对外名，字段结构保持不变
	props := task.Properties
	props.UpstreamModelName = origin
	out.Properties = props
	// fail_reason：上游失败文案脱敏 —— 字样换成中性词，上游地址整个摘掉。
	// 交付地址已改走本站代理，文案里再留一个上游地址没有任何用途。
	// 基于 out.FailReason（已在入口摘过一遍地址），不是 task.FailReason。
	out.FailReason = model.RedactNetworkError(model.RedactInternalRouteShell(model.RedactUpstreamText(out.FailReason, origin)))
	// data：上游原始回执整体不给下游 —— 里面有上游任务号、上游成本和上游地址，
	// 都不是下游该知道的；前端只用 data 渲染 Suno 音频片段，视频任务不依赖它。
	out.Data = nil
	// result_url：这个字段只放「下载地址」。
	//   - 成功任务：成片直链改指向本站 /content 代理。直链里带着上游存储域名与
	//     货源目录（R2 域名 + hailuo-video 路径），原样给下游等于直接报出真实上游
	//     是谁；代理回源的是库里的原始地址，交付行为不变（管理员仍看得到原始直链），
	//     只是多一跳本站带宽。
	//   - 未完成 / 失败任务：置空。GetResultURL() 在没有产物时会回退到 FailReason，
	//     而失败文案里带的是上游原文（"model aliyun:wan-3.0 ..."）—— 留在
	//     「下载地址」字段里等于换个字段继续报出真实上游。失败原因由 fail_reason 承载。
	//     （非别名模型走 TaskModel2Dto 里的 publicResultURL，同样置空。）
	if task.Status == model.TaskStatusSuccess && out.ResultURL != "" && task.TaskID != "" {
		out.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
	} else if task.Status != model.TaskStatusSuccess {
		out.ResultURL = ""
	}
}

// redactRouteOriginModel 把对外可见的模型名换回用户真正请求的源模型。
//
// 为什么需要独立一层（不并进 redactAliasTaskUpstream）：
// 那个函数以「源模型是不是别名」为开关，而模型名这一项**无论是不是别名**都必须换 ——
// 将来若把路由规则挂到别的模型上，也不会因为不在白名单里就把改派泄露出去。
//
// 覆盖 properties.origin_model_name：客户在任务列表（/api/task/self）里直接看得到它，
// 那是他最容易发现「我调 A 却被记成 B」的地方。
func redactRouteOriginModel(out *dto.TaskDto, task *model.Task) {
	if task == nil || task.PrivateData.RouteOriginModel == "" {
		return
	}
	props := task.Properties
	props.OriginModelName = task.PrivateData.RouteOriginModel
	out.Properties = props
}

// redactChannelInfo 清掉任务 DTO 里的渠道痕迹。
//
// 口径（2026-10-30 老板定）：**有渠道的，对外一律说「上游」或者干脆不给**。
// 客户不需要知道任务跑在哪条渠道上 —— 知道了他就能反推货源、比价、
// 甚至绕过我们直接找上游。
//
// ⚠️ 改这个函数之前，先看 relay/seedance25_tehui_channel_hide_test.go ——
// 那里把每一条清理规则都变成了断言，并写清了为什么不能删。三个要点：
// 客户最常看到的别名是 seedance2.5-特惠，底层是渠道 17「有赞 Wan3」(type 63)；
// platform 不是"平台名"而是**渠道类型编号**，"63" 对着渠道表一查就是货源；
// 给 dto.TaskDto 加字段会让信息绕过本函数直接序列化出去（TestTaskDto_字段清单守卫会拦）。
//
//   - channel_id：一看编号就能对上渠道，置 0。
//
//   - platform：其实是**渠道类型编号**（"63" = 有赞 Wan3），直接换成「上游」。
//     为什么不置空：前端任务日志列要拿它做 i18n 显示（t(log.platform)），
//     清空会显示成空白；suno 保留原值 —— 那是公开产品线，且前端按
//     log.platform === 'suno' 判断要不要渲染音频播放器。
//
//   - properties.upstream_model_name：上游真实模型名（"wan-3.0"），
//     换回对外模型名，字段结构保持不变。
func redactChannelInfo(out *dto.TaskDto, task *model.Task) {
	// Suno / Midjourney 的 data 是**交付物**（音频片段 / 图片），必须留；
	// 其余（视频任务）的 data 是上游原始回执，前端不读，清掉。
	keepsData := out.Platform == string(constant.TaskPlatformSuno) ||
		out.Platform == string(constant.TaskPlatformMidjourney)
	out.ChannelId = 0
	if out.Platform != string(constant.TaskPlatformSuno) {
		out.Platform = "上游"
	}
	if !keepsData {
		// data 存的是**上游完整响应体**（task_polling.go: task.Data = responseBody），
		// 里面有上游任务号、上游成本 billing_amount、上游成片直链、480P 原片 sourceUrl
		// —— 全是渠道痕迹。前端只在 Suno 音频场景读它（task-logs-columns.tsx 按
		// platform === 'suno' 判断），视频任务不依赖，整体清掉。
		out.Data = nil
	}
	if task == nil {
		return
	}
	// 从 out 上取（不是 task.Properties）：前面 redactRouteOriginModel 已经把
	// OriginModelName 换回源模型了，从 task 重新取会把那次改写覆盖掉。
	props, ok := out.Properties.(model.Properties)
	if !ok {
		return
	}
	props.UpstreamModelName = task.PublicModelName()
	out.Properties = props
}

// redactAliasOpenAIVideo 把 OpenAI Video 响应体换成对外口径。
//
// 分两层：
//
//	① 模型名换回源模型 —— **所有模型**都做。条件路由改派过就必须换，
//	   否则 GET /v1/videos/{id} 直接把改派结果告诉客户端。
//	② 上游回执重建（url / task_id / 成本 / error）—— 只对**别名模型**做。
//	   别名模型的 ConvertToOpenAIVideo 返回的是上游原始回执，里面有
//	   "model": "wan-3.0"、"url"（上游成片直链）、"billing_amount"（上游成本）。
//	   任何一项漏出去，别名就白起了。
//
// 非别名模型除模型名外逐字返回原响应体：它们的回执本来就是对外的，
// 遮了只会让客户端拿不到信息。
func redactAliasOpenAIVideo(task *model.Task, raw []byte) []byte {
	// 同 redactAliasTaskUpstream：按**用户请求的源模型**判断是否别名。
	// 否则规则一改派到 seedance-2-5 后白名单失效，上游回执（model / url /
	// billing_amount）会原样返回给客户端 —— 客户用 OpenAI SDK 一眼就看到。
	origin := task.PublicModelName()
	if !model.IsUpstreamAliasModel(origin) {
		// 非别名模型：换模型名 + 脱敏错误文案，别的不动。
		//
		// 为什么要单独处理：客户调 seedance2.5-特惠 被改派到 seedance-2-5 时，
		// 源模型是别名（走重建分支）；但反过来 —— 客户直接调一个**非别名**模型、
		// 而它恰好是改派目标时，Properties.OriginModelName 就是目标模型名，
		// 直接返回会把改派说出去。
		//
		// 错误文案也要脱敏：各 adaptor 的 ConvertToOpenAIVideo 会把上游原文塞进
		// error.message（"youzan wan3 rejected ... https://dashscope-result.oss-*.aliyuncs.com"），
		// 那是上游渠道痕迹，对客户一律说「上游」。
		return replaceOpenAIVideoModel(raw, origin)
	}
	video := task.ToOpenAIVideo()
	// model：ToOpenAIVideo 取的是 Properties.OriginModelName（= 改派后的目标模型），
	// 必须换回源模型名，否则 GET /v1/videos/{id} 直接把改派结果告诉客户端。
	video.Model = origin
	// 兼容字段 task_id：上游回执里放的是**上游任务号**，必须换成对外任务号。
	video.TaskID = task.TaskID
	// ToOpenAIVideo() 预置的 url 取的是原始直链（非成功任务还会回退到 FailReason），
	// 先删掉再按对外口径重设。
	delete(video.Metadata, "url")
	if task.Status == model.TaskStatusSuccess && strings.TrimSpace(task.GetResultURL()) != "" && task.TaskID != "" {
		video.SetMetadata("url", taskcommon.BuildProxyURL(task.TaskID))
	}
	if task.Status == model.TaskStatusFailure {
		// 上游回执里只有提交时的快照（真正的原因在 fail_reason），失败原因在这里补上，
		// 否则客户端只会看到一个永远停在 queued 的任务。
		video.Error = &dto.OpenAIVideoError{
			Message: model.RedactUpstreamPlatformWords(model.RedactNetworkError(model.RedactInternalRouteShell(model.RedactUpstreamText(task.FailReason, origin)))),
		}
	}
	encoded, err := common.Marshal(video)
	if err != nil {
		// 兜底：编不出来就退回原文，绝不把下游的响应体搞坏
		return raw
	}
	return encoded
}

// replaceOpenAIVideoModel 只把响应体里的 model 字段换成对外模型名，
// 并对错误文案做脱敏，其余逐字保留。
//
// 为什么需要它：非别名模型的 ConvertToOpenAIVideo 返回的是上游原始回执，
// 不能整体重建（会丢掉客户端需要的字段），但其中的 "model" 字段在条件路由
// 改派过时是**目标模型名** —— 直接返回等于告诉客户「你调 A、实际跑 B」。
//
// 为什么还要脱敏 error.message：各 adaptor 都会把上游失败原文塞进 error.message
// （"youzan wan3 rejected ... https://dashscope-result.oss-*.aliyuncs.com"）。
// 那是渠道痕迹，对客户一律说「上游」（老板口径 2026-10-30）。
//
// 解析失败就原样返回：绝不能因为脱敏把下游的响应体搞坏。
func replaceOpenAIVideoModel(raw []byte, publicModel string) []byte {
	if publicModel == "" {
		return raw
	}
	var video dto.OpenAIVideo
	if err := common.Unmarshal(raw, &video); err != nil {
		return raw
	}
	changed := false
	if video.Model != publicModel {
		video.Model = publicModel
		changed = true
	}
	if video.Error != nil && video.Error.Message != "" {
		redacted := model.RedactUpstreamPlatformWords(model.RedactNetworkError(model.RedactInternalRouteShell(model.RedactUpstreamText(video.Error.Message, publicModel))))
		if redacted != video.Error.Message {
			video.Error.Message = redacted
			changed = true
		}
	}
	if !changed {
		return raw
	}
	encoded, err := common.Marshal(video)
	if err != nil {
		return raw
	}
	return encoded
}

// applyRouteBillingSeconds 给改派过的请求补上「源模型口径的计费秒数」。
//
// 为什么需要：计费按**客户请求的源模型**算（见 RelayInfo.BillingModelName），
// 源模型按秒计价。而改派到豆包后 adaptor 换成 manwu，它对按次模型返回 nil 倍率 ——
// 没有 seconds，30 秒的请求会只按 1 秒收钱（¥0.20 而不是 ¥6.00）。
//
// 秒数由路由中间件在判定命中时记进 context（就是它用来判定的那个值），
// 这里只在 adaptor **没给** seconds 时补：
//   - 比例规则（9:16 → wan3）的 adaptor 本来就会给 seconds，不会被覆盖
//   - 未改派时直接跳过，非路由请求零影响
//
// ⚠️ **按次档必须跳过**（2026-11-02 上架 seedance2.5-活动 时加的）：
//
//	seedance2.5-活动 是按次档（¥4.5/条，与时长无关；2026-11-11 起支持 2-30 秒），
//	母本 seedance2.5-特惠是按秒档（¥0.20/秒）。两者共用同一条路由规则（30 秒 → 豆包链路），
//	所以活动版也会被改派，也就会走到这里。
//
//	按次档补 seconds 的后果是**超收 30 倍**：¥4.5 × 30 = ¥135。
//	而且没有任何报错 —— 只能靠客户投诉 + 对账发现。
//
//	判据走**能力组**（constant.IsSeedance25PerCall）而不是 PriceData.UsePrice：
//	母本（按秒）**也**配了 ModelPrice，UsePrice 为 true —— 它区分不了按次与按秒。
//	能力组是「谁是这一族 + 谁按次计费」的唯一来源，与 billingModelName() 同源，
//	新增按次档位时自动生效。
//
//	为什么不能只靠 TASK_PRICE_PATCH 环境变量：那需要改 compose env 并**重启容器**
//	（它是 env 不是 option，见 common/init.go），代码层兜底不依赖运维动作。
//	两条路都要走 —— env 那条还负责让日志文案与轮询阶段的按次结算口径正确。
func applyRouteBillingSeconds(c *gin.Context, info *relaycommon.RelayInfo) {
	if info == nil || info.RouteOriginModel == "" {
		return
	}
	// 按次档：计费口径就是「一口价」，不乘任何时长倍率。
	//
	// 判据用 BillingModelName()（= 源模型 = 计费口径），**不是** OriginModelName
	// （= 实际执行的模型）—— 改派后两者不同，用错会导致口径跟着调度策略漂移。
	// 判据本身走 constant.IsTaskPerCallModel（覆盖能力组 + TASK_PRICE_PATCH），
	// 与计费链其它三处保持同一口径。
	if isPerCallBilling(info) {
		return
	}
	// 兜底重发：目标 adaptor 会按它自己的口径给 seconds（例如 m3 只给输出秒数），
	// 这里以失败前源模型口径算好的秒数为准强制覆盖（含参考视频秒数）。
	if override, ok := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSecondsOverride); ok && override > 0 {
		info.PriceData.AddOtherRatio("seconds", override)
		return
	}
	if _, hasSeconds := info.PriceData.OtherRatios["seconds"]; hasSeconds {
		return
	}
	seconds, ok := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSeconds)
	if !ok || seconds <= 0 {
		return
	}
	info.PriceData.AddOtherRatio("seconds", seconds)
}

// applyRouteBillingSizeRatio 用「源模型口径的 size 倍率」覆盖目标 adaptor 给的倍率。
//
// 为什么需要（规则六：短时长 → 有赞标准版，2026-11-13）：
//
//	改派目标的 adaptor 与源模型的档位差价可能不一致。改派时中间件把
//	源模型口径的倍率记进 context（ContextKeyRouteBillingSizeRatio），
//	这里用它覆盖目标的档位倍率 —— 相乘在 1.0 上看似无害，但目标 adaptor
//	一旦给出非 1 的倍率，两套定价会被叠成四不像，覆盖是唯一自洽的语义。
//
// 为什么是**覆盖**而不是相乘：adaptor 给的倍率是「目标模型的档位差价」，
// 与源模型的档位差价是同一维度的东西，不是两个可叠加的倍率。
//
// 只在中间件**真的记了**倍率时生效；规则六 2026-11-13 起目标换成心笔内链
// （恒交付 720P、复合价一口），改派时不再记这个键 —— 心笔交付 720P 就按
// 720P 计价，降档必须降价，不能用倍率把 1080P 的价收回来。键保留：
// 将来有「目标 adaptor 给不出源模型档位差价」的改派还可以用。
func applyRouteBillingSizeRatio(c *gin.Context, info *relaycommon.RelayInfo) {
	if info == nil || info.RouteOriginModel == "" {
		return
	}
	// 按次档：一口价，不接收任何倍率（与 applyRouteBillingSeconds 同口径）。
	// 覆盖成 1.5 会把 ¥4.5/次 乘歪。
	if isPerCallBilling(info) {
		return
	}
	ratio, ok := common.GetContextKeyType[float64](c, constant.ContextKeyRouteBillingSizeRatio)
	if !ok || ratio <= 0 {
		return
	}
	info.PriceData.AddOtherRatio("size", ratio)
}

// suppressRouteTaskRatios 清空「目标 adaptor 给出的计费倍率」。
//
// 只在路由层显式标记了 ContextKeyRouteSuppressTaskRatios 时生效 ——
// 标记方是规则五的 CapCut 备选链路（源模型一口价，目标 adaptor 按秒给倍率）。
//
// ⚠️ 必须放在 mergeEstimatedRatios / applyRouteBillingSeconds /
// applyRouteBillingSizeRatio **之后**、applyBillingRatios **之前**：
// 前面三步都可能写入倍率，清早了会被它们补回来。
func suppressRouteTaskRatios(c *gin.Context, info *relaycommon.RelayInfo) {
	if c == nil || info == nil {
		return
	}
	if !common.GetContextKeyBool(c, constant.ContextKeyRouteSuppressTaskRatios) {
		return
	}
	if len(info.PriceData.OtherRatios) == 0 {
		return
	}
	logger.LogInfo(c, fmt.Sprintf(
		"计费：改派到一口价交付的链路，忽略目标 adaptor 的计费倍率 %v（计费口径 %s）",
		info.PriceData.OtherRatios, info.BillingModelName()))
	info.PriceData.OtherRatios = nil
}

// applyTaskOtherRatios 把时长/分辨率等附加倍率乘到任务预扣额度上。
//
// 不变量：**结果与 map 遍历顺序无关**。倍率全部乘完再取整，而不是边遍历边 int()，
// 否则 Go map 的随机迭代序会让同一个请求两次扣费不同（详见调用处注释）。
func applyTaskOtherRatios(quota int, ratios map[string]float64) int {
	multiplier := 1.0
	for _, ratio := range ratios {
		multiplier *= ratio
	}
	if multiplier == 1.0 {
		return quota
	}
	return int(float64(quota) * multiplier)
}
