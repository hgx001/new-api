package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQwenASRPublishedEndpoint(t *testing.T) {
	for _, name := range []string{"qwen3-asr-flash"} {
		endpoints := GetEndpointTypesByChannelType(constant.ChannelTypeAli, name)
		require.Equal(t, []constant.EndpointType{constant.EndpointTypeAudioTranscription}, endpoints)
		endpoint, ok := GetDefaultEndpointInfo(endpoints[0])
		require.True(t, ok)
		assert.Equal(t, "/v1/audio/transcriptions", endpoint.Path)
		assert.Equal(t, ModelCapabilityAudio, DetectModelCapability(name, endpoints))
	}
	// 退役的公开名不再发布语音端点（2026-12-09 公开名统一为 qwen3-asr-flash，
	// 上游 qwen-audio-3.1-asr-flash 只经渠道 model_mapping 内部使用）
	assert.NotEqual(t, []constant.EndpointType{constant.EndpointTypeAudioTranscription},
		GetEndpointTypesByChannelType(constant.ChannelTypeAli, "qwen-audio-3.1-asr-flash"))
}
