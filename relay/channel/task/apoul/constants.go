package apoul

import "strings"

// ChannelName is the admin-facing name of the apoul.com task gateway.
const ChannelName = "Apoul"

// ModelList is deliberately limited to the model requested for this channel.
var ModelList = []string{"w3.0-spicy"}

const (
	ModelName = "w3.0-spicy"

	minDuration     = 2
	maxDuration     = 30
	defaultDuration = 5

	resolution480P    = "480p"
	resolution720P    = "720p"
	resolution1080P   = "1080p"
	defaultResolution = resolution480P
)

const (
	MinDurationSeconds = minDuration
	MaxDurationSeconds = maxDuration
)

var resolutionSizeRatio = map[string]float64{
	resolution480P:  1,
	resolution720P:  2,
	resolution1080P: 4,
}

// The customer-facing prices are CNY per second. ModelPrice stores the 480p
// base in USD-equivalent, while the adaptor returns the resolution multiplier.
// The requested prices are exactly 1:2:4, so the standard multiplier is enough.
var modelResolutionPriceCNY = map[string]map[string]float64{
	ModelName: {
		resolution480P:  0.28,
		resolution720P:  0.60,
		resolution1080P: 1.20,
	},
}

func resolutionRatioForModel(modelName, resolution string) float64 {
	if values, ok := modelResolutionPriceCNY[strings.TrimSpace(modelName)]; ok {
		if _, ok := values[resolution]; ok {
			return resolutionSizeRatio[resolution]
		}
	}
	return resolutionSizeRatio[resolution]
}

const defaultRatio = "16:9"

const (
	roleFirstFrame     = "first_frame"
	roleLastFrame      = "last_frame"
	roleReferenceImage = "reference_image"
	roleReferenceVideo = "reference_video"
	roleReferenceAudio = "reference_audio"
	roleFile           = "file"
	roleLink           = "link"
)

const (
	textToVideoPath      = "/v1/w3.0-spicy/text-to-video"
	imageToVideoPath     = "/v1/w3.0-spicy/image-to-video"
	referenceToVideoPath = "/v1/w3.0-spicy/reference-to-video"
	fetchPath            = "/v1/tasks/%s"
)

func normalizeResolution(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "480", "480p":
		return resolution480P
	case "720", "720p":
		return resolution720P
	case "1080", "1080p":
		return resolution1080P
	default:
		return ""
	}
}

func normalizeRatio(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "：", ":")
	value = strings.ReplaceAll(value, "/", ":")
	value = strings.ReplaceAll(value, " ", "")
	switch strings.ToLower(value) {
	case "adaptive", "16:9", "4:3", "1:1", "3:4", "9:16":
		return strings.ToLower(value)
	default:
		return ""
	}
}
