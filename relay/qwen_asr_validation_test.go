package relay

import (
	"errors"
	"net/http"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
)

func TestQwenASRInvalidInputIsClientError(t *testing.T) {
	for _, model := range []string{"qwen-audio-3.1-asr-flash", "qwen3-asr-flash"} {
		err := audioConversionError(&relaycommon.RelayInfo{OriginModelName: model}, errors.New("unsupported response_format"))
		assert.Equal(t, http.StatusBadRequest, err.StatusCode)
		assert.True(t, types.IsSkipRetryError(err))
	}
	other := audioConversionError(&relaycommon.RelayInfo{OriginModelName: "other"}, errors.New("unsupported response_format"))
	assert.Equal(t, http.StatusInternalServerError, other.StatusCode)
}
