package common

import "strings"

var (
	// OpenAIResponseOnlyModels is a list of models that are only available for OpenAI responses.
	OpenAIResponseOnlyModels = []string{
		"o3-pro",
		"o3-deep-research",
		"o4-mini-deep-research",
	}
	ImageGenerationModels = []string{
		"dall-e-3",
		"dall-e-2",
		"gpt-image-1",
		"gpt-image-2",
		"prefix:imagen-",
		"flux-",
		"flux.1-",
		"gemini-3-pro-image-preview",
		"gemini-3.1-flash-image-preview",
		"doubao-seedream-5-0-260128",
		// h3-image（2026-11-13）：GPU MiniMax H3-Image，同步 /v1/images/generations。
		// 不加这一项，GetEndpointTypesByChannelType 只给出 OpenAI 聊天端点，
		// 模型广场会把图片模型显示成聊天模型。
		"h3-image",
		// qwen-image-2.1-omni（2026-12-24）：GPU Qwen-Image-2.1 Omni，
		// 同步 /v1/images/generations。
		"qwen-image-2.1-omni",
	}
	OpenAITextModels = []string{
		"gpt-",
		"o1",
		"o3",
		"o4",
		"chatgpt",
	}
)

func IsOpenAIResponseOnlyModel(modelName string) bool {
	for _, m := range OpenAIResponseOnlyModels {
		if strings.Contains(modelName, m) {
			return true
		}
	}
	return false
}

func IsImageGenerationModel(modelName string) bool {
	modelName = strings.ToLower(modelName)
	for _, m := range ImageGenerationModels {
		if strings.Contains(modelName, m) {
			return true
		}
		if strings.HasPrefix(m, "prefix:") && strings.HasPrefix(modelName, strings.TrimPrefix(m, "prefix:")) {
			return true
		}
	}
	return false
}

func IsOpenAITextModel(modelName string) bool {
	modelName = strings.ToLower(modelName)
	for _, m := range OpenAITextModels {
		if strings.Contains(modelName, m) {
			return true
		}
	}
	return false
}
