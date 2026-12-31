package middleware

import (
	"testing"

	"github.com/QuantumNous/new-api/setting/seedanceroute_setting"
	"github.com/stretchr/testify/assert"
)

// 参考音频只有 MegaAI m1 支持：seedance-2.0fast 带音频时强制改走 m1，
// 计费/展示原点仍锁 seedance-2.0fast；无音频请求保持豆包主链路。
func TestSeedance20FastDoubaoRouteAudioForcesM1(t *testing.T) {
	setSeedance20FastDoubao(t, nil)

	audioCases := []struct {
		name string
		body string
	}{
		{"media reference_audio", `{"model":"seedance-2.0fast","prompt":"a cat","media":[{"type":"reference_audio","url":"https://cdn.example.com/a.mp3"}]}`},
		{"media audio type", `{"model":"seedance-2.0fast","prompt":"a cat","media":[{"type":"audio","url":"https://cdn.example.com/a.mp3"}]}`},
		{"metadata media", `{"model":"seedance-2.0fast","prompt":"a cat","metadata":{"media":[{"type":"reference_audio","url":"https://cdn.example.com/a.mp3"}]}}`},
		{"top-level audios", `{"model":"seedance-2.0fast","prompt":"a cat","audios":["https://cdn.example.com/a.mp3"]}`},
		{"top-level referenceAudios", `{"model":"seedance-2.0fast","prompt":"a cat","referenceAudios":["https://cdn.example.com/a.mp3"]}`},
	}
	for _, tc := range audioCases {
		t.Run(tc.name, func(t *testing.T) {
			rec := runRouteWithMiddlewares(t, tc.body, Seedance20DoubaoRoute())
			assert.Equal(t, seedanceroute_setting.Seedance20FastM1FallbackModel, decodeBody(t, rec.body)["model"],
				"带参考音频必须走 m1")
			assert.Equal(t, seedanceroute_setting.Seedance20FastDoubaoModel, rec.originModel,
				"计费原点仍为 seedance-2.0fast")
		})
	}

	for _, tc := range []struct{ body, wantModel string }{
		{`{"model":"seedance-2.0fast","prompt":"a cat","media":[{"type":"reference_image","url":"https://cdn.example.com/a.png"}]}`, "seedance-2.0fast"},
		{`{"model":"seedance-2.0fast","prompt":"a cat","media":[{"type":"reference_video","url":"https://cdn.example.com/a.mp4"}]}`, "seedance-2.0fast"},
		{`{"model":"seedance-2.0-fast-m1","prompt":"a cat","audios":["https://cdn.example.com/a.mp3"]}`, "seedance-2.0-fast-m1"},
	} {
		rec := runRouteWithMiddlewares(t, tc.body, Seedance20DoubaoRoute())
		assert.Equal(t, tc.wantModel, decodeBody(t, rec.body)["model"], "不应误改道: %s", tc.body)
	}
}
