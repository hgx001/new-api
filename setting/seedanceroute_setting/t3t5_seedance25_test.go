package seedanceroute_setting

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withT3T5Policy 把策略临时替换成 payload，测试结束恢复原样。
//
// 全局状态是 process-wide 的（option 分发也走同一个入口），
// 所以每个用例都必须显式恢复，否则会污染同包其它用例。
func withT3T5Policy(t *testing.T, payload string) {
	t.Helper()
	previous := MarshalJSONString()
	require.NoError(t, UpdateFromJSONString(payload))
	t.Cleanup(func() {
		_ = UpdateFromJSONString(previous)
	})
}

// 旧的生产 option JSON 里没有这个字段：解析后必须是 false（不改派）。
func TestT3T5Seedance25DefaultsOff(t *testing.T) {
	withT3T5Policy(t, `{"enabled":false}`)

	assert.False(t, IsT3T5Seedance25Enabled(),
		"没配这个字段时必须默认关闭，升级当天流量逐字节不变")
}

// With 只改本字段：这是另一个商品，不许连带改别的开关（也不需要互斥）。
func TestWithT3T5Seedance25EnabledOnlyTouchesOwnField(t *testing.T) {
	withT3T5Policy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],`+
		`"target_model":"seedance-2-5","wan3_guanwang_tj_enabled":true}`)

	enabled := WithT3T5Seedance25Enabled(true)
	assert.True(t, enabled.T3T5Seedance25Enabled)
	assert.True(t, enabled.Wan3GuanwangTJEnabled,
		"打开 T3/T5 开关不能顺手关掉万相客美开关（不同商品不互斥）")
	assert.Equal(t, []string{"seedance2.5-特惠"}, enabled.SourceModels)
	assert.NotZero(t, enabled.UpdatedAt)

	disabled := WithT3T5Seedance25Enabled(false)
	assert.False(t, disabled.T3T5Seedance25Enabled)
	assert.True(t, disabled.Wan3GuanwangTJEnabled)
}

// JSON 往返：写进 option 的字段必须能原样读回来（落库 → 重启 → 再解析）。
func TestT3T5Seedance25JSONRoundTrip(t *testing.T) {
	withT3T5Policy(t, `{"enabled":false,"t3t5_seedance25_enabled":true}`)
	require.True(t, IsT3T5Seedance25Enabled())

	encoded := MarshalJSONString()
	assert.Contains(t, encoded, `"t3t5_seedance25_enabled":true`)

	// 模拟重启/option 重新分发：序列化结果再解析一遍，开关必须还在。
	require.NoError(t, UpdateFromJSONString(encoded))
	assert.True(t, IsT3T5Seedance25Enabled(), "往返后开关不能丢")

	// 关闭 → 序列化（omitempty 会省略）→ 再解析：仍然是关闭。
	require.NoError(t, UpdateFromJSONString(MarshalJSONStringOf(WithT3T5Seedance25Enabled(false))))
	assert.False(t, IsT3T5Seedance25Enabled())
}

// 源模型只认精确的 T3-flash 与 T5：MegaAI 渠道上还有 T1 与 T3 母本等变体，
// 用前缀/包含匹配会把没打算改派的商品一起换掉。
func TestIsT3T5SourceModel(t *testing.T) {
	for _, name := range []string{MegaAIT3FlashModel, MegaAIT5Model, " T3-seedance-2.5-flash "} {
		assert.True(t, IsT3T5SourceModel(name), name)
	}
	for _, name := range []string{
		"",
		"T1-seedance-2.5",
		"T3-seedance-2.5-pro",
		// 母本 2026-12-06 起移出源集合：它没有渠道，改派它等于让下架商品复活。
		MegaAIT3ParentModel,
		T3T5TargetModel,
		"seedance2.5-特惠",
	} {
		assert.False(t, IsT3T5SourceModel(name), name)
	}

	encoded, err := common.Marshal(T3T5SourceModels())
	require.NoError(t, err)
	assert.JSONEq(t, `["T3-seedance-2.5-flash","T5-seedance-2.5"]`, string(encoded))
}
