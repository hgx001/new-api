package megabyai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	tasksora "github.com/QuantumNous/new-api/relay/channel/task/sora"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// TaskAdaptor 是一个 facade：megabyai 上游走 openai-video 协议
// （POST {base}/v1/videos 提交，GET {base}/v1/videos/{id} 轮询），
// 因此转发 / 轮询 / 转换大部分复用 Sora 适配器，本文件只覆盖三处：
//
//  1. EstimateBilling 按模型分档 —— sd-2.5 是固定按次价（返回 nil，禁止带入 Sora 的
//     seconds/size 倍率，否则会按秒多扣费）；wan-3.0 是「按次 + 分辨率档」，
//     只带 size 倍率（上游按次计费，时长不参与计价）。
//  2. BuildRequestBody 对 wan-3.0 走上游「统一参数」契约（duration / ratio / resolution /
//     referenceImages ...），不把原始 JSON 透传过去。
//  3. ParseTaskResult 做成容错的 —— 上游的成片地址与错误字段形状都不固定，
//     严格解析一旦失败，任务会永远停在非终态：既看不到失败原因，也永远退不了款。
type TaskAdaptor struct {
	taskcommon.BaseBilling
	sub channel.TaskAdaptor
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.sub = &tasksora.TaskAdaptor{}
	a.sub.Init(info)
}

func (a *TaskAdaptor) ensureSub() {
	if a.sub != nil {
		return
	}
	a.sub = &tasksora.TaskAdaptor{}
}

// usesUnifiedContract 判断本次请求是不是走上游「统一参数」契约的模型。
//
// wan-3.0 与它的对外别名 seedance2.5-特惠 都走这套契约：入参翻译成
// duration / ratio / resolution / referenceImages ...，不透传原始 JSON。
//
// ⚠️ 用**精确集合**判断而不是前缀：站内相近的 seedance 模型名很多，
// 前缀匹配会误命中别家渠道的枚举表。
func usesUnifiedContract(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	return megabyaiUnifiedContractModels[info.OriginModelName]
}

// isResolutionTiered 判断本次请求是不是**按分辨率档计价**。
//
// wan-3.0 是按次 + 分辨率档（480p ¥2.4 / 720p ¥3.0 / 1080p ¥4.0）；
// seedance2.5-特惠 是固定 ¥3.0/条，与分辨率、时长都无关。
func isResolutionTiered(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	return megabyaiResolutionTierModels[info.OriginModelName]
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	a.ensureSub()
	if !usesUnifiedContract(info) {
		return a.sub.ValidateRequestAndSetAction(c, info)
	}
	if taskErr := a.sub.ValidateRequestAndSetAction(c, info); taskErr != nil {
		return taskErr
	}
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	// 平台 Sora 语义会让 input_reference 覆盖整个 images 数组；wan-3.0 支持多参考图，
	// 两者并存时必须把 images 合并回来，否则用户付了钱却丢了自己的参考图。
	if restored, ok := wan30RestoreImages(c, req); ok {
		req = restored
		relaycommon.StoreTaskRequest(c, info, info.Action, req)
	}
	// 分辨率必须在本地归一：按分辨率档计价的模型猜错档位就是少收钱；
	// 锁定档位的模型（seedance2.5-特惠）只认自己那一档，给别的档位直接 400；
	// T3-seedance-2.5 只有 720p 一档，传 480p/1080p 也必须 400。
	caps := capabilityFor(info.OriginModelName)
	tier, locked := megabyaiLockedTierModels[info.OriginModelName]
	var resolution string
	if locked {
		resolution, err = resolveLockedResolution(req, tier)
	} else {
		resolution, err = resolveMegabyaiResolution(req, caps)
	}
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_resolution", http.StatusBadRequest)
	}
	// 时长同理：锁定时长只认自己那一档；有区间的模型（T3：4–30 秒、m5：4–15 秒）越界直接 400。
	var resolvedDuration *int
	if locked {
		if _, err := wan30LockedDuration(req, tier); err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
	} else {
		resolvedDuration, err = resolveMegabyaiDuration(req, caps)
		if err != nil {
			return service.TaskErrorWrapperLocal(err, "invalid_duration", http.StatusBadRequest)
		}
	}
	// 按秒计费的档位（m5 两档）**必须**拿到确定秒数：
	// ・不给 → 上游用自己的默认值，而我们只按「1 秒」算钱（少收，且客户看不到）；
	// ・自己编一个默认值 → 客户没说多久，却被按我们编的秒数收费（多收）。
	// 两种都是静默错价，所以缺时长直接 400，不猜。
	if megabyaiPerSecondModels[info.OriginModelName] {
		if resolvedDuration == nil || *resolvedDuration <= 0 {
			return service.TaskErrorWrapperLocal(
				fmt.Errorf("duration is required for %s (%d-%d seconds)", info.OriginModelName, caps.MinSeconds, caps.MaxSeconds),
				"invalid_duration", http.StatusBadRequest)
		}
		c.Set(wan30DurationContextKey, *resolvedDuration)
	}
	if _, videos, _, err := buildMegabyaiMedia(req, caps); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_input_reference", http.StatusBadRequest)
	} else if megabyaiRefVideoSecondsBilledModels[info.OriginModelName] {
		// 这类档位上游把「参考视频总秒数」按同价计入计费时长（m1 两档）。
		// 一次探测同时产两件事：计费秒数与单条限长；探测失败必须 fail-loud ——
		// EstimateBilling 没有错误返回值，拿不到秒数就只能白送成本。
		refSeconds, probeErr := probeMegabyaiReferenceVideoBillingSeconds(videos)
		if probeErr != nil {
			return service.TaskErrorWrapperLocal(probeErr, "invalid_input_reference", http.StatusBadRequest)
		}
		c.Set(wan30ReferenceVideoSecondsContextKey, refSeconds)
		// 参考视频会改变 Seedance 2.6 的单价；把「有没有」记进 context，
		// EstimateBilling 用同一份判定乘倍率（不重新解析，避免两处漂移）。
		c.Set(wan30HasReferenceVideoContextKey, len(videos) > 0)
	} else if guardErr := checkWan30ReferenceVideoSeconds(videos); guardErr != nil {
		return service.TaskErrorWrapperLocal(guardErr, "invalid_input_reference", http.StatusBadRequest)
	} else {
		// 参考视频会改变 Seedance 2.6 的单价；把「有没有」记进 context，
		// EstimateBilling 用同一份判定乘倍率（不重新解析，避免两处漂移）。
		c.Set(wan30HasReferenceVideoContextKey, len(videos) > 0)
	}
	// 解析出的档位写进 context：EstimateBilling 复用它，
	// 保证「计费档位」与「实际下发档位」永远是同一个值。
	c.Set(wan30ResolutionContextKey, resolution)
	return nil
}

// EstimateBilling 返回计费倍率。
//
//   - sd-2.5：固定按次价 → nil（禁止带入 seconds/size，否则会按秒多扣费）。
//   - wan-3.0：上游按次计价（时长不参与），只有分辨率档参与 → **只给 size**。
//   - T3-seedance-2.5：唯一档位 720p、一口价 → nil（带 size 会乘多重倍率）。
//   - seedance-2.0-fast-m5 / seedance-2.0-m5：上游**按秒** + 分辨率档 → size + seconds。
//   - seedance-2.0-fast-m1 / seedance-2.0-m1：同样是按秒 + 分辨率档，**且**参考视频
//     总秒数与生成时长同价并入计费 → size + seconds（seconds 已含参考视频秒数）。
//   - seedance-2.6-m3：上游**按秒** + 分辨率档，且带参考视频时单价更高 → size（含
//     参考视频加成倍率）+ seconds。
//   - seedance2.5-特惠：固定 ¥3.0/条 → nil（不按分辨率分档，也不乘时长）。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	if info == nil {
		return nil
	}
	perSecond := megabyaiPerSecondModels[info.OriginModelName]
	if !perSecond && !isResolutionTiered(info) {
		return nil
	}
	resolution := ""
	if c != nil {
		if value, ok := c.Get(wan30ResolutionContextKey); ok {
			resolution, _ = value.(string)
		}
	}
	hasReferenceVideo := false
	if c != nil {
		if value, ok := c.Get(wan30HasReferenceVideoContextKey); ok {
			hasReferenceVideo, _ = value.(bool)
		}
	}
	caps := capabilityFor(info.OriginModelName)
	ratio := caps.SizeRatios[resolution]
	if ratio == 0 {
		ratio = caps.SizeRatios[caps.defaultResolution()]
	}
	// Seedance 2.6 等档位上游对「带参考视频」收更高秒价：用同档位的参考视频倍率
	// 覆盖。两者都收敛成「本请求秒价 ÷ 基准价」，与下发档位同源。
	if hasReferenceVideo && len(caps.RefVideoSizeRatios) > 0 {
		if alt := caps.RefVideoSizeRatios[resolution]; alt != 0 {
			ratio = alt
		} else if alt := caps.RefVideoSizeRatios[caps.defaultResolution()]; alt != 0 {
			ratio = alt
		}
	}
	ratios := map[string]float64{}
	if ratio != 0 {
		// 能力表里没配倍率（按次固定价）→ 不带 size 倍率，避免凭空放大/缩小。
		ratios["size"] = ratio
	}
	if perSecond {
		// seconds 只能从 ValidateRequestAndSetAction 写下的 context 取：
		// 那里已经做过「必填 + 4–15 区间」校验，重算一遍反而可能与下发值漂移。
		seconds := 0
		if c != nil {
			if value, ok := c.Get(wan30DurationContextKey); ok {
				if got, okInt := value.(int); okInt && got > 0 {
					seconds = got
				}
			}
		}
		// m1 两档：参考视频秒数按**同价**并入计费秒数（上游口径
		// 「计费时长 = 生成时长 + 全部参考视频的实际总时长」）。
		// 其它按秒档不读这个键（m5 参考视频不计费、m3 只改单价）。
		if megabyaiRefVideoSecondsBilledModels[info.OriginModelName] && c != nil {
			if value, ok := c.Get(wan30ReferenceVideoSecondsContextKey); ok {
				if refSeconds, okInt := value.(int); okInt && refSeconds > 0 {
					seconds += refSeconds
				}
			}
		}
		if seconds > 0 {
			// 拿不到秒数就宁可不给（由调用方按缺省处理），绝不凭空编一个。
			ratios["seconds"] = float64(seconds)
		}
	}
	if len(ratios) == 0 {
		return nil
	}
	return ratios
}

func (a *TaskAdaptor) AdjustBillingOnSubmit(info *relaycommon.RelayInfo, taskData []byte) map[string]float64 {
	a.ensureSub()
	return a.sub.AdjustBillingOnSubmit(info, taskData)
}

func (a *TaskAdaptor) AdjustBillingOnComplete(task *model.Task, taskResult *relaycommon.TaskInfo) int {
	a.ensureSub()
	return a.sub.AdjustBillingOnComplete(task, taskResult)
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	a.ensureSub()
	return a.sub.BuildRequestURL(info)
}

func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	a.ensureSub()
	return a.sub.BuildRequestHeader(c, req, info)
}

// BuildRequestBody 构建提交体。
//
// wan-3.0 走上游「统一参数」契约：把本站通用入参（duration/seconds、size/resolution、
// images/media、audios、seed、ratio）翻译成上游那套字段；
// 其余模型沿用 Sora 适配器的透传行为。
func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	a.ensureSub()
	if !usesUnifiedContract(info) {
		return a.sub.BuildRequestBody(c, info)
	}
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil, err
	}
	tier, locked := megabyaiLockedTierModels[info.OriginModelName]
	caps := capabilityFor(info.OriginModelName)
	var resolution string
	if locked {
		resolution, err = resolveLockedResolution(req, tier)
	} else {
		resolution, err = resolveMegabyaiResolution(req, caps)
	}
	if err != nil {
		return nil, err
	}
	var duration *int
	if locked {
		duration, err = wan30LockedDuration(req, tier)
		if err != nil {
			return nil, err
		}
	} else {
		duration, err = resolveMegabyaiDuration(req, caps)
		if err != nil {
			return nil, err
		}
	}
	images, videos, audios, err := buildMegabyaiMedia(req, caps)
	if err != nil {
		return nil, err
	}
	modelName := resolveMegabyaiUpstreamModel(info)
	// kling-4.5-preview：上游把分辨率编码在 SKU 名里（kling-4.5-480p / -1080p），
	// 必须按解析出的档位重写（见 Kling45PreviewModel 注释）；渠道 model_mapping
	// 对本模型不生效，避免错配导致「按 A 档计费、按 B 档执行」。
	if info.OriginModelName == Kling45PreviewModel {
		modelName = kling45UpstreamModelFor(resolution)
	}
	body := wan30Request{
		Model:           modelName,
		Prompt:          strings.TrimSpace(req.Prompt),
		Duration:        duration,
		Ratio:           resolveWan30Ratio(rawWan30Ratio(c), req),
		Resolution:      resolution,
		Seed:            req.Seed,
		ReferenceImages: images,
		ReferenceVideos: videos,
		ReferenceAudios: audios,
	}
	encoded, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(encoded), nil
}

// resolveMegabyaiUpstreamModel 决定下发给上游的 model 名。
//
// 顺序：
//  1. 渠道 model_mapping 生效时以它为准（管理员可以改上游指向）；
//  2. 没有映射、或映射回自己时用兜底表 —— **别名模型绝不能把对外名原样发给上游**
//     （上游不认识「seedance2.5-特惠」，会直接 400）；
//  3. 兜底到 wan-3.0。
func resolveMegabyaiUpstreamModel(info *relaycommon.RelayInfo) string {
	if info == nil {
		return wan30Model
	}
	upstream := ""
	if info.ChannelMeta != nil {
		upstream = strings.TrimSpace(info.UpstreamModelName)
	}
	if upstream != "" && upstream != info.OriginModelName {
		return upstream
	}
	if mapped, ok := megabyaiUpstreamModels[info.OriginModelName]; ok {
		return mapped
	}
	if upstream != "" {
		return upstream
	}
	return wan30Model
}

// rawWan30Ratio 从原始请求体里取 ratio（本站通用入参里没有 ratio 字段，
// 但客户端习惯直接传，透传给上游时不能丢）。
//
// ⚠️ 2026-11-10：原来只读顶层 "ratio"，漏了 "aspect_ratio" —— 客户端
// 用 aspect_ratio 写法时，这条兜底路也拿不到比例。现在两个字段都读，
// 与 TaskSubmitReq 的顶层字段口径一致。
func rawWan30Ratio(c *gin.Context) string {
	if c == nil {
		return ""
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return ""
	}
	raw, err := storage.Bytes()
	if err != nil || len(raw) == 0 {
		return ""
	}
	var bodyMap map[string]any
	if err := common.Unmarshal(raw, &bodyMap); err != nil {
		return ""
	}
	for _, key := range []string{"ratio", "aspect_ratio"} {
		if ratio, ok := bodyMap[key].(string); ok {
			if ratio = strings.TrimSpace(ratio); ratio != "" {
				return ratio
			}
		}
	}
	return ""
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	a.ensureSub()
	return a.sub.DoRequest(c, info, requestBody)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, err *dto.TaskError) {
	a.ensureSub()
	return a.sub.DoResponse(c, resp, info)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

func (a *TaskAdaptor) FetchTask(baseURL, key string, body map[string]any, proxy string) (*http.Response, error) {
	a.ensureSub()
	return a.sub.FetchTask(baseURL, key, body, proxy)
}

// megaVideoResult 兼容上游多种成片地址字段。
//
// 上游是 new-api 实例，轮询响应里成片地址可能出现在顶层 video_url / url / result_url，
// 也可能嵌在 data / output 里。**这些字段只用于识别「上游确实已出片」**，
// 地址本身一律不透传给客户（见 ParseTaskResult），避免暴露上游存储域名。
type megaVideoResult struct {
	Status     string          `json:"status"`
	TaskStatus string          `json:"task_status"`
	Progress   int             `json:"progress"`
	VideoURL   string          `json:"video_url"`
	URL        string          `json:"url"`
	ResultURL  string          `json:"result_url"`
	FailReason string          `json:"fail_reason"`
	Error      json.RawMessage `json:"error"`
	Data       struct {
		URL       string `json:"url"`
		VideoURL  string `json:"video_url"`
		ResultURL string `json:"result_url"`
		Output    struct {
			VideoURL string `json:"video_url"`
		} `json:"output"`
	} `json:"data"`
	Output struct {
		VideoURL string `json:"video_url"`
	} `json:"output"`
}

// ConvertToOpenAIVideo 把 `GET /v1/videos/{id}` 的响应改写成**对客口径**。
//
// 为什么必须覆盖（2026-11-24 真机发现）：不覆盖时走 Sora 的「透传上游回执」，
// 而上游（newapi.megabyai.cc）的回执里带着三类**不能给客户**的东西：
//
//  1. url / video_url / metadata.final_video_url / metadata.origin_video_url
//     = 它自己的对象存储直链（R2，路径里带 hailuo-video —— 直接报出真实货源）；
//  2. billing_amount / billing_quota / billing_currency = **上游成本**（我们的进货价）；
//  3. metadata.upstream_task_id = 上游任务号。
//
// 客户拿到任何一样都能反推货源与毛利。所以这里不「修补」而是**按白名单重建**：
// 只保留 OpenAI Video 契约里的通用字段（status / progress / seconds / size …），
// 下载地址一律换成本站 /content 代理，失败原因走脱敏。
//
// ⚠️ 新增字段时先想一遍「这个值是不是只能从上游回执里拿」：能自己算的就自己算，
//
//	从上游回执里捡的必须逐项确认不含货源/成本信息。
func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	if task == nil {
		return nil, fmt.Errorf("nil task")
	}
	origin := task.PublicModelName()
	video := dto.NewOpenAIVideo()
	video.ID = task.TaskID
	video.TaskID = task.TaskID // 兼容旧接口字段
	video.Model = origin
	video.Status = task.Status.ToVideoStatus()
	video.SetProgressStr(task.Progress)
	video.CreatedAt = task.CreatedAt
	video.CompletedAt = task.UpdatedAt
	// 规格字段（seconds / size）是客户买的东西，不涉及货源 —— 从上游回执里捡回。
	if len(task.Data) > 0 {
		var spec struct {
			Seconds string `json:"seconds"`
			Size    string `json:"size"`
		}
		if err := common.Unmarshal(task.Data, &spec); err == nil {
			video.Seconds = strings.TrimSpace(spec.Seconds)
			video.Size = strings.TrimSpace(spec.Size)
		}
	}
	switch task.Status {
	case model.TaskStatusSuccess:
		if task.TaskID != "" {
			video.SetMetadata("url", taskcommon.BuildProxyURL(task.TaskID))
		}
	case model.TaskStatusFailure:
		video.Error = &dto.OpenAIVideoError{Message: model.RedactUpstreamText(task.FailReason, origin)}
	}
	encoded, err := common.Marshal(video)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

// ParseTaskResult 解析轮询结果。
//
// 不用 Sora 适配器的严格解析当唯一来源：上游错误字段可能是对象、字符串或自定义结构，
// 严格解析失败会直接抛错，任务就永远停在非终态（看不到失败原因，也退不了款）。
// 这里以 Sora 的解析为底稿，再用容错解析补齐状态、成片地址与失败原因。
func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	a.ensureSub()
	result, err := a.sub.ParseTaskResult(respBody)
	if err != nil || result == nil {
		result = &relaycommon.TaskInfo{}
	}
	var parsed megaVideoResult
	if unmarshalErr := common.Unmarshal(respBody, &parsed); unmarshalErr != nil {
		return result, nil
	}
	status := strings.TrimSpace(parsed.Status)
	if status == "" {
		status = strings.TrimSpace(parsed.TaskStatus)
	}
	if mapped := mapMegaStatus(status); mapped != "" {
		result.Status = mapped
	}
	if result.Status == model.TaskStatusSuccess {
		// ⚠️ 故意**不**把上游成片地址向客户透传（2026-11-23 审查修正）。
		//
		// 上游轮询响应可能带 video_url / url / result_url，里面是它自己的存储域名
		// （mega 系域名或其 R2/S3 直链）—— 原样写进 result_url 等于把真实货源报给客户。
		//
		// 本站口径（与 manwu / kemeitv / seeta / sanyuan / 有赞 Wan3 一致）：
		// 这里留空 Url，轮询层会自动落成站内代理路径
		// （service/task_polling.go：ResultURL = taskcommon.BuildProxyURL），
		// 客户取片走 /v1/videos/{本站ID}/content，由 controller/video_proxy.go
		// 的 type=64 分支带渠道密钥回源上游 /content —— 交付行为不变，只多一跳本站带宽。
		// 管理员排障仍看得到原始直链（TaskModel2DtoForAdmin 读库里的 ResultURL）。
		result.Url = ""
	}
	if result.Status == model.TaskStatusFailure {
		if reason := megaFailureReason(parsed); reason != "" {
			result.Reason = reason
		}
	}
	if parsed.Progress > 0 && parsed.Progress < 100 {
		result.Progress = fmt.Sprintf("%d%%", parsed.Progress)
	}
	return result, nil
}

// mapMegaStatus 把上游状态映射成本站任务状态。
//
// 上游文档明确「部分兼容渠道可能返回 succeeded 等状态」，所以 succeeded 也要算成功。
func mapMegaStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "queued", "pending", "submitted", "created":
		return model.TaskStatusQueued
	case "processing", "in_progress", "running", "generating":
		return model.TaskStatusInProgress
	case "completed", "succeeded", "success":
		return model.TaskStatusSuccess
	case "failed", "cancelled", "canceled", "error":
		return model.TaskStatusFailure
	case "":
		return ""
	default:
		// 认不出的非空状态按「还在跑」处理：误判成失败会让用户白等一次生成，
		// 误判成成功会把没出的片子当成功交付。轮询超时有兜底退款，宁可等超时。
		return model.TaskStatusInProgress
	}
}

// megaHasResult 判断上游回执里到底有没有成片地址（只用于判定，不向外透传）。
func megaHasResult(parsed megaVideoResult) bool {
	candidates := []string{
		parsed.VideoURL,
		parsed.URL,
		parsed.ResultURL,
		parsed.Data.VideoURL,
		parsed.Data.URL,
		parsed.Data.ResultURL,
		parsed.Output.VideoURL,
		parsed.Data.Output.VideoURL,
	}
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate) != "" {
			return true
		}
	}
	return false
}

// megaFailureReason 提取失败原因，兼容对象 / 字符串两种错误形态。
func megaFailureReason(parsed megaVideoResult) string {
	trimmed := strings.TrimSpace(string(parsed.Error))
	if trimmed != "" && trimmed != "null" {
		if strings.HasPrefix(trimmed, "\"") {
			var text string
			if err := common.Unmarshal(parsed.Error, &text); err == nil && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		} else {
			var object struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Reason  string `json:"reason"`
			}
			if err := common.Unmarshal(parsed.Error, &object); err == nil {
				switch {
				case strings.TrimSpace(object.Message) != "":
					return strings.TrimSpace(object.Message)
				case strings.TrimSpace(object.Code) != "":
					return strings.TrimSpace(object.Code)
				case strings.TrimSpace(object.Reason) != "":
					return strings.TrimSpace(object.Reason)
				}
			}
		}
	}
	return strings.TrimSpace(parsed.FailReason)
}
