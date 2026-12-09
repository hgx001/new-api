package common

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQwenASRPublishedEndpoint(t *testing.T) {
	for _, name := range []string{"qwen-audio-3.1-asr-flash", "qwen3-asr-flash"} {
		endpoints := GetEndpointTypesByChannelType(constant.ChannelTypeAli, name)
		require.Equal(t, []constant.EndpointType{constant.EndpointTypeAudioTranscription}, endpoints)
		endpoint, ok := GetDefaultEndpointInfo(endpoints[0])
		require.True(t, ok)
		assert.Equal(t, "/v1/audio/transcriptions", endpoint.Path)
		assert.Equal(t, ModelCapabilityAudio, DetectModelCapability(name, endpoints))
	}
}
