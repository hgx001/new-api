package service

import (
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildCanvasCatalog(t *testing.T) {
	available := map[string]CanvasCatalogAvailability{
		"gpt-image-2.6-flare": {
			Endpoints: []constant.EndpointType{constant.EndpointTypeImageGeneration, constant.EndpointTypeOpenAI},
		},
		"Seedream 4.5": {
			Endpoints: []constant.EndpointType{constant.EndpointTypeOpenAIVideo},
		},
		"minimax_h3_omni": {
			Endpoints: []constant.EndpointType{constant.EndpointTypeOpenAIVideo},
		},
	}
	entries := []operation_setting.CanvasModelEntry{
		// 只写名字：能力由端点/名字推导。
		{Model: "Seedream 4.5"},
		// 管理员手工改过的能力要保留，不被推导结果覆盖。
		{Model: "minimax_h3_omni", Capability: "image"},
		// 空名字/重复项被丢弃，顺序按管理员给的第一份。
		{Model: "  "},
		{Model: "Seedream 4.5", Capability: "video"},
		{Model: "gpt-image-2.6-flare"},
		// 模型广场里已经下架的模型不进清单。
		{Model: "retired-model"},
	}

	catalog := BuildCanvasCatalog(entries, available)

	require.Len(t, catalog, 3)
	assert.Equal(t, CanvasCatalogModel{Model: "Seedream 4.5", Capability: "image"}, catalog[0])
	assert.Equal(t, CanvasCatalogModel{Model: "minimax_h3_omni", Capability: "image"}, catalog[1])
	assert.Equal(t, CanvasCatalogModel{Model: "gpt-image-2.6-flare", Capability: "image"}, catalog[2])
}

func TestBuildCanvasCatalogEmptySelection(t *testing.T) {
	assert.Empty(t, BuildCanvasCatalog(nil, map[string]CanvasCatalogAvailability{}))
}
