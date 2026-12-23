package apoul

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type TaskAdaptor struct {
	taskcommon.BaseBilling
	ChannelType int
	apiKey      string
	baseURL     string
	proxy       string
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	if info == nil {
		return
	}
	a.ChannelType = info.ChannelType
	a.baseURL = strings.TrimRight(strings.TrimSpace(info.ChannelBaseUrl), "/")
	a.apiKey = info.ApiKey
	a.proxy = info.ChannelSetting.Proxy
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if taskErr := relaycommon.ValidateMultipartDirect(c, info); taskErr != nil {
		return taskErr
	}
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return localError("field prompt is required", "invalid_request")
	}
	if _, err := resolveDuration(req); err != nil {
		return localError(err.Error(), "invalid_duration")
	}
	if _, err := resolveResolution(req); err != nil {
		return localError(err.Error(), "invalid_resolution")
	}
	if _, err := resolveRatio(req); err != nil {
		return localError(err.Error(), "invalid_ratio")
	}
	bundle, err := collectMedia(req)
	if err != nil {
		return localError(err.Error(), "invalid_input_reference")
	}
	if info != nil {
		if bundle.hasReference() {
			info.Action = constant.TaskActionReferenceGenerate
		} else if len(bundle.Images) > 0 {
			info.Action = constant.TaskActionGenerate
		} else {
			info.Action = constant.TaskActionTextGenerate
		}
	}
	// apoul accepts base64 for the image_url field, but all other media fields
	// must be HTTPS URLs. Keep the existing staging path for data-URI images.
	staged, err := stageDataURIImages(c, bundle)
	if err != nil {
		return localError(err.Error(), "invalid_input_reference")
	}
	if staged != bundle {
		c.Set(stagedMediaContextKey, staged)
	}
	if len(bundle.Videos) > 0 {
		client, clientErr := service.GetHttpClientWithProxy(a.proxy)
		if clientErr != nil {
			return localError(clientErr.Error(), "invalid_input_reference")
		}
		urls := make([]string, 0, len(bundle.Videos))
		for _, item := range bundle.Videos {
			urls = append(urls, item.URL)
		}
		seconds, probeErr := taskcommon.ProbeAndEnforceReferenceVideos(c.Request.Context(), urls, 15, client)
		if probeErr != nil {
			return localError(probeErr.Error(), "invalid_input_reference")
		}
		c.Set(refVideoSecondsContextKey, seconds)
	}
	return nil
}

const refVideoSecondsContextKey = "apoul_ref_video_seconds"

func localError(message, code string) *dto.TaskError {
	return service.TaskErrorWrapperLocal(fmt.Errorf("%s", message), code, http.StatusBadRequest)
}

func (a *TaskAdaptor) EstimateBilling(c *gin.Context, info *relaycommon.RelayInfo) map[string]float64 {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return map[string]float64{"seconds": defaultDuration, "size": 1}
	}
	duration, err := resolveDuration(req)
	if err != nil {
		duration = defaultDuration
	}
	resolution, err := resolveResolution(req)
	if err != nil {
		resolution = defaultResolution
	}
	seconds := duration
	if raw, ok := c.Get(refVideoSecondsContextKey); ok {
		if value, ok := raw.(int); ok {
			seconds += value
		}
	}
	modelName := ""
	if info != nil {
		modelName = info.OriginModelName
	}
	ratio := resolutionRatioForModel(modelName, resolution)
	if ratio <= 0 {
		ratio = 1
	}
	return map[string]float64{"seconds": float64(seconds), "size": ratio}
}

func (a *TaskAdaptor) BuildRequestURL(info *relaycommon.RelayInfo) (string, error) {
	path := textToVideoPath
	if info != nil {
		switch info.Action {
		case constant.TaskActionGenerate, constant.TaskActionFirstTailGenerate:
			path = imageToVideoPath
		case constant.TaskActionReferenceGenerate:
			path = referenceToVideoPath
		}
	}
	return strings.TrimRight(a.baseURL, "/") + path, nil
}

func (a *TaskAdaptor) BuildRequestHeader(c *gin.Context, req *http.Request, info *relaycommon.RelayInfo) error {
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.GetHeader("Idempotency-Key") != "" {
		req.Header.Set("Idempotency-Key", c.GetHeader("Idempotency-Key"))
	} else if c.GetString("apoul_idempotency_key") == "" {
		c.Set("apoul_idempotency_key", uuid.New().String())
		req.Header.Set("Idempotency-Key", c.GetString("apoul_idempotency_key"))
	} else {
		req.Header.Set("Idempotency-Key", c.GetString("apoul_idempotency_key"))
	}
	return nil
}

type mediaItem struct {
	URL  string `json:"url"`
	Role string `json:"role,omitempty"`
}
type submitRequest struct {
	Prompt             string   `json:"prompt"`
	Duration           int      `json:"duration_seconds"`
	Resolution         string   `json:"resolution"`
	Ratio              string   `json:"ratio,omitempty"`
	GenerateAudio      *bool    `json:"generate_audio,omitempty"`
	PromptExtend       *bool    `json:"prompt_extend,omitempty"`
	Seed               *int64   `json:"seed,omitempty"`
	ImageURL           string   `json:"image_url,omitempty"`
	LastFrameURL       string   `json:"last_frame_url,omitempty"`
	ReferenceImageURLs []string `json:"reference_image_urls,omitempty"`
	ReferenceAudioURLs []string `json:"reference_audio_urls,omitempty"`
	ReferenceVideoURLs []string `json:"reference_video_urls,omitempty"`
	FileURL            string   `json:"file_url,omitempty"`
	LinkURL            string   `json:"link_url,omitempty"`
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil, err
	}
	duration, err := resolveDuration(req)
	if err != nil {
		return nil, err
	}
	resolution, err := resolveResolution(req)
	if err != nil {
		return nil, err
	}
	ratio, err := resolveRatio(req)
	if err != nil {
		return nil, err
	}
	media, err := collectMedia(req)
	if err != nil {
		return nil, err
	}
	if staged, ok := c.Get(stagedMediaContextKey); ok {
		if bundle, ok := staged.(*mediaBundle); ok {
			media = bundle
		}
	}
	body := submitRequest{Prompt: req.Prompt, Duration: duration, Resolution: resolution, Ratio: ratio, Seed: req.Seed}
	if req.AudioEnabled != nil {
		body.GenerateAudio = req.AudioEnabled
	}
	if req.Metadata != nil {
		if raw, ok := req.Metadata["generate_audio"].(bool); ok {
			body.GenerateAudio = &raw
		}
		if raw, ok := req.Metadata["prompt_extend"].(bool); ok {
			body.PromptExtend = &raw
		}
	}
	if len(media.Images) > 0 {
		first, last, refs := "", "", make([]string, 0)
		for _, item := range media.Images {
			switch item.Role {
			case roleFirstFrame:
				first = item.URL
			case roleLastFrame:
				last = item.URL
			default:
				refs = append(refs, item.URL)
			}
		}
		body.ImageURL, body.LastFrameURL, body.ReferenceImageURLs = first, last, refs
	}
	for _, item := range media.Videos {
		body.ReferenceVideoURLs = append(body.ReferenceVideoURLs, item.URL)
	}
	for _, item := range media.Audios {
		body.ReferenceAudioURLs = append(body.ReferenceAudioURLs, item.URL)
	}
	if len(media.Files) > 0 {
		body.FileURL = media.Files[0].URL
	}
	if len(media.Links) > 0 {
		body.LinkURL = media.Links[0].URL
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

type submitResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Error  *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (string, []byte, *dto.TaskError) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", nil, service.TaskErrorWrapper(err, "read_response_body_failed", 500)
	}
	_ = resp.Body.Close()
	var parsed submitResponse
	if err := common.Unmarshal(body, &parsed); err != nil {
		return "", nil, service.TaskErrorWrapper(fmt.Errorf("unmarshal response failed: %w", err), "unmarshal_response_body_failed", 500)
	}
	if strings.TrimSpace(parsed.ID) == "" {
		return "", nil, service.TaskErrorWrapper(fmt.Errorf("upstream returned no task id: %s", truncate(body)), "invalid_response", http.StatusBadGateway)
	}
	video := dto.NewOpenAIVideo()
	video.ID = publicTaskID(info)
	video.TaskID = publicTaskID(info)
	video.Model = publicModelName(info)
	video.Status = "queued"
	video.CreatedAt = time.Now().Unix()
	c.JSON(http.StatusOK, video)
	return parsed.ID, body, nil
}

func (a *TaskAdaptor) FetchTask(baseURL, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok || strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("invalid task_id")
	}
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+fmt.Sprintf(fetchPath, url.PathEscape(taskID)), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

type taskDetail struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Output *struct {
		Assets []struct {
			URL  string `json:"url"`
			Type string `json:"type"`
		} `json:"assets"`
	} `json:"output"`
	Error *struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	var detail taskDetail
	if err := common.Unmarshal(respBody, &detail); err != nil {
		return nil, err
	}
	result := &relaycommon.TaskInfo{Code: 0}
	switch strings.ToLower(strings.TrimSpace(detail.Status)) {
	case "pending", "queued":
		result.Status = model.TaskStatusQueued
		result.Progress = taskcommon.ProgressQueued
	case "processing", "running", "in_progress":
		result.Status = model.TaskStatusInProgress
		result.Progress = taskcommon.ProgressInProgress
	case "succeeded", "success", "completed":
		if u := resolveResultURL(detail); u != "" {
			result.Status = model.TaskStatusSuccess
			result.Progress = taskcommon.ProgressComplete
			result.Url = u
		} else {
			result.Status = model.TaskStatusInProgress
			result.Progress = taskcommon.ProgressInProgress
		}
	case "failed", "cancelled", "canceled", "expired":
		result.Status = model.TaskStatusFailure
		result.Progress = taskcommon.ProgressComplete
		result.Reason = firstNonEmpty(errorMessage(detail.Error), detail.Status, taskcommon.ReasonUpstreamFailure)
	default:
		result.Status = model.TaskStatusInProgress
		result.Progress = taskcommon.ProgressInProgress
	}
	return result, nil
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(task *model.Task) ([]byte, error) {
	video := dto.NewOpenAIVideo()
	video.ID = task.TaskID
	video.TaskID = task.TaskID
	video.Model = task.PublicModelName()
	video.Status = task.Status.ToVideoStatus()
	video.SetProgressStr(task.Progress)
	video.CreatedAt = task.CreatedAt
	video.CompletedAt = task.UpdatedAt
	if task.Status == model.TaskStatusSuccess {
		video.SetMetadata("url", taskcommon.BuildProxyURL(task.TaskID))
	}
	if task.Status == model.TaskStatusFailure {
		video.Error = &dto.OpenAIVideoError{Message: model.RedactUpstreamText(task.FailReason, video.Model)}
	}
	return common.Marshal(video)
}
func (a *TaskAdaptor) GetModelList() []string { return ModelList }
func (a *TaskAdaptor) GetChannelName() string { return ChannelName }

func resolveDuration(req relaycommon.TaskSubmitReq) (int, error) {
	value := req.Duration
	if value == 0 && strings.TrimSpace(req.Seconds) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(req.Seconds))
		if err != nil {
			return 0, fmt.Errorf("seconds must be an integer")
		}
		value = parsed
	}
	if value == 0 && req.Metadata != nil {
		for _, key := range []string{"duration", "seconds"} {
			if parsed, ok := toInt(req.Metadata[key]); ok && parsed != 0 {
				value = parsed
				break
			}
		}
	}
	if value == 0 {
		value = defaultDuration
	}
	if value < minDuration || value > maxDuration {
		return 0, fmt.Errorf("duration must be between %d and %d seconds", minDuration, maxDuration)
	}
	return value, nil
}
func resolveResolution(req relaycommon.TaskSubmitReq) (string, error) {
	value := normalizeResolution(req.Resolution)
	if value == "" && req.Metadata != nil {
		if raw, ok := req.Metadata["resolution"].(string); ok {
			value = normalizeResolution(raw)
		}
	}
	if value == "" && strings.TrimSpace(req.Resolution) != "" {
		return "", fmt.Errorf("resolution must be one of 480p, 720p, 1080p")
	}
	if value == "" {
		value = defaultResolution
	}
	return value, nil
}
func resolveRatio(req relaycommon.TaskSubmitReq) (string, error) {
	value := ""
	if req.Metadata != nil {
		if raw, ok := req.Metadata["ratio"].(string); ok {
			value = normalizeRatio(raw)
		}
		if value == "" {
			if raw, ok := req.Metadata["aspect_ratio"].(string); ok {
				value = normalizeRatio(raw)
			}
		}
	}
	if value == "" {
		value = normalizeRatio(req.Ratio)
	}
	if value == "" {
		value = normalizeRatio(req.AspectRatio)
	}
	if value == "" {
		value = defaultRatio
	}
	if value == "" {
		return "", fmt.Errorf("unsupported ratio")
	}
	return value, nil
}
func toInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil
	default:
		return 0, false
	}
}
func publicTaskID(info *relaycommon.RelayInfo) string {
	if info == nil {
		return ""
	}
	return info.PublicTaskIDOrEmpty()
}
func publicModelName(info *relaycommon.RelayInfo) string {
	if info == nil {
		return ""
	}
	return info.PublicModelName()
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
func errorMessage(value *struct {
	Message string `json:"message"`
	Code    string `json:"code"`
}) string {
	if value == nil {
		return ""
	}
	return firstNonEmpty(value.Message, value.Code)
}
func resolveResultURL(detail taskDetail) string {
	if detail.Output == nil {
		return ""
	}
	for _, asset := range detail.Output.Assets {
		if strings.TrimSpace(asset.URL) != "" {
			return strings.TrimSpace(asset.URL)
		}
	}
	return ""
}
func truncate(body []byte) string {
	const limit = 512
	if len(body) <= limit {
		return string(body)
	}
	return string(body[:limit]) + "..."
}
