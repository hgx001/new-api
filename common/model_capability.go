package common

import (
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/constant"
)

// ModelCapability is the modality a model produces, used to place it in the
// infinite canvas (text chat, image creation, video creation, audio creation).
type ModelCapability string

const (
	ModelCapabilityText  ModelCapability = "text"
	ModelCapabilityImage ModelCapability = "image"
	ModelCapabilityVideo ModelCapability = "video"
	ModelCapabilityAudio ModelCapability = "audio"
)

var (
	// 名字规则与前端 web/default/src/features/canvas/capability.ts 保持一致：
	// 端点标记优先，名字只在没有标记时兜底；图片先于视频，免得 h3-image 这类
	// 名字被视频侧的 h3 抢走。
	modelCapabilityImagePattern = regexp.MustCompile(`(?i)seedream|banana|nano|image|imagen|flux|dall|midjourney|mj\d|mj2|muse|z-image|qwen-image|t2i`)
	modelCapabilityVideoPattern = regexp.MustCompile(`(?i)seedance|wan\d|wan3|wanx|sora|veo|kling|vidu|hailuo|hunyuan-?video|magi|omni|h3|video`)
	modelCapabilityAudioPattern = regexp.MustCompile(`(?i)tts|speech|voice|audio|music|suno`)
)

// ParseModelCapability normalizes a stored capability name. Unknown values are
// rejected so a typo cannot silently hide a model from the canvas.
func ParseModelCapability(raw string) (ModelCapability, bool) {
	switch ModelCapability(strings.ToLower(strings.TrimSpace(raw))) {
	case ModelCapabilityText:
		return ModelCapabilityText, true
	case ModelCapabilityImage:
		return ModelCapabilityImage, true
	case ModelCapabilityVideo:
		return ModelCapabilityVideo, true
	case ModelCapabilityAudio:
		return ModelCapabilityAudio, true
	}
	return "", false
}

// DetectModelCapability places a model by its declared endpoints first and its
// name second.
//
// The endpoint marker wins because it is what the platform actually serves:
// image-generation means a synchronous image endpoint, while a task-protocol
// image model only declares openai-video. Names decide the rest, image before
// video so names such as h3-image are not captured by a video pattern.
func DetectModelCapability(modelName string, endpoints []constant.EndpointType) ModelCapability {
	name := strings.TrimSpace(modelName)
	if slices.Contains(endpoints, constant.EndpointTypeAudioTranscription) {
		return ModelCapabilityAudio
	}
	if slices.Contains(endpoints, constant.EndpointTypeImageGeneration) {
		return ModelCapabilityImage
	}
	if modelCapabilityImagePattern.MatchString(name) {
		return ModelCapabilityImage
	}
	if modelCapabilityVideoPattern.MatchString(name) {
		return ModelCapabilityVideo
	}
	if modelCapabilityAudioPattern.MatchString(name) {
		return ModelCapabilityAudio
	}
	if slices.Contains(endpoints, constant.EndpointTypeOpenAIVideo) {
		return ModelCapabilityVideo
	}
	return ModelCapabilityText
}
