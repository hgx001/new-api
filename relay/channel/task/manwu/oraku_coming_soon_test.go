package manwu

import (
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 用户口径（2026-12-13 沿用 Nim 的 2026-12-09 决定）：Oraku 先上架，
// 调用时显示「敬请期待」。必须在入口校验阶段拒绝：不转发、不预扣、不生成。
func TestOrakuModelsAreListedButRejectedAtEntry(t *testing.T) {
	require.True(t, constant.IsOrakuFamily("oraku-h3-max"))
	require.True(t, constant.IsOrakuFamily("  oraku-seedance-2.5 "))
	require.False(t, constant.IsOrakuFamily("oraku-not-a-real-model"))
	// 与其它站点的同款模型**不互为别名**（不同官网、不同账号池、不同计价）。
	require.False(t, constant.IsOrakuFamily("cp-seedance-2.5"))
	require.False(t, constant.IsOrakuFamily("nim-seedance-2.5-flash"))

	for _, model := range []string{"oraku-h3-max", "oraku-kling-4.0"} {
		c, info, a := postVideoCtx(t, `{"model":"`+model+`","prompt":"a cube"}`)
		taskErr := a.ValidateRequestAndSetAction(c, info)
		require.NotNil(t, taskErr, model)
		assert.Equal(t, "model_coming_soon", taskErr.Code, model)
		assert.Equal(t, http.StatusBadRequest, taskErr.StatusCode, model)
		assert.Contains(t, taskErr.Message, constant.OrakuComingSoonMessage, model)
		// 拒绝发生在写回 task_request 之前：不会留下可被提交的归一化请求。
		_, err := getNormalizedRequest(c)
		assert.Error(t, err, model)
	}
}
