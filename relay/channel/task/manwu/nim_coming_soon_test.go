package manwu

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 用户口径（2026-12-09）：Nim 先上架，调用时显示「敬请期待」。
// 必须在入口校验阶段拒绝：不转发、不预扣、不产生真实生成。
func TestNimModelsAreListedButRejectedAtEntry(t *testing.T) {
	require.True(t, constant.IsNimFamily("nim-kling-4.0"))
	require.True(t, constant.IsNimFamily("  nim-veo-3.1-lite "))
	require.False(t, constant.IsNimFamily("nim-not-a-real-model"))
	require.False(t, constant.IsNimFamily("cp-seedance-2.0"))

	for _, model := range []string{"nim-kling-4.0", "nim-seedance-2.5"} {
		c, info, a := postVideoCtx(t, `{"model":"`+model+`","prompt":"a cube"}`)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, model)
		assert.Equal(t, "model_coming_soon", taskErr.Code, model)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, model)
		assert.Contains(t, taskErr.Message, constant.NimComingSoonMessage, model)
		// 拒绝发生在写回 task_request 之前：不会留下可被提交的归一化请求。
		_, err := getNormalizedRequest(c)
		assert.Error(t, err, model)
	}
}
