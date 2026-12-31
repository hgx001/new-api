// happywan_route.go：happywan / happywan-prime → happywan-orbi / z-happywan-prime
// 的成本分流所复用的**契约判据**与**兜底重提**（2026-12-18）。
//
// 为什么要放在本包内而不是在中间件里再写一套：分流是否可行，取决于「目标模型
// 接不接得住这条请求」——而目标模型的时长边界、画幅白名单、素材上限、
// 首尾帧规则、缺省值全都在本包（constants.go / adaptor.go）里。
// 中间件另写一份判据，两套迟早漂：上游契约一改，改了一处忘了另一处，
// 结果就是「分流过去的请求被上游 400」或者「本该分流的请求留在贵链路」。
//
// 所以这里只做两件事：
//
//  1. 把「本包已有的解析 / 校验」以**薄封装**导出，给中间件在改写前预检；
//  2. 提供「确定性未受理 → 换常驻模型重提一次」所需的判据与报文改写。
//
// 判据本身一条都不新写：时长走 parseRequestedDuration + 各模型的 min/max，
// 分辨率走 resolveResolutionForModel，画幅走 resolveRatio，
// 素材走 buildMedia + validateMedia（与 validate 阶段同一份实现）。
package youzanwan3

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/happywanroute_setting"
)

// HappyWanRouteProfile 描述 happywan 族某个模型「对外可接受的参数面」。
//
// 它是中间件做准入判断的全部依据：分流后上游收到的参数必须同时满足
// 源模型与目标模型，所以两边各取一份这个结构即可。
type HappyWanRouteProfile struct {
	Model                 string
	MinDuration           int
	MaxDuration           int
	DefaultDuration       int
	DefaultResolution     string
	Resolutions           []string
	Ratios                []string
	DefaultRatio          string
	MaxImages             int
	MaxVideos             int
	MaxAudios             int
	MaxTotalMedia         int
	AcceptsReferenceAudio bool
}

// HappyWanBillingSizeRatio 返回源模型在指定分辨率档的对客 size 倍率。
//
// 供条件路由改派到别的 adaptor 时写 ContextKeyRouteBillingSizeRatio，
// 覆盖目标 adaptor 自己的档位倍率 —— 两档（标准 / prime）的售价与档差
// 不同，不能让目标 adaptor 的倍率参与对客计费。
func HappyWanBillingSizeRatio(model, resolution string) (float64, bool) {
	var ratios map[string]float64
	switch strings.TrimSpace(model) {
	case happyWanModel:
		ratios = happyWanResolutionSizeRatio
	case happyWanPrimeModel:
		ratios = happyWanPrimeResolutionSizeRatio
	default:
		return 0, false
	}
	ratio, ok := ratios[strings.ToUpper(strings.TrimSpace(resolution))]
	return ratio, ok
}

// HappyWanRouteProfileFor 返回某个 happywan 族模型的参数面。
//
// 第二个返回值 false 表示「不是这一族」—— 调用方不要据此分流。
func HappyWanRouteProfileFor(model string) (HappyWanRouteProfile, bool) {
	trimmed := strings.TrimSpace(model)
	if !isHappyWanModel(trimmed) {
		return HappyWanRouteProfile{}, false
	}
	profile := HappyWanRouteProfile{
		Model:                 trimmed,
		MinDuration:           happyWanModelMinDuration(trimmed),
		MaxDuration:           happyWanMaxDuration,
		DefaultDuration:       happyWanModelDefaultDuration(trimmed),
		DefaultResolution:     happyWanDefaultResolution,
		Resolutions:           happyWanResolutions,
		Ratios:                happyWanRatios,
		DefaultRatio:          happyWanDefaultRatio,
		MaxImages:             happyWanMaxReferenceImages,
		MaxVideos:             happyWanMaxReferenceVideos,
		MaxAudios:             happyWanMaxReferenceAudios,
		MaxTotalMedia:         happyWanMaxTotalMedia,
		AcceptsReferenceAudio: true,
	}
	if isHappyWanOrbiModel(trimmed) {
		profile.DefaultResolution = happyWanOrbiDefaultResolution
		profile.DefaultRatio = happyWanOrbiDefaultRatio
		profile.MaxVideos = happyWanOrbiMaxReferenceVideos
		profile.MaxTotalMedia = happyWanOrbiMaxTotalMedia
		// orbi 上游确实收参考音频，但文档约束是「每段不超过 10 秒」，
		// 单段时长只能靠提交前的网络探测得到 —— 路由层预检做不到。
		// 用户 2026-12-18 口径：带参考音频的请求**不分流**，留在常驻模型，
		// 这样「以前能跑的 20 秒音频」不会因为分流变成本地 400。
		profile.AcceptsReferenceAudio = false
	}
	if isZHappyWanPrimeModel(trimmed) {
		profile.DefaultResolution = zHappyWanPrimeDefaultResolution
		profile.Ratios = zHappyWanPrimeRatios
		profile.DefaultRatio = zHappyWanPrimeDefaultRatio
	}
	return profile, true
}

// HasResolution 判断分辨率档位是否在目标模型的售卖范围内。
func (p HappyWanRouteProfile) HasResolution(resolution string) bool {
	for _, item := range p.Resolutions {
		if item == resolution {
			return true
		}
	}
	return false
}

// HasRatio 判断画幅是否在目标模型的白名单内。
func (p HappyWanRouteProfile) HasRatio(ratio string) bool {
	for _, item := range p.Ratios {
		if item == ratio {
			return true
		}
	}
	return false
}

// HappyWanEffectiveParams 返回「源模型口径」本次请求实际会下发的三个显式参数。
//
// 为什么必须由源模型口径算：分流只允许「等价搬运」，即目标上游收到的
// seconds / resolution / ratio 必须与源链路本来会收到的一模一样。
// 源模型（happywan / -prime）的缺省值是 15 秒 / 720P / adaptive，与目标模型的
// 缺省不同（orbi 10 秒 / 480P）—— 不显式钉死，就会变成「客户付 15 秒的钱、
// 拿到 10 秒的片」。
//
// ok=false 表示显式时长字段存在但不是合法整数（如 "abc" / 7.5）：
// 这种请求留在源链路，让源 adaptor 按它自己的规则 fail-loud，
// 不在路由层替它决定。
func HappyWanEffectiveParams(req relaycommon.TaskSubmitReq) (seconds int, resolution, ratio string, ok bool) {
	if _, err := parseRequestedDuration(req); err != nil {
		return 0, "", "", false
	}
	return resolveDurationForModel(req, req.Model),
		resolveResolutionForModel(req, req.Model),
		resolveRatio(req),
		true
}

// ValidateHappyWanRouteTarget 判断「把这条请求原样交给 target 会不会跑得通」。
//
// 只做**纯解析**预检（复用 ValidateIncomingMedia = buildMedia + validateMedia），
// 不碰网络：参考图尺寸 / 参考视频时长的探测仍在提交阶段的 validate 里做。
// 网络类风险靠「不分流」（参考音频）或「兜底重提」兜住。
func ValidateHappyWanRouteTarget(req relaycommon.TaskSubmitReq, target string) error {
	profile, ok := HappyWanRouteProfileFor(target)
	if !ok {
		return errors.Errorf("%q 不是 happywan 族模型", target)
	}
	// 目标模型的素材契约（数量上限 / 首尾帧 / 公网地址）。
	if err := ValidateIncomingMedia(req, target); err != nil {
		return err
	}
	seconds, resolution, ratio, ok := HappyWanEffectiveParams(req)
	if !ok {
		return errors.New("请求时长不是合法整数，留在源链路")
	}
	if seconds < profile.MinDuration || seconds > profile.MaxDuration {
		return errors.Errorf("时长 %d 秒超出目标模型范围 %d-%d 秒",
			seconds, profile.MinDuration, profile.MaxDuration)
	}
	// 显式时长还要按**原始值**再判一次：resolveDurationForModel 会把越界值
	// 夹到边界（如 46 → 45），只看「有效值」会把一个源链路必然 400 的请求
	// 当成合规请求分流过去 —— 那就从「客户收到明确参数错误」变成了
	// 「按 45 秒建单出片」，是静默改客户时长。
	if requested, err := parseRequestedDuration(req); err == nil && requested > 0 {
		if requested < profile.MinDuration || requested > profile.MaxDuration {
			return errors.Errorf("请求时长 %d 秒超出目标模型范围 %d-%d 秒",
				requested, profile.MinDuration, profile.MaxDuration)
		}
	}
	if !profile.HasResolution(resolution) {
		return errors.Errorf("分辨率 %q 不在目标模型支持范围内", resolution)
	}
	// 源模型的画幅缺省是 adaptive，而 z-happywan-prime 只支持 16:9 / 9:16 ——
	// 不拦就会把「客户不指定画幅」静默钉成 16:9（用户口径：不分流）。
	if !profile.HasRatio(ratio) {
		return errors.Errorf("画幅 %q 不在目标模型支持范围内", ratio)
	}
	if !profile.AcceptsReferenceAudio {
		probe := req
		probe.Model = target
		media, err := buildMedia(probe)
		if err != nil {
			return err
		}
		for _, item := range media {
			if item.Type == "reference_audio" {
				return errors.New("目标模型不接受带参考音频的请求（单段时长无法预检）")
			}
		}
	}
	// 首尾帧：**源模型本地就会 400**（旧两档不支持，用户口径「用全能参考就行」）。
	// 而 orbi 上游是支持首尾帧的 —— 放过去就会把「客户本来收到 400」变成
	// 「成功出片并扣费」，等于在路由层悄悄放开一个产品口径。这里维持等价：
	// 带首尾帧的请求不分流，继续由源链路给出明确参数错误。
	//
	// ⚠️ 必须用**源模型**口径看素材：源链路 buildMedia 对首尾帧直接报错，
	// 所以这里不看「目标能不能收」，只看「客户有没有传」。
	if hasHappyWanFrameMedia(req) {
		return errors.New("请求带首尾帧，源链路本身不支持该形态，不分流")
	}
	return nil
}

// hasHappyWanFrameMedia 判断请求里是否带首尾帧（media / metadata.media 都看）。
//
// 只看类型不看 URL：首尾帧在旧两档本来就会被 validateMedia 400，
// 这里只是提前把「不分流」这个结论定下来，避免分流后反而能跑。
func hasHappyWanFrameMedia(req relaycommon.TaskSubmitReq) bool {
	media := req.Media
	if len(media) == 0 {
		if parsed, err := metadataMedia(req.Metadata); err == nil {
			media = parsed
		}
	}
	for _, item := range media {
		switch item.Type {
		case "first_frame", "last_frame":
			return true
		}
	}
	return false
}

// isDeterministicModelRejection 判断「上游这次失败一定没有受理」。
//
// 只有这类失败才允许换模型重提：受理过的请求再提一次就是重复建单 + 重复扣费。
//
// 判定口径（宁可少重提）：
//
//	· 503 + 模型无可用渠道（isUpstreamNoAvailableChannel）：上游明说「该模型
//	  此刻没有线路」—— 换模型正是对症；
//	· 400–422（除 408/425/429）：参数/模型被拒，没有 task id 返回，零上游成本。
//
// 明确排除：
//
//	· 2xx：已受理；
//	· 5xx 其它：可能已受理（超时/网关错误），盲重提＝重复任务；
//	· asset_download_failed：素材回源失败，换模型一样失败，且已有专门的重发预算。
func isDeterministicModelRejection(statusCode int, body []byte) bool {
	if statusCode >= 200 && statusCode < 300 {
		return false
	}
	if isUpstreamNoAvailableChannel(statusCode, body) {
		return true
	}
	if isAssetDownloadFailed(statusCode, body) {
		return false
	}
	if statusCode < 400 || statusCode > 422 {
		return false
	}
	switch statusCode {
	case 408, 425, 429:
		// 超时 / 太早 / 限流：同渠道换模型没有收益，且语义上可能是「稍后再试」。
		return false
	}
	return true
}

// fallbackRequestBody 把一份已构建好的上游报文体里的 model 换回常驻模型。
//
// 只动 model 字段：body 里的 seconds / resolution / ratio 在分流时已按**源模型
// 口径**显式钉死（见 HappyWanEffectiveParams），所以换回常驻模型后这份报文
// 与「这单本来就跑在源链路」逐字等价 —— 不需要重新拼一遍。
//
// 返回 ok=false 表示报文里读不到预期模型（说明不是我们分流的请求），
// 调用方不要重提。
func fallbackRequestBody(bodyBytes []byte, fromModel, toModel string) ([]byte, bool) {
	if len(bodyBytes) == 0 {
		return nil, false
	}
	var payload map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &payload); err != nil {
		return nil, false
	}
	current, _ := payload["model"].(string)
	if strings.TrimSpace(current) != strings.TrimSpace(fromModel) {
		return nil, false
	}
	toModel = strings.TrimSpace(toModel)
	if toModel == "" {
		return nil, false
	}
	payload["model"] = toModel
	encoded, err := common.Marshal(payload)
	if err != nil {
		return nil, false
	}
	return encoded, true
}

// resolveUpstreamModelName 把对外公开名映射成上游模型名（本渠道两者同名，
// 但走同一份映射函数，避免将来加了别名时悄悄发错）。
func resolveUpstreamModelName(model string) (string, bool) {
	upstream, err := upstreamModelForRequest(relaycommon.TaskSubmitReq{Model: model})
	if err != nil || strings.TrimSpace(upstream) == "" {
		return "", false
	}
	return upstream, true
}

// fallbackIdempotencySuffix 是兜底重提时追加到 Idempotency-Key 的后缀。
//
// 换模型重提必须换一把钥匙：同一把钥匙万一被上游（或它后面的网关）按幂等窗口
// 记住，会把这次请求当成上一次失败的重放，而不是一次新的建单。
const fallbackIdempotencySuffix = "-fb"

// contextKeyFallbackIdempotencySuffix 让 DoRequest 在兜底重提时改写幂等键。
const contextKeyFallbackIdempotencySuffix = "youzanwan3_fallback_idem_suffix"

// peekJSONModel 从已构建好的上游报文里读出 model 字段。
func peekJSONModel(bodyBytes []byte) (string, bool) {
	if len(bodyBytes) == 0 {
		return "", false
	}
	var payload map[string]interface{}
	if err := common.Unmarshal(bodyBytes, &payload); err != nil {
		return "", false
	}
	model, _ := payload["model"].(string)
	model = strings.TrimSpace(model)
	if model == "" {
		return "", false
	}
	return model, true
}

// submitUpstreamOnFallback 是一次兜底提交。
//
// 抽成变量只为可测：单测要把上游换成 fake，不能真打有赞网关
// （真实提交会建单、会扣上游额度）。
var submitUpstreamOnFallback = channel.DoTaskApiRequest

// applyResidentFallback 是「分流失败兜底重提一次」的执行体。
//
// 触发条件（四个全部成立）：
//
//  1. 本次请求被条件路由改派过（RouteOriginModel 非空）；
//  2. 源模型与目标模型正是 happywanroute_setting 里配的那一对；
//  3. 上游回包是**确定性未受理**（见 isDeterministicModelRejection）；
//  4. 报文里的 model 读得出来且能被换回常驻模型。
//
// 只有重提**成功**时才计一次「便宜模型不可用」（熔断信号）：重提也失败说明
// 更像是客户参数问题，不能据此把好链路整体关掉。
//
// 原始失败的 resp 始终保留在手里：兜底也失败时把它原样交回去，
// 让客户看到的是「他请求的那个模型」的失败原因（状态码与文案都不变）。
func (a *TaskAdaptor) applyResidentFallback(
	c *gin.Context,
	info *relaycommon.RelayInfo,
	bodyBytes []byte,
	resp *http.Response,
) *http.Response {
	if resp == nil || c == nil {
		return resp
	}
	origin := strings.TrimSpace(common.GetContextKeyString(c, constant.ContextKeyRouteOriginModel))
	if origin == "" {
		return resp
	}
	bodyModel, ok := peekJSONModel(bodyBytes)
	if !ok {
		return resp
	}
	source, paired := happywanroute_setting.SourceFor(bodyModel)
	if !paired || source != origin {
		// 不是我们这对成本分流，或客户直接用的就是目标模型。
		return resp
	}

	// 读响应体判类后原样塞回去：不兜底时调用方（DoResponse）还要继续读它。
	payload, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(payload))
	if readErr != nil {
		return resp
	}
	if !isDeterministicModelRejection(resp.StatusCode, payload) {
		return resp
	}

	originUpstream, ok := resolveUpstreamModelName(origin)
	if !ok {
		return resp
	}
	fallbackBody, ok := fallbackRequestBody(bodyBytes, bodyModel, originUpstream)
	if !ok {
		return resp
	}

	logger.LogWarn(c, fmt.Sprintf(
		"[SYS] happywan 分流兜底：%s 被拒（上游 HTTP %d），改用 %s 重提一次",
		bodyModel, resp.StatusCode, origin))

	c.Set(contextKeyFallbackIdempotencySuffix, fallbackIdempotencySuffix)
	fallbackResp, fallbackErr := submitUpstreamOnFallback(a, c, info, bytes.NewReader(fallbackBody))
	c.Set(contextKeyFallbackIdempotencySuffix, "")
	if fallbackErr != nil {
		logger.LogWarn(c, fmt.Sprintf(
			"[SYS] happywan 分流兜底失败（%s 重提报错）：%v", origin, fallbackErr))
		return resp
	}
	if fallbackResp == nil || fallbackResp.StatusCode < 200 || fallbackResp.StatusCode >= 300 {
		status := 0
		if fallbackResp != nil {
			status = fallbackResp.StatusCode
			// 兜底也失败：关掉它的 body，把原始失败交回去。
			_ = fallbackResp.Body.Close()
		}
		logger.LogWarn(c, fmt.Sprintf(
			"[SYS] happywan 分流兜底失败（%s 重提 HTTP %d），返回原始失败", origin, status))
		return resp
	}

	opened, until := happywanroute_setting.RecordFallbackSuccess(
		bodyModel, time.Now().Unix(), fmt.Sprintf("上游 %d 拒单", resp.StatusCode))
	// 保底：重提成功时把状态码归一成 200（同主流程，框架只认 200）。
	if fallbackResp.StatusCode != http.StatusOK {
		fallbackResp.StatusCode = http.StatusOK
	}
	logger.LogInfo(c, fmt.Sprintf(
		"[SYS] happywan 分流兜底成功：本单由 %s 交付（应扣费仍按 %s 口径）", origin, origin))
	if opened {
		logger.LogWarn(c, fmt.Sprintf(
			"[SYS] happywan 分流熔断：%s 暂停分流至 %s（unix=%d）", bodyModel, time.Unix(until, 0).Format("2006-01-02 15:04:05"), until))
	}
	return fallbackResp
}
