package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 渠道 group 里出现 abilities 尚未覆盖的分组时，缓存聚合不能 panic：
// SyncChannelCache 的后台协程没有 recover，panic = 整个进程 crash
// （2026-12-02 手工加 ocgo 分组时实测 exit code 2、容器重启两次）。
func TestBuildGroup2Model2ChannelsToleratesGroupWithoutAbility(t *testing.T) {
	channels := []*Channel{
		{Id: 35, Status: common.ChannelStatusEnabled, Group: "default,ocgo", Models: "deepseek-v4.1-flash-1017"},
	}
	abilities := []*Ability{
		{Group: "default", Model: "deepseek-v4.1-flash-1017", ChannelId: 35},
	}

	result := buildGroup2Model2Channels(channels, abilities)

	require.Equal(t, []int{35}, result["default"]["deepseek-v4.1-flash-1017"])
	assert.Equal(t, []int{35}, result["ocgo"]["deepseek-v4.1-flash-1017"],
		"abilities 未覆盖的分组也要能从渠道配置建出路由")
}

// 库里出现 " default, ocgo " 这类带空格的写法时，分组名必须被 trim，
// 否则会生成 " default" / "ocgo " 幽灵分组，表现为分组存在但永远选不到渠道。
func TestBuildGroup2Model2ChannelsTrimsGroupAndModelWhitespace(t *testing.T) {
	channels := []*Channel{
		{Id: 35, Status: common.ChannelStatusEnabled, Group: " default, ocgo ", Models: " deepseek-v4.1-flash-1017 , mimo-v2.6-flash "},
	}

	result := buildGroup2Model2Channels(channels, nil)

	require.Equal(t, []int{35}, result["default"]["deepseek-v4.1-flash-1017"])
	require.Equal(t, []int{35}, result["ocgo"]["deepseek-v4.1-flash-1017"])
	require.Equal(t, []int{35}, result["default"]["mimo-v2.6-flash"])
	assert.NotContains(t, result, " default")
	assert.NotContains(t, result, "ocgo ")
}

// 停用的渠道不进路由表，但仍然保留 abilities 里出现过的分组（供能力列表使用）。
func TestBuildGroup2Model2ChannelsSkipsDisabledChannel(t *testing.T) {
	channels := []*Channel{
		{Id: 35, Status: common.ChannelStatusManuallyDisabled, Group: "default", Models: "deepseek-v4.1-flash-1017"},
	}
	abilities := []*Ability{
		{Group: "default", Model: "deepseek-v4.1-flash-1017", ChannelId: 35},
	}

	result := buildGroup2Model2Channels(channels, abilities)

	require.Contains(t, result, "default", "abilities 里出现的分组仍要保留 key")
	assert.Empty(t, result["default"], "停用渠道不得进入候选集")
}
