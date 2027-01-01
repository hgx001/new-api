package megabyai

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// wan30Request 是上游「统一参数」契约的提交体。
//
// 契约出处：上游接入文档（https://newapi.megabyai.cc/docs）——视频任务统一用
// duration / ratio / resolution / referenceImages / referenceVideos / referenceAudios，
// 文档同时明确「不要与 seconds / size / image / input_reference 混用」。
// 所以本文件负责把本站的通用入参翻译成上游这套字段，而不是把原始 JSON 透传过去。
type wan30Request struct {
	Model           string   `json:"model"`
	Prompt          string   `json:"prompt,omitempty"`
	Duration        *int     `json:"duration,omitempty"`
	Ratio           string   `json:"ratio,omitempty"`
	Resolution      string   `json:"resolution,omitempty"`
	Seed            *int64   `json:"seed,omitempty"`
	ReferenceImages []string `json:"referenceImages,omitempty"`
	ReferenceVideos []string `json:"referenceVideos,omitempty"`
	ReferenceAudios []string `json:"referenceAudios,omitempty"`
}

// resolveWan30Resolution 把客户端的分辨率表达归一到上游的三档（480p / 720p / 1080p）。
//
// 归一不出来时必须让请求失败，不能默默落到默认档：wan-3.0 是**按次 + 分辨率档**计费
// （上游 480p ¥1.6 / 720p ¥1.8 / 1080p ¥2.0），猜错档位就是直接少收钱。
// 客户端完全没给分辨率时返回默认档，并把这个档位**显式下发**给上游，
// 保证「我们收的价」与「上游收的价」永远是同一档。
func resolveWan30Resolution(req relaycommon.TaskSubmitReq) (string, error) {
	resolution, _, err := resolveWan30ResolutionWithSource(req)
	return resolution, err
}

// resolveMegabyaiResolution 在能力表的档位白名单内解析分辨率。
//
// 与 resolveWan30Resolution 的区别：那个是 wan-3.0 的三档（480p/720p/1080p），
// 各模型只认自己能力表的档位 —— T3-seedance-2.5 只有 720p（2026-11-30 口径），
// 传 480p/1080p 必须 400，不能默默当成 720p 发上去（上游会按自己那档收费，
// 而我们对客户按别的档收了费）。
func resolveMegabyaiResolution(req relaycommon.TaskSubmitReq, caps megabyaiCapability) (string, error) {
	resolution, provided, err := resolveWan30ResolutionWithSource(req)
	if err != nil {
		return "", err
	}
	if !provided {
		return caps.defaultResolution(), nil
	}
	if !containsString(caps.Resolutions, resolution) {
		return "", fmt.Errorf("this model only supports %s, got %s", strings.Join(caps.Resolutions, ", "), resolution)
	}
	return resolution, nil
}

// defaultResolution 返回本模型在客户端未指定分辨率时要下发的档位。
// 能力表没配就用 wan30DefaultResolution（wan-3.0 的最低档）。
func (c megabyaiCapability) defaultResolution() string {
	if c.DefaultResolution != "" {
		return c.DefaultResolution
	}
	return wan30DefaultResolution
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// resolveMegabyaiDuration 解析并校验时长区间。
//
// 区间只在客户端**显式给了时长**时检查：没给就不下发（用上游默认值），
// 因为这类模型是**按次计费**，时长不参与算钱，矫成默认值没有收益。
// 给了越界值则必须 400：静默截到 4 或 30 秒，客户拿到的成片长度
// 与他要求的不一致，却看不出来为什么会变。
func resolveMegabyaiDuration(req relaycommon.TaskSubmitReq, caps megabyaiCapability) (*int, error) {
	duration := wan30Duration(req)
	if duration == nil || (caps.MinSeconds == 0 && caps.MaxSeconds == 0) {
		return duration, nil
	}
	if *duration < caps.MinSeconds || *duration > caps.MaxSeconds {
		return nil, fmt.Errorf(
			"this model supports %d-%d second videos, got %d",
			caps.MinSeconds, caps.MaxSeconds, *duration)
	}
	return duration, nil
}

// resolveWan30ResolutionWithSource 除了档位，还返回「客户端是否给过分辨率」。
//
// 区分「没给」与「给了但不是这一档」是锁定档位模型的前提：
// 没给就用锁定档位（默认），给了别的档位必须报错而不是静默改档。
func resolveWan30ResolutionWithSource(req relaycommon.TaskSubmitReq) (string, bool, error) {
	if raw := strings.TrimSpace(req.Resolution); raw != "" {
		if normalized := normalizeWan30Resolution(raw); normalized != "" {
			return normalized, true, nil
		}
		return "", true, fmt.Errorf("resolution %q is not supported, use one of %s", raw, strings.Join(wan30Resolutions, ", "))
	}
	if req.Metadata != nil {
		if raw, ok := req.Metadata["resolution"]; ok {
			text, isString := raw.(string)
			if !isString {
				return "", true, fmt.Errorf("metadata.resolution must be a string")
			}
			if strings.TrimSpace(text) != "" {
				if normalized := normalizeWan30Resolution(text); normalized != "" {
					return normalized, true, nil
				}
				return "", true, fmt.Errorf("metadata.resolution %q is not supported, use one of %s", text, strings.Join(wan30Resolutions, ", "))
			}
		}
	}
	if raw := strings.TrimSpace(req.Size); raw != "" {
		if resolution, ok := resolutionFromWan30Size(raw); ok {
			return resolution, true, nil
		}
		return "", true, fmt.Errorf("size %q is not supported, use WxH (e.g. 1280x720) or one of %s", raw, strings.Join(wan30Resolutions, ", "))
	}
	return wan30DefaultResolution, false, nil
}

// resolveLockedResolution 处理「档位被锁死」的模型（如 seedance2.5-特惠 只出 720p）。
//
// 客户端没给分辨率 → 用锁定档位；给了别的档位 → 报错（fail-loud，不静默降档）。
func resolveLockedResolution(req relaycommon.TaskSubmitReq, tier wan30LockedTier) (string, error) {
	resolution, provided, err := resolveWan30ResolutionWithSource(req)
	if err != nil {
		return "", err
	}
	if !provided {
		return tier.Resolution, nil
	}
	if resolution != tier.Resolution {
		return "", fmt.Errorf("this model only supports %s, got %s", tier.Resolution, resolution)
	}
	return resolution, nil
}

// normalizeWan30Resolution 把 "480" / "480P" / "480p" 之类的写法统一成上游档位。
func normalizeWan30Resolution(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "480", "480p":
		return "480p"
	case "720", "720p":
		return "720p"
	case "1080", "1080p":
		return "1080p"
	default:
		return ""
	}
}

// resolutionFromWan30Size 从 size 推断档位：直接写档位名，或按短边映射 WxH。
func resolutionFromWan30Size(size string) (string, bool) {
	if normalized := normalizeWan30Resolution(size); normalized != "" {
		return normalized, true
	}
	width, height, ok := parseWan30Size(size)
	if !ok {
		return "", false
	}
	short := width
	if height < short {
		short = height
	}
	switch {
	case short <= 600:
		return "480p", true
	case short <= 900:
		return "720p", true
	default:
		return "1080p", true
	}
}

// parseWan30Size 解析 "1280x720" / "1280*720" 形式的尺寸。
func parseWan30Size(size string) (int, int, bool) {
	size = strings.ReplaceAll(strings.TrimSpace(size), "*", "x")
	parts := strings.Split(size, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, errWidth := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errHeight := strconv.Atoi(strings.TrimSpace(parts[1]))
	if errWidth != nil || errHeight != nil || width <= 0 || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// resolveWan30Ratio 决定下发给上游的宽高比。
//
// 优先级（2026-11-10 审查后与全站对齐）：
//
//	metadata.ratio → metadata.aspect_ratio → 顶层 ratio / aspect_ratio
//	→ 原始请求体的 ratio → 由 size 推断
//
// 推断不出来就不下发（用上游自己的默认值），不编造比例。
//
// ⚠️ 为什么 metadata 排在最前：metadata 是站内**已验证**的传法
// （生产已有大量 9:16 走这条路），顶层/原始 body 是后来为兼容
// OpenAI 风格补的兜底。首轮修复把顶层排在 metadata 前面，与
// youzanwan3 / wan3 / xinbiapi 等包的「metadata 优先」口径相反 ——
// 同一条请求在不同渠道会解析出不同的比例。现统一为 metadata 优先。
func resolveWan30Ratio(rawRatio string, req relaycommon.TaskSubmitReq) string {
	result := relaycommon.ResolveTaskRatio(req, relaycommon.TaskRatioOptions{
		DefaultRatio: "",
		SizeToRatio:  ratioFromWan30Size,
	})
	if result.Ratio != "" {
		return result.Ratio
	}
	// 原始 body 的 ratio —— 只有拿得到原始 body 时才生效（兜底）。
	return strings.TrimSpace(rawRatio)
}

// ratioFromWan30Size 把 "1280x720" 之类的尺寸映射成宽高比；差距过大时返回 adaptive。
//
// 候选表必须与上游**共同支持**的画幅取交集：2026-12-02 补上 21:9 —— 上游 T5-seedance-2.5
// 目录写明「支持全比例」，客户用 size 写法（如 2560x1080）表达 21:9 时，
// 以前会算不出候选（最近的是 16:9，差 0.59 > 0.25）而落成 adaptive，
// 等于用一个上游没描述的值去提交。补上后 21:9 的 size 写法能正确归一。
func ratioFromWan30Size(size string) (string, bool) {
	width, height, ok := parseWan30Size(size)
	if !ok {
		return "", false
	}
	candidates := map[string]float64{
		"21:9": 21.0 / 9.0,
		"16:9": 16.0 / 9.0,
		"9:16": 9.0 / 16.0,
		"4:3":  4.0 / 3.0,
		"3:4":  3.0 / 4.0,
		"1:1":  1.0,
	}
	ratio := float64(width) / float64(height)
	best := ""
	bestDiff := math.MaxFloat64
	for name, value := range candidates {
		if diff := math.Abs(ratio - value); diff < bestDiff {
			best = name
			bestDiff = diff
		}
	}
	if bestDiff > 0.25 {
		return "adaptive", true
	}
	return best, true
}

// buildWan30Media 收集参考素材，按上游统一参数契约分成图片 / 视频 / 音频三组。
//
// 素材上限来自能力表（wan-3.0：10/5/5；T3-seedance-2.5：30/10/10）。
// 数量超限在本地 400 拦下：上游拒单要等它自己发现，而我们已经知道上限。
//
// first_frame / last_frame 也归入 referenceImages：上游统一参数里没有单独的首尾帧字段，
// 它的语义是「首张图即首帧」，与本站 wan3 渠道的口径一致。
func buildWan30Media(req relaycommon.TaskSubmitReq) ([]string, []string, []string, error) {
	return buildMegabyaiMedia(req, capabilityFor(wan30Model))
}

// buildMegabyaiMedia 是带能力表的版本（按模型区分素材上限）。
func buildMegabyaiMedia(req relaycommon.TaskSubmitReq, caps megabyaiCapability) ([]string, []string, []string, error) {
	images := make([]string, 0, 4)
	videos := make([]string, 0, 2)
	audios := make([]string, 0, 2)

	appendItem := func(kind, raw string) error {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return nil
		}
		if err := validateWan30MaterialURL(kind, raw); err != nil {
			return err
		}
		switch strings.TrimSpace(kind) {
		case "reference_image", "first_frame", "last_frame", "image":
			images = append(images, raw)
		case "reference_video", "video":
			videos = append(videos, raw)
		case "reference_audio", "audio":
			audios = append(audios, raw)
		default:
			return fmt.Errorf("media type %q is not supported", kind)
		}
		return nil
	}

	media := req.Media
	if len(media) == 0 {
		metadataMedia, err := wan30MetadataMedia(req)
		if err != nil {
			return nil, nil, nil, err
		}
		media = metadataMedia
	}
	for _, item := range media {
		if err := appendItem(item.Type, item.URL); err != nil {
			return nil, nil, nil, err
		}
	}
	// req.Images 已由 TaskSubmitReq.UnmarshalJSON 合并了 input_reference。
	for _, url := range req.Images {
		if err := appendItem("reference_image", url); err != nil {
			return nil, nil, nil, err
		}
	}
	if err := appendItem("reference_image", req.Image); err != nil {
		return nil, nil, nil, err
	}
	for _, url := range req.Audios {
		if err := appendItem("reference_audio", url); err != nil {
			return nil, nil, nil, err
		}
	}
	if err := appendItem("reference_audio", req.Audio); err != nil {
		return nil, nil, nil, err
	}
	// 顶层 video / videos 与 audio / audios 同形（TaskSubmitReq.UnmarshalJSON 已归一）。
	// 不接会让客户端传来的参考视频被静默丢弃（按纯文生建单），或绕过
	// ForbidReferenceVideo 的本地门控；其它任务适配器同样按这个口径收集。
	for _, url := range req.Videos {
		if err := appendItem("reference_video", url); err != nil {
			return nil, nil, nil, err
		}
	}
	if err := appendItem("reference_video", req.Video); err != nil {
		return nil, nil, nil, err
	}

	// 报错文案不能点名上游模型：别名模型（seedance2.5-特惠）走的是同一段校验，
	// 写死 "wan-3.0" 等于把真实上游告诉下游；脱敏层也会把它变成误导性的「上游 accepts...」。
	// 「this model」对两个对外名都成立，也和锁定档位的文案口径一致。
	if len(images) > caps.MaxImages {
		return nil, nil, nil, fmt.Errorf("this model accepts at most %d reference images", caps.MaxImages)
	}
	if caps.ForbidReferenceVideo && len(videos) > 0 {
		return nil, nil, nil, fmt.Errorf("this model does not accept reference videos")
	}
	if len(videos) > caps.MaxVideos {
		return nil, nil, nil, fmt.Errorf("this model accepts at most %d reference videos", caps.MaxVideos)
	}
	if caps.ForbidReferenceAudio && len(audios) > 0 {
		return nil, nil, nil, fmt.Errorf("this model does not accept reference audios")
	}
	if len(audios) > caps.MaxAudios {
		return nil, nil, nil, fmt.Errorf("this model accepts at most %d reference audios", caps.MaxAudios)
	}
	return images, videos, audios, nil
}

// checkWan30ReferenceVideoSeconds 校验参考视频单条时长不超过统一上限（15 秒）。
//
// 上游 wan-3.0 本身就是万相 3.0 系，官方限制是「单个 [1,15] 秒」；本站在提交前
// 探测一次，避免客户白等一轮「建单 → 预扣 → 上游拒绝 → 退款」。
// 上限口径统一由 taskcommon.MaxReferenceVideoSeconds 定义，与 wan3 / 有赞链路同一条线。
func checkWan30ReferenceVideoSeconds(videos []string) error {
	if len(videos) == 0 {
		return nil
	}
	client, err := service.GetHttpClientWithProxy("")
	if err != nil {
		return fmt.Errorf("new http client failed: %s", err.Error())
	}
	unmeasured, err := taskcommon.EnforceReferenceVideoMaxSeconds(context.Background(), videos, taskcommon.MaxReferenceVideoSeconds, client)
	if len(unmeasured) > 0 {
		common.SysLog(fmt.Sprintf("megabyai 参考视频时长无法探测，放行（无法判断是否超限）：%v", unmeasured))
	}
	return err
}

// probeMegabyaiReferenceVideoBillingSeconds 探测参考视频总秒数，供**计费**使用。
//
// 与 checkWan30ReferenceVideoSeconds 的区别：那个是「限长门控」，探测不到就放行
// （客户素材地址可能只对上游可达，我们抓不到不代表超限）；本函数是**计费依赖**，
// 探测失败必须 fail-loud —— 拿不到时长却按 0 秒放行 = 每单按秒白送成本，
// 而 EstimateBilling 没有错误返回值、无法在计费阶段再拒单。
//
// 所以凡进 megabyaiRefVideoSecondsBilledModels 的模型（当前是 m1 两档）一律走这里，
// 在 validate 阶段（预扣费之前）把 error 转成 400 本地错，既不扣费也不 AutoBan。
//
// 返回值是逐条四舍五入到整秒后的合计（与 wan3 / 有赞同口径）：上游按整秒收。
func probeMegabyaiReferenceVideoBillingSeconds(videos []string) (int, error) {
	if len(videos) == 0 {
		return 0, nil
	}
	client, err := service.GetHttpClientWithProxy("")
	if err != nil {
		return 0, fmt.Errorf("new http client failed: %s", err.Error())
	}
	return taskcommon.ProbeAndEnforceReferenceVideos(
		context.Background(), videos, taskcommon.MaxReferenceVideoSeconds, client)
}

// validateWan30MaterialURL 参考素材必须是上游能自己抓取的公网 http(s) URL。
//
// 上游文档写的是「参考图 URL / 参考视频 URL / 参考音频 URL」——上游要自己去拉这些地址，
// data: / blob: / 相对路径 / 没有 host 的地址对它都不可达，提交上去必然失败：
// 用户付了钱、任务跑完才报「素材取不到」，是最差的一种失败。
// 与 manwu / wan3 通道的既有约定保持一致：非 http(s) 一律本地 400。
func validateWan30MaterialURL(kind, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		// ⚠️ 脱敏后再回显：raw 可能是 base64 data URL，原样回显等于把整张图片
		// 的字节流写进 400 响应体与网关日志。
		return fmt.Errorf("%s must be a public http(s) URL, got %s", kind, taskcommon.RedactMaterialURL(raw))
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("%s must be a public http(s) URL, got %s", kind, taskcommon.RedactMaterialURL(raw))
	}
	return nil
}

// wan30RestoreImages 把被平台语义覆盖掉的 images 数组找回来。
//
// 平台的 Sora 语义规定：input_reference 是「单图字段」，一旦存在就把整个 images 数组
// 替换成它自己（见 relay/common/relay_utils.go 的 validateMultipartDirect）。
// wan-3.0 支持多参考图（图 ≤10），两者并存时静默丢图 = 用户付了 ¥3 却没带参考图，
// 成片里什么也没有。所以这里从原始请求体里把 images 取回来，与 input_reference 合并。
//
// 只在「input_reference 是字符串（触发覆盖）」且「原始 body 里确有 images」时生效；
// 拿不到原始 body 时保持平台原样（宁可少合也不要凭空编素材）。
func wan30RestoreImages(c *gin.Context, req relaycommon.TaskSubmitReq) (relaycommon.TaskSubmitReq, bool) {
	if strings.TrimSpace(req.InputReference) == "" {
		return req, false
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return req, false
	}
	raw, err := storage.Bytes()
	if err != nil || len(raw) == 0 {
		return req, false
	}
	var body struct {
		Images json.RawMessage `json:"images"`
	}
	if err := common.Unmarshal(raw, &body); err != nil || len(body.Images) == 0 {
		return req, false
	}
	images, err := parseWan30URLList(body.Images)
	if err != nil || len(images) == 0 {
		return req, false
	}
	restored := make([]string, 0, len(images)+1)
	restored = append(restored, images...)
	restored = append(restored, strings.TrimSpace(req.InputReference))
	req.Images = restored
	return req, true
}

// parseWan30URLList 解析「字符串或字符串数组」两种写法（与平台解析 images 的口径一致）。
func parseWan30URLList(raw json.RawMessage) ([]string, error) {
	var list []string
	if err := common.Unmarshal(raw, &list); err == nil {
		return list, nil
	}
	var single string
	if err := common.Unmarshal(raw, &single); err == nil {
		return []string{single}, nil
	}
	return nil, fmt.Errorf("images must be a string or an array of strings")
}

// wan30MetadataMedia 兼容把素材放在 metadata.media 里的客户端。
func wan30MetadataMedia(req relaycommon.TaskSubmitReq) ([]relaycommon.TaskMedia, error) {
	if req.Metadata == nil {
		return nil, nil
	}
	raw, ok := req.Metadata["media"]
	if !ok {
		if input, inputOK := req.Metadata["input"].(map[string]interface{}); inputOK {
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
		return nil, err
	}
	return media, nil
}

// wan30Duration 解析时长：客户端给 duration 或 seconds 都认，都没给就不下发
// （用上游自己的默认时长，不替客户编一个）。
func wan30Duration(req relaycommon.TaskSubmitReq) *int {
	if req.Duration > 0 {
		duration := req.Duration
		return &duration
	}
	if raw := strings.TrimSpace(req.Seconds); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
			return &seconds
		}
	}
	return nil
}

// wan30LockedDuration 处理「时长被锁死」的模型（如 seedance2.5-特惠 只出 30 秒）。
//
// 客户端没给时长 → 用锁定时长并显式下发；给了别的时长 → 报错（fail-loud）。
// duration 与 seconds 都认，两个字段都校验：给了一致的值没问题，
// 给了互相矛盾的值（duration=30 + seconds=5）也要报错，不能只看一个字段。
func wan30LockedDuration(req relaycommon.TaskSubmitReq, tier wan30LockedTier) (*int, error) {
	if req.Duration != 0 && req.Duration != tier.Duration {
		return nil, fmt.Errorf("this model only supports %d seconds, got duration=%d", tier.Duration, req.Duration)
	}
	if raw := strings.TrimSpace(req.Seconds); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Errorf("seconds must be an integer")
		}
		if seconds != tier.Duration {
			return nil, fmt.Errorf("this model only supports %d seconds, got seconds=%s", tier.Duration, raw)
		}
	}
	duration := tier.Duration
	return &duration, nil
}
