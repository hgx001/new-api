package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
)

func TestDetectModelCapability(t *testing.T) {
	cases := []struct {
		name      string
		endpoints []constant.EndpointType
		want      ModelCapability
	}{
		{"gpt-image-2.6-sunburst", []constant.EndpointType{constant.EndpointTypeImageGeneration, constant.EndpointTypeOpenAI}, ModelCapabilityImage},
		{"h3-image", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityImage},
		{"Nano Banana Pro", []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, ModelCapabilityImage},
		{"Seedream 4.5", []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, ModelCapabilityImage},
		{"midjourney-2k", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityImage},
		{"mu1-muse-image", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityImage},
		{"kimi-k2.8", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityText},
		{"minimax_h3_omni", []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, ModelCapabilityVideo},
		{"seedance-2-5", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityVideo},
		{"speech-2.8-hd", []constant.EndpointType{constant.EndpointTypeOpenAI}, ModelCapabilityAudio},
		{"wan-3.0-yz", []constant.EndpointType{constant.EndpointTypeOpenAIVideo}, ModelCapabilityVideo},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, DetectModelCapability(tc.name, tc.endpoints), tc.name)
	}
}

func TestParseModelCapability(t *testing.T) {
	for _, raw := range []string{"text", "IMAGE", " video ", "Audio"} {
		_, ok := ParseModelCapability(raw)
		assert.True(t, ok, raw)
	}
	for _, raw := range []string{"", "picture", "image-generation"} {
		_, ok := ParseModelCapability(raw)
		assert.False(t, ok, raw)
	}
}
