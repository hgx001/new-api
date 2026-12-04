package seedanceroute_setting

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 「seedance-2.5-kivo → seedance-2-5」开关的设置层测试（2026-12-04）。
//
// 本文件锁四件事：
//  1. 旧 option JSON 没有这个字段时默认关闭（升级当天流量逐字节不变）；
//  2. With 只改本字段：不许连带改 t3t5、豆包闸门等其它开关；
//  3. JSON 往返（落库 → 重启 → 再解析）开关不丢；
//  4. 源模型只认精确的 seedance-2.5-kivo，不误伤同渠道的 seedance2.5-特惠。

// withKivoPolicy 把策略临时替换成 payload，用例结束恢复原样。
//
// 全局策略是 process-wide 的，每个用例都必须显式恢复，否则会污染同包其它用例。
func withKivoPolicy(t *testing.T, payload string) {
	t.Helper()
	previous := MarshalJSONString()
	require.NoError(t, UpdateFromJSONString(payload))
	t.Cleanup(func() {
		_ = UpdateFromJSONString(previous)
	})
}

func TestKivoSeedance25DefaultsOff(t *testing.T) {
	withKivoPolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"]}`)

	assert.False(t, IsKivoSeedance25Enabled(),
		"没配这个字段时必须默认关闭，升级当天流量逐字节不变")
}

// With 只改本字段：kivo 是另一个商品（有赞 Wan3 渠道 17），
// 打开/关闭它都不许动 T3/T5 开关或豆包链路闸门。
func TestWithKivoSeedance25EnabledOnlyTouchesOwnField(t *testing.T) {
	withKivoPolicy(t, `{"enabled":true,"source_models":["seedance2.5-特惠"],`+
		`"target_model":"seedance-2-5","t3t5_seedance25_enabled":true,`+
		`"doubao_link_max_tasks":3}`)

	enabled := WithKivoSeedance25Enabled(true)
	assert.True(t, enabled.Seedance25KivoEnabled)
	assert.True(t, enabled.T3T5Seedance25Enabled,
		"打开 kivo 开关不能顺手关掉 T3/T5 开关（不同商品不互斥）")
	assert.Equal(t, 3, enabled.DoubaoLinkMaxTasks, "不许改动豆包接单额度")
	assert.Equal(t, []string{"seedance2.5-特惠"}, enabled.SourceModels)
	assert.NotZero(t, enabled.UpdatedAt)

	disabled := WithKivoSeedance25Enabled(false)
	assert.False(t, disabled.Seedance25KivoEnabled)
	assert.True(t, disabled.T3T5Seedance25Enabled)
}

// 反向：t3t5 的 With 也不能顺手改到 kivo。
func TestWithT3T5Seedance25DoesNotTouchKivo(t *testing.T) {
	withKivoPolicy(t, `{"seedance25_kivo_enabled":true}`)

	policy := WithT3T5Seedance25Enabled(true)

	assert.True(t, policy.T3T5Seedance25Enabled)
	assert.True(t, policy.Seedance25KivoEnabled, "两个开关互不影响")
}

// JSON 往返：写进 option 的字段必须能原样读回来（落库 → 重启 → 再解析）。
func TestKivoSeedance25JSONRoundTrip(t *testing.T) {
	withKivoPolicy(t, `{"enabled":false,"seedance25_kivo_enabled":true}`)
	require.True(t, IsKivoSeedance25Enabled())

	encoded := MarshalJSONString()
	assert.Contains(t, encoded, `"seedance25_kivo_enabled":true`)

	require.NoError(t, UpdateFromJSONString(encoded))
	assert.True(t, IsKivoSeedance25Enabled(), "往返后开关不能丢")

	// 关闭 → 序列化（omitempty 会省略）→ 再解析：仍然是关闭。
	require.NoError(t, UpdateFromJSONString(MarshalJSONStringOf(WithKivoSeedance25Enabled(false))))
	assert.False(t, IsKivoSeedance25Enabled())
}

// 源模型只认精确的 seedance-2.5-kivo：同一渠道（有赞 ch17）上还挂着
// seedance2.5-特惠（促销族母本），用前缀/包含匹配会把促销族流量一起换走。
func TestIsKivoSeedance25SourceModel(t *testing.T) {
	for _, name := range []string{KivoSeedance25Model, " seedance-2.5-kivo "} {
		assert.True(t, IsKivoSeedance25SourceModel(name), name)
	}
	for _, name := range []string{
		"",
		"seedance-2.5",
		"seedance-2.5-kivo-pro",
		"seedance2.5-特惠",
		T3T5TargetModel,
	} {
		assert.False(t, IsKivoSeedance25SourceModel(name), name)
	}

	assert.Equal(t, []string{"seedance-2.5-kivo"}, KivoSeedance25SourceModels())
	// 目标与 T3/T5 是同一条货源：刻意共用同一个常量，不让两份字面量各写一遍。
	assert.Equal(t, T3T5TargetModel, KivoSeedance25TargetModel)
}
