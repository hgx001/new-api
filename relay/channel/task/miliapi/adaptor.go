package miliapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// ─────────────────────────────────────────────────────────────────────────────
// 米粒 API（miliapi.com）视频任务适配器。
//
// 契约见 constants.go 头部注释。这里只强调三件**做错就要花钱**的事：
//
//  1. 参考素材走 files[]，`name` 的后缀决定类型。URL 没后缀又不给 name 时上游
//     直接拒单 —— 但那是**建单之后**，所以本地先按后缀白名单校验。
//  2. 音视频每段 2–30 秒、**合计 ≤30 秒**，且 files[].seconds 要填真实时长。
//     时长探测在预扣费之前完成（探测失败本地 400，不建单不扣费），
//     避免「扣了钱、上游 400、再退款」。
//  3. seconds 省略时上游默认 **30 秒**，而本站是该值唯一的计价维度之外的东西
//     （本模型按次一口价）—— 所以这里显式下发，不让「没传」变成一次隐性参数变更。
// ─────────────────────────────────────────────────────────────────────────────

const (
	// CtxKeyMiliPlan 缓存校验阶段算好的提交计划。
	//
	// 为什么不在 BuildRequestBody 里重算：校验与构造分两次解析同一个请求，
	// 中间任何一处口径不一致（比如 seconds 归一、素材顺序）都会让「本地放行的」
	// 与「真正发给上游的」不是同一份东西。一次算完、两处共用。
	CtxKeyMiliPlan = "miliapi_submit_plan"

	// CtxKeyMiliIdempotencyKey 按「客户端本次请求」缓存幂等键。
	//
	// 上游要求提交带 Idempotency-Key，同键同参重放不重复建单、不重复计费。
	// 重试（同渠道或换渠道）会重新走 ValidateRequestAndSetAction，如果每次生成
	// 新 UUID，上游幂等就永远不命中 —— 504 这类「结果未知」的重投会重复扣费。
	CtxKeyMiliIdempotencyKey = "miliapi_idempotency_key"

	// defaultSeconds 与上游默认值一致（「省略 seconds 默认 30 秒」）。
	defaultSeconds = 30

	// probePerMediaTimeout 单条音视频的探测上限。
	probePerMediaTimeout = 10 * time.Second

	// probeTotalTimeout 一次请求里所有素材探测的**总**预算。
	//
	// 没有总预算时，10 条视频 + 10 段音频的最坏情况是 200 秒 —— 客户早超时了，
	// 而我们已经把请求挂在探测上。总预算耗尽后全部 fail-fast 成 400。
	probeTotalTimeout = 30 * time.Second
)

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
	// proxy 渠道代理：探测参考音视频时长要在本地下载素材头，必须与提交走同一条出口，
	// 否则「客户素材只有代理可达」的正常请求会被判成探测失败而拒单。
	proxy string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	if info == nil {
		return
	}
	a.ChannelType = info.ChannelType
	a.baseURL = normalizeBaseURL(info.ChannelBaseUrl)
	a.apiKey = info.ApiKey
	a.proxy = info.ChannelSetting.Proxy
}

// normalizeBaseURL 允许渠道 base_url 写成 ".../v1" 或纯域名两种形式。
//
// 生产上两种都出现过（有赞渠道历史上就配的 ".../v1"）。统一削掉尾部 /v1，
// 后面对接时只拼一次 /v1/...，避免出现 /v1/v1/videos。
func normalizeBaseURL(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if strings.HasSuffix(base, "/v1") {
		base = strings.TrimSuffix(base, "/v1")
	}
	return base
}

// ────────────────────────────── 提交计划 ──────────────────────────────

// miliFile 是上游 files[] 的一项：url 与 data 二选一。
type miliFile struct {
	URL     string `json:"url,omitempty"`
	Data    string `json:"data,omitempty"`
	Name    string `json:"name,omitempty"`
	Seconds *int   `json:"seconds,omitempty"`
}

type miliSubmitBody struct {
	Model      string     `json:"model"`
	Prompt     string     `json:"prompt"`
	Seconds    int        `json:"seconds"`
	Resolution string     `json:"resolution,omitempty"`
	Ratio      string     `json:"ratio,omitempty"`
	Files      []miliFile `json:"files,omitempty"`
}

// miliPlan 是「这次请求最终要发给上游的东西」。
type miliPlan struct {
	body           miliSubmitBody
	idempotencyKey string
}

// ────────────────────────────── 校验 ──────────────────────────────

// ValidateRequestAndSetAction 在本地把参数收敛到上游合同允许的范围内。
//
// 所有拒绝都在**建单之前**返回 400：上游一建单就开始计费，
// 参数错误不该以「建单后失败」的形式出现。
func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if taskErr := relaycommon.ValidateMultipartDirect(c, info); taskErr != nil {
		return taskErr
	}
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}

	modelName := strings.TrimSpace(info.OriginModelName)
	if modelName == "" {
		modelName = strings.TrimSpace(req.Model)
	}
	caps, ok := capabilityFor(modelName)
	if !ok {
		// 未登记能力表的模型一律拒绝：拿不到参数边界就没法保证「本地放行的
		// 上游也认」，而错放的代价是建单后失败退款。
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("model %q is not supported by this channel", modelName),
			"invalid_request", http.StatusBadRequest)
	}

	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("field prompt is required"), "invalid_request", http.StatusBadRequest)
	}
	if caps.MaxPromptChars > 0 && utf8.RuneCountInString(prompt) > caps.MaxPromptChars {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("prompt is too long (%d chars), at most %d", utf8.RuneCountInString(prompt), caps.MaxPromptChars),
			"invalid_request", http.StatusBadRequest)
	}

	resolution, resErr := resolveResolution(req, caps)
	if resErr != nil {
		return service.TaskErrorWrapperLocal(resErr, "invalid_resolution", http.StatusBadRequest)
	}

	ratioResult := relaycommon.ResolveTaskRatio(req, relaycommon.TaskRatioOptions{
		Candidates:      ratios,
		SizeToRatio:     ratioFromSize,
		Normalize:       normalizeRatio,
		RejectInvalid:   true,
		AllowEmptyRatio: true,
	})
	if ratioResult.Rejected != "" {
		return service.TaskErrorWrapperLocal(
			fmt.Errorf("ratio %q is not supported, use one of 16:9, 9:16, 1:1, 4:3, 3:4, 21:9, auto", ratioResult.Rejected),
			"invalid_ratio", http.StatusBadRequest)
	}

	files, counts, filesErr := a.buildFiles(req, caps)
	if filesErr != nil {
		return service.TaskErrorWrapperLocal(filesErr, "invalid_input_reference", http.StatusBadRequest)
	}

	// 含任意音视频时，上游把时长下限抬到 5 秒（≤9 张图也适用这一档）。
	hasAudioVideo := counts["video"] > 0 || counts["audio"] > 0
	seconds, secErr := resolveSeconds(req, caps, counts["image"], hasAudioVideo)
	if secErr != nil {
		return service.TaskErrorWrapperLocal(secErr, "invalid_duration", http.StatusBadRequest)
	}

	idemKey := strings.TrimSpace(c.GetString(CtxKeyMiliIdempotencyKey))
	if idemKey == "" {
		idemKey = uuid.New().String()
		c.Set(CtxKeyMiliIdempotencyKey, idemKey)
	}

	c.Set(CtxKeyMiliPlan, miliPlan{
		body: miliSubmitBody{
			Model:      modelName,
			Prompt:     prompt,
			Seconds:    seconds,
			Resolution: resolution,
			Ratio:      ratioResult.Ratio,
			Files:      files,
		},
		idempotencyKey: idemKey,
	})
	return nil
}

// resolveResolution 上游本模型固定 720p（目录里只有一档）。
//
// 客户端给了别的档位必须报错而不是静默改档：客户按 1080P 要片子、
// 我们回 720P，是「参数被吞」型故障里最难解释的一种。
func resolveResolution(req relaycommon.TaskSubmitReq, caps capability) (string, error) {
	raw := strings.TrimSpace(req.Resolution)
	if raw == "" && req.Metadata != nil {
		if value, ok := req.Metadata["resolution"]; ok {
			text, isString := value.(string)
			if !isString {
				return "", fmt.Errorf("metadata.resolution must be a string")
			}
			raw = strings.TrimSpace(text)
		}
	}
	if raw == "" {
		return caps.Resolutions[0], nil
	}
	normalized := strings.ToLower(strings.TrimSpace(raw))
	normalized = strings.TrimSuffix(normalized, "p")
	normalized += "p"
	for _, supported := range caps.Resolutions {
		if normalized == supported {
			return supported, nil
		}
	}
	return "", fmt.Errorf("this model only supports %s, got %s",
		strings.Join(caps.Resolutions, ", "), raw)
}

// resolveSeconds 决定下发给上游的时长。
//
// 上游默认 30 秒；这里**总是显式下发**，避免「没传」与「传了 30」在上游侧
// 变成两条不同路径。区间按上游口径分两档：
//
//	纯文字或 ≤9 张图        → 4–30
//	>9 张图 或 含音视频     → 5–30
func resolveSeconds(req relaycommon.TaskSubmitReq, caps capability, imageCount int, hasAudioVideo bool) (int, error) {
	seconds, provided, err := requestedSeconds(req)
	if err != nil {
		return 0, err
	}
	if !provided {
		return defaultSeconds, nil
	}
	minSeconds := caps.MinSecondsText
	if imageCount > caps.ImageThreshold || hasAudioVideo {
		minSeconds = caps.MinSecondsMedia
	}
	if seconds < minSeconds || seconds > caps.MaxSeconds {
		if minSeconds != caps.MinSecondsText {
			return 0, fmt.Errorf(
				"this model supports %d-%d second videos when more than %d reference images or any audio/video is given, got %d",
				minSeconds, caps.MaxSeconds, caps.ImageThreshold, seconds)
		}
		return 0, fmt.Errorf("this model supports %d-%d second videos, got %d",
			minSeconds, caps.MaxSeconds, seconds)
	}
	return seconds, nil
}

// requestedSeconds 从 duration / seconds / metadata 里取客户端想要的时长。
func requestedSeconds(req relaycommon.TaskSubmitReq) (int, bool, error) {
	if req.Duration > 0 {
		return req.Duration, true, nil
	}
	if raw := strings.TrimSpace(req.Seconds); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value <= 0 {
			return 0, true, fmt.Errorf("field seconds must be a positive integer, got %q", raw)
		}
		return value, true, nil
	}
	if req.Metadata != nil {
		for _, key := range []string{"seconds", "duration"} {
			value, ok := req.Metadata[key]
			if !ok {
				continue
			}
			switch typed := value.(type) {
			case float64:
				if typed > 0 {
					return int(typed), true, nil
				}
			case string:
				parsed, err := strconv.Atoi(strings.TrimSpace(typed))
				if err != nil || parsed <= 0 {
					return 0, true, fmt.Errorf("metadata.%s must be a positive integer, got %q", key, typed)
				}
				return parsed, true, nil
			}
		}
	}
	return 0, false, nil
}

// buildFiles 把本站的素材表达（images / videos / audios / media）翻译成上游 files[]。
//
// 顺序规则与上游 @图片N / @视频N / @音频N 的编号一致：**同类型内部按出现顺序**编号。
// 这里保持客户端给的相对顺序，让 @ 引用与客户预期一致。
func (a *TaskAdaptor) buildFiles(req relaycommon.TaskSubmitReq, caps capability) ([]miliFile, map[string]int, error) {
	type material struct {
		kind string // image / video / audio
		url  string
	}
	var materials []material

	// metadata.media 兼容：部分客户端（以及我们自己的任务协议文档）会把素材
	// 放在 metadata.media 里。解码层不会展开它（只把顶层 images/videos/audios
	// 归一），适配器不读就是**静默丢素材** —— 客户付钱拿到一条没参考的片。
	// 与 megabyai / kemeitv 同口径：只在顶层 media[] 为空时才用 metadata 里的。
	media := req.Media
	if len(media) == 0 {
		fromMetadata, err := metadataMedia(req.Metadata)
		if err != nil {
			return nil, nil, err
		}
		media = fromMetadata
	}
	for _, item := range media {
		raw := strings.TrimSpace(item.URL)
		if raw == "" {
			continue
		}
		kind, ok := kindOfMediaType(item.Type)
		if !ok {
			return nil, nil, fmt.Errorf("media type %q is not supported", item.Type)
		}
		materials = append(materials, material{kind: kind, url: raw})
	}
	for _, raw := range req.Images {
		if strings.TrimSpace(raw) != "" {
			materials = append(materials, material{kind: "image", url: strings.TrimSpace(raw)})
		}
	}
	if raw := strings.TrimSpace(req.Image); raw != "" {
		materials = append(materials, material{kind: "image", url: raw})
	}
	for _, raw := range req.Videos {
		if strings.TrimSpace(raw) != "" {
			materials = append(materials, material{kind: "video", url: strings.TrimSpace(raw)})
		}
	}
	if raw := strings.TrimSpace(req.Video); raw != "" {
		materials = append(materials, material{kind: "video", url: raw})
	}
	for _, raw := range req.Audios {
		if strings.TrimSpace(raw) != "" {
			materials = append(materials, material{kind: "audio", url: strings.TrimSpace(raw)})
		}
	}
	if raw := strings.TrimSpace(req.Audio); raw != "" {
		materials = append(materials, material{kind: "audio", url: raw})
	}

	counts := map[string]int{"image": 0, "video": 0, "audio": 0}
	for _, item := range materials {
		counts[item.kind]++
	}

	if counts["image"] > caps.MaxImages {
		return nil, nil, fmt.Errorf("this model accepts at most %d reference images", caps.MaxImages)
	}
	if counts["video"] > caps.MaxVideos {
		return nil, nil, fmt.Errorf("this model accepts at most %d reference videos", caps.MaxVideos)
	}
	if counts["audio"] > caps.MaxAudios {
		return nil, nil, fmt.Errorf("this model accepts at most %d reference audios", caps.MaxAudios)
	}
	if len(materials) > caps.MaxFiles {
		return nil, nil, fmt.Errorf("this model accepts at most %d files in total", caps.MaxFiles)
	}

	var client *http.Client
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), probeTotalTimeout)
	defer cancelProbe()
	mediaTotal := 0.0
	files := make([]miliFile, 0, len(materials))
	for _, item := range materials {
		file, err := buildSingleFile(item.url, item.kind)
		if err != nil {
			return nil, nil, err
		}
		if item.kind == "image" {
			files = append(files, file)
			continue
		}
		// 音视频要探测真实时长：既用于上游 files[].seconds，也用于本地校验
		// 「每段 2–30 秒、合计 ≤30 秒」这两条硬约束。
		if client == nil {
			client, err = service.GetHttpClientWithProxy(a.proxy)
			if err != nil {
				return nil, nil, fmt.Errorf("new http client failed: %s", err.Error())
			}
		}
		seconds, probeErr := probeMediaSeconds(probeCtx, item.url, item.kind, client)
		if probeErr != nil {
			// 时长拿不到就拒单：既算不出「合计 ≤30 秒」，也没法填 files[].seconds。
			// 放行等于把必然失败的单送去上游，先扣钱再退款。
			return nil, nil, fmt.Errorf(
				"reference %s duration is unavailable (%s): %s",
				item.kind, taskcommon.RedactMaterialURL(item.url), probeErr.Error())
		}
		if seconds < float64(caps.MinMediaSeconds)-0.001 || seconds > float64(caps.MaxMediaSeconds)+0.001 {
			return nil, nil, fmt.Errorf(
				"each reference %s must be %d-%d seconds, got %.2f seconds",
				item.kind, caps.MinMediaSeconds, caps.MaxMediaSeconds, seconds)
		}
		mediaTotal += seconds
		if caps.MaxMediaTotalSeconds > 0 && mediaTotal > float64(caps.MaxMediaTotalSeconds)+0.001 {
			return nil, nil, fmt.Errorf(
				"reference audio/video total duration %.2f seconds exceeds the %d second limit",
				mediaTotal, caps.MaxMediaTotalSeconds)
		}
		rounded := taskcommon.RoundSecondsToBilling(seconds)
		file.Seconds = &rounded
		files = append(files, file)
	}
	return files, counts, nil
}

// metadataMedia 读取 metadata.media（兼容 metadata.input.media 写法）。
//
// 与 megabyai 的 wan30MetadataMedia / kemeitv 的 metadataMedia 同一口径：
// 顶层 media[] 为空时才看这里，避免同一份素材被两处各算一遍（数量上限会被多算）。
func metadataMedia(metadata map[string]interface{}) ([]relaycommon.TaskMedia, error) {
	if metadata == nil {
		return nil, nil
	}
	raw, ok := metadata["media"]
	if !ok {
		if input, inputOK := metadata["input"].(map[string]interface{}); inputOK {
			raw, ok = input["media"]
		}
	}
	if !ok || raw == nil {
		return nil, nil
	}
	encoded, err := common.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var media []relaycommon.TaskMedia
	if err := common.Unmarshal(encoded, &media); err != nil {
		return nil, fmt.Errorf("metadata.media is malformed: %s", err.Error())
	}
	return media, nil
}

// buildSingleFile 生成一项 files[]，并按上游规则决定 name 要不要填。
//
// 上游规则（照抄会踩坑）：先用 name 的后缀识别素材类型，没传 name 才从 URL
// 路径取后缀；两者都没有时**不会**去读远端响应头猜类型，直接拒单。
// 所以：
//   - URL 路径带后缀 → 不填 name（上游自己就能取到）；
//   - URL 无后缀 → 本地直接拒，报文里说清要补后缀，
//     而不是把请求送到上游换一个「素材无法识别」的黑盒 400；
//   - data URI → 从 MIME 推后缀填 name（Base64 必须带 name）。
func buildSingleFile(raw, kind string) (miliFile, error) {
	if strings.HasPrefix(strings.ToLower(raw), "data:") {
		suffix, err := suffixFromDataURI(raw, kind)
		if err != nil {
			return miliFile{}, err
		}
		return miliFile{Data: raw, Name: "reference" + suffix}, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return miliFile{}, fmt.Errorf(
			"reference %s URL must be a public http(s) URL: %s", kind, taskcommon.RedactMaterialURL(raw))
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return miliFile{}, fmt.Errorf(
			"reference %s URL must be http(s): %s", kind, taskcommon.RedactMaterialURL(raw))
	}
	suffix := strings.ToLower(path.Ext(parsed.Path))
	if _, ok := suffixAllowed(kind, suffix); ok {
		return miliFile{URL: raw}, nil
	}
	return miliFile{}, fmt.Errorf(
		"reference %s URL must end with %s (path query allowed), got %q: %s",
		kind, strings.Join(allowedSuffixes(kind), "/"),
		suffix, taskcommon.RedactMaterialURL(raw))
}

// suffixFromDataURI 从 data URI 的 MIME 推后缀；推不出就拒绝。
//
// 不猜：上游明确「后缀必须符合实际格式，改后缀不会转换格式」，
// 猜错就是上游失败 + 客户退款。
func suffixFromDataURI(raw, kind string) (string, error) {
	comma := strings.Index(raw, ",")
	if comma < 0 {
		return "", fmt.Errorf("malformed data URL for reference %s", kind)
	}
	mime := strings.ToLower(strings.TrimSpace(raw[len("data:"):comma]))
	if idx := strings.Index(mime, ";"); idx >= 0 {
		mime = mime[:idx]
	}
	switch mime {
	case "image/png":
		return ".png", nil
	case "image/jpeg", "image/jpg":
		return ".jpg", nil
	case "video/mp4":
		return ".mp4", nil
	case "audio/mpeg", "audio/mp3":
		return ".mp3", nil
	case "audio/wav", "audio/x-wav", "audio/wave":
		return ".wav", nil
	}
	return "", fmt.Errorf(
		"reference %s data URL must declare a supported mime type (png/jpeg/mp4/mp3/wav), got %q",
		kind, mime)
}

func suffixAllowed(kind, suffix string) (string, bool) {
	switch kind {
	case "image":
		value, ok := imageSuffixes[suffix]
		return value, ok
	case "video":
		value, ok := videoSuffixes[suffix]
		return value, ok
	case "audio":
		value, ok := audioSuffixes[suffix]
		return value, ok
	}
	return "", false
}

func allowedSuffixes(kind string) []string {
	switch kind {
	case "image":
		return []string{".png", ".jpg", ".jpeg"}
	case "video":
		return []string{".mp4"}
	case "audio":
		return []string{".mp3", ".wav"}
	}
	return nil
}

// probeMediaSeconds 探测参考音视频的真实时长。
func probeMediaSeconds(ctx context.Context, raw, kind string, client *http.Client) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, probePerMediaTimeout)
	defer cancel()
	if kind == "audio" {
		return taskcommon.ProbeReferenceAudioDuration(ctx, raw, client)
	}
	return taskcommon.ProbeReferenceVideoDuration(ctx, raw, client)
}

// kindOfMediaType 把本站的 media.type 归一成三类。
//
// 首尾帧（first_frame / last_frame）本渠道上游**没有独立参数**，
// 文档写明「图片是普通参考，不提供独立首尾帧参数」，
// 所以与其它渠道（megabyai → referenceImages）同口径：当作参考图提交。
func kindOfMediaType(kind string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "image", "reference_image", "first_frame", "last_frame":
		return "image", true
	case "video", "reference_video":
		return "video", true
	case "audio", "reference_audio":
		return "audio", true
	}
	return "", false
}

// normalizeRatio 归一客户端写法："16／9"、"16/9"、"Auto" → "16:9"、"auto"。
func normalizeRatio(raw string) string {
	value := strings.TrimSpace(raw)
	value = strings.ReplaceAll(value, "：", ":")
	value = strings.ReplaceAll(value, "/", ":")
	value = strings.ReplaceAll(value, " ", "")
	return strings.ToLower(value)
}

// ratioFromSize 把 "1280x720" 这类尺寸映射成上游支持的画幅档位。
//
// 与上游支持的档位取交集：16:9 / 9:16 / 1:1 / 4:3 / 3:4 / 21:9。
// 明显不属于任何档位的尺寸不猜（返回 false，由调用方落 auto/空）。
func ratioFromSize(size string) (string, bool) {
	normalized := strings.ReplaceAll(strings.TrimSpace(size), "*", "x")
	parts := strings.Split(normalized, "x")
	if len(parts) != 2 {
		return "", false
	}
	width, errWidth := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errHeight := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errWidth != nil || errHeight != nil || width <= 0 || height <= 0 {
		return "", false
	}
	value := float64(width) / float64(height)
	candidates := map[string]float64{
		"21:9": 21.0 / 9.0,
		"16:9": 16.0 / 9.0,
		"9:16": 9.0 / 16.0,
		"4:3":  4.0 / 3.0,
		"3:4":  3.0 / 4.0,
		"1:1":  1.0,
	}
	bestName := ""
	bestDiff := 0.0
	for name, candidate := range candidates {
		diff := value - candidate
		if diff < 0 {
			diff = -diff
		}
		if bestName == "" || diff < bestDiff {
			bestName, bestDiff = name, diff
		}
	}
	if bestName == "" || bestDiff > 0.25 {
		return "", false
	}
	return bestName, true
}

// ────────────────────────────── 计费 ──────────────────────────────

// EstimateBilling 本模型按次一口价，没有 size / seconds 倍率。
//
// 返回 nil 是刻意的：带上 seconds 倍率会变成「¥5 × 30 秒 = ¥150」这种错价。
func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	return nil
}

// ────────────────────────────── 请求 ──────────────────────────────

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	return a.baseURL + "/v1/videos", nil
}

func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")
	plan, ok := c.Get(CtxKeyMiliPlan)
	if ok {
		if submitPlan, typed := plan.(miliPlan); typed {
			req.Header.Set("Idempotency-Key", submitPlan.idempotencyKey)
		}
	}
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	value, ok := c.Get(CtxKeyMiliPlan)
	if !ok {
		return nil, fmt.Errorf("miliapi submit plan is missing; ValidateRequestAndSetAction must run first")
	}
	plan, typed := value.(miliPlan)
	if !typed {
		return nil, fmt.Errorf("miliapi submit plan has unexpected type")
	}
	body := plan.body
	// 上游模型名以渠道映射为准（渠道配了 model_mapping 时 info.UpstreamModelName 才是真名）。
	if upstream := strings.TrimSpace(info.UpstreamModelName); upstream != "" {
		body.Model = upstream
	}
	encoded, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(encoded), nil
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	var parsed miliTaskResponse
	if err := common.Unmarshal(responseBody, &parsed); err != nil {
		taskErr = service.TaskErrorWrapper(fmt.Errorf("unmarshal miliapi response failed: %s", truncateBody(responseBody)),
			"unmarshal_response_body_failed", http.StatusInternalServerError)
		return
	}
	upstreamID := strings.TrimSpace(parsed.ID)
	if upstreamID == "" {
		upstreamID = strings.TrimSpace(parsed.TaskID)
	}
	if upstreamID == "" {
		// 上游 200 但没给编号：错误信息里带 error.message，避免只回一句「task_id is empty」。
		reason := truncateBody(responseBody)
		if parsed.Error != nil && parsed.Error.Message != "" {
			reason = parsed.Error.Message
		}
		taskErr = service.TaskErrorWrapper(fmt.Errorf("upstream returned no task id: %s", reason),
			"invalid_response", http.StatusBadGateway)
		return
	}

	// 对客回执按白名单重建：只给 OpenAI Video 的通用字段，
	// 不把上游原始回执（可能含 url / 成本 / 上游任务号）透传给客户。
	out := dto.NewOpenAIVideo()
	out.ID = info.PublicTaskID
	out.TaskID = info.PublicTaskID
	out.Model = info.PublicModelName()
	status := strings.TrimSpace(parsed.Status)
	if status == "" {
		status = "queued"
	}
	out.Status = status
	if parsed.Progress > 0 && parsed.Progress < 100 {
		out.Progress = parsed.Progress
	}
	encoded, marshalErr := common.Marshal(out)
	if marshalErr != nil {
		taskErr = service.TaskErrorWrapper(marshalErr, "marshal_response_body_failed", http.StatusInternalServerError)
		return
	}
	c.JSON(http.StatusOK, out)
	return upstreamID, encoded, nil
}

// ────────────────────────────── 轮询 ──────────────────────────────

func (a *TaskAdaptor) FetchTask(baseUrl, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok || strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("invalid task_id")
	}
	base := normalizeBaseURL(baseUrl)
	if base == "" {
		base = a.baseURL
	}
	req, err := http.NewRequest(http.MethodGet, base+"/v1/videos/"+url.PathEscape(taskID), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	return client.Do(req)
}

// miliTaskResponse 覆盖提交与查询两种回执（字段并集）。
type miliTaskResponse struct {
	ID        string `json:"id"`
	TaskID    string `json:"task_id"`
	Object    string `json:"object"`
	Model     string `json:"model"`
	Status    string `json:"status"`
	Progress  int    `json:"progress"`
	CreatedAt int64  `json:"created_at"`
	Seconds   string `json:"seconds"`
	Size      string `json:"size"`
	Error     *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
	// 以下字段只用于「识别上游确实已出片」，地址一律不透传（见 ParseTaskResult）。
	VideoURL  string `json:"video_url"`
	URL       string `json:"url"`
	ResultURL string `json:"result_url"`
}

// ParseTaskResult 解析轮询结果。
//
// 成片地址**刻意留空**：上游 completed 只代表「可以取片」，真正的字节在
// GET /v1/videos/{id}/content 后面（还要带渠道密钥、会 302 到签名地址）。
// 留空后轮询会把 ResultURL 落成站内 /content 代理路径，客户拿到的永远是本站地址，
// 既不暴露上游存储域名，也不会因为签名过期而在客户侧突然 403。
func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	var parsed miliTaskResponse
	if err := common.Unmarshal(respBody, &parsed); err != nil {
		return nil, fmt.Errorf("unmarshal miliapi task result failed: %s", truncateBody(respBody))
	}
	result := &relaycommon.TaskInfo{Code: 0}
	switch strings.ToLower(strings.TrimSpace(parsed.Status)) {
	case "queued", "pending":
		result.Status = model.TaskStatusQueued
	case "in_progress", "processing", "running":
		result.Status = model.TaskStatusInProgress
	case "completed", "succeeded", "success":
		result.Status = model.TaskStatusSuccess
	case "failed", "cancelled", "canceled":
		result.Status = model.TaskStatusFailure
		if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
			result.Reason = miliFailureReason(parsed.Error.Code, parsed.Error.Message)
		} else {
			result.Reason = taskcommon.NormalizeFailureReason("")
		}
	default:
		// 未知状态保持 queued 而不是判失败：状态字段抖动不该让客户白付一单。
		result.Status = model.TaskStatusQueued
	}
	if parsed.Progress > 0 && parsed.Progress < 100 {
		result.Progress = fmt.Sprintf("%d%%", parsed.Progress)
	}
	return result, nil
}

// miliFailureReason 把上游错误码翻成客户能理解的原因。
//
// 上游文档明确：资源不足时 status=failed + code=video_generation_failed，
// 只有请求头带 Mili-Error-Details: 1 时才给细分码 generation_capacity_unavailable。
// 这里按「资源不足」优先识别 —— 它**不是**内容违规，不能让客户以为提示词有问题。
func miliFailureReason(code, message string) string {
	switch strings.TrimSpace(code) {
	case "generation_capacity_unavailable", "video_generation_failed":
		if strings.Contains(message, "资源") || code == "generation_capacity_unavailable" {
			return "当前生成资源暂时不足，请稍后重试"
		}
	case "reference_structure_invalid":
		return "参考素材的类型、数量或格式不符合要求：" + message
	}
	return taskcommon.NormalizeFailureReason(message)
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

// ConvertToOpenAIVideo 把 `GET /v1/videos/{id}` 的响应改写成对客口径。
func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	if task == nil {
		return nil, fmt.Errorf("nil task")
	}
	origin := task.PublicModelName()
	video := dto.NewOpenAIVideo()
	video.ID = task.TaskID
	video.TaskID = task.TaskID
	video.Model = origin
	video.Status = task.Status.ToVideoStatus()
	video.SetProgressStr(task.Progress)
	video.CreatedAt = task.CreatedAt
	video.CompletedAt = task.UpdatedAt
	switch task.Status {
	case model.TaskStatusSuccess:
		if task.TaskID != "" {
			video.SetMetadata("url", taskcommon.BuildProxyURL(task.TaskID))
		}
	case model.TaskStatusFailure:
		video.Error = &dto.OpenAIVideoError{Message: model.RedactUpstreamText(task.FailReason, origin)}
	}
	return common.Marshal(video)
}

func truncateBody(body []byte) string {
	const limit = 512
	text := strings.TrimSpace(string(body))
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "…"
}
