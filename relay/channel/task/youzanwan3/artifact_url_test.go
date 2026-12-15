package youzanwan3

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// DirectArtifactURL 是取片代理在 /content 坏掉时的唯一逃生口（2026-12-15 生产：
// 有赞 /content 对自己的产物回 502 artifact_request_rejected，而 video_url 直链
// 能正常取）。这里锁定三种来源字段与三种必须拒绝的形态。
func TestDirectArtifactURL(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "video_url 优先于 url",
			body: `{"status":"completed","url":"https://cdn.example/a.mp4","video_url":"https://cdn.example/b.mp4"}`,
			want: "https://cdn.example/b.mp4",
		},
		{
			name: "metadata.url",
			body: `{"status":"completed","metadata":{"url":"https://oss.example/v.mp4?Expires=1&Signature=x"}}`,
			want: "https://oss.example/v.mp4?Expires=1&Signature=x",
		},
		{
			name: "顶层 url",
			body: `{"status":"completed","url":"https://cdn.example/c.mp4"}`,
			want: "https://cdn.example/c.mp4",
		},
		{
			name: "归档签名地址不返回（10 分钟过期，必须走 happywan 回查）",
			body: `{"status":"completed","url":"https://api.youzan666.vip/v1/videos/t/content?archive_exp=1&archive_sig=x"}`,
			want: "",
		},
		{
			name: "相对路径不返回（无法作为直链回源）",
			body: `{"status":"completed","url":"/outputs/videos/a.mp4"}`,
			want: "",
		},
		{
			name: "非 http(s) 不返回",
			body: `{"status":"completed","url":"ftp://cdn.example/a.mp4"}`,
			want: "",
		},
		{
			name: "没有地址",
			body: `{"status":"completed","progress":100}`,
			want: "",
		},
		{
			name: "非法 JSON",
			body: `not-json`,
			want: "",
		},
		{
			name: "空 body",
			body: ``,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, DirectArtifactURL([]byte(tc.body)))
		})
	}
}

// 生产 5090 的真实回包形状（截断版）：completed 带 video_url + resolution/ratio 为 null。
// 取片必须能从这里拿到 chenszm 直链 —— 2026-12-15 那单就是靠它救回来的。
func TestDirectArtifactURLFromProductionShape(t *testing.T) {
	body := []byte(`{"completed_at":1797302112,"created_at":1797301516,
		"id":"task_GFK4","model":"seedance-2.5-kivo","object":"video","progress":100,
		"ratio":null,"resolution":null,"seconds":"30","status":"completed",
		"video_url":"https://ai-video.chenszm.cn/task-artifacts/v1/resale-video-outputs/abc/out.mp4"}`)
	require.Equal(t,
		"https://ai-video.chenszm.cn/task-artifacts/v1/resale-video-outputs/abc/out.mp4",
		DirectArtifactURL(body))
}
