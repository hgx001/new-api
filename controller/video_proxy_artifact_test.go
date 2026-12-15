package controller

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// artifactURLForProxy 决定取片代理走「回包直链」还是「上游 /content」。
//
// 2026-12-15 生产实障（任务 5090）：有赞 /content 对自己的产物回 502
// artifact_request_rejected，而回包 video_url 直链能正常取 → 任务 SUCCESS、钱已扣、
// 客户 150 次取片全 502，20 分钟后下游判失败。这条判据是那次事故的出口。
func TestArtifactURLForProxy(t *testing.T) {
	const baseURL = "https://api.youzan666.vip"

	cases := []struct {
		name string
		data string
		want string
	}{
		{
			name: "第三方 CDN 直链 → 直接用（不带渠道密钥）",
			data: `{"status":"completed","video_url":"https://ai-video.chenszm.cn/task-artifacts/v1/out.mp4"}`,
			want: "https://ai-video.chenszm.cn/task-artifacts/v1/out.mp4",
		},
		{
			name: "与渠道同 host 的地址 → 不直接用（那种需要渠道密钥，直连必 401）",
			data: `{"status":"completed","video_url":"https://api.youzan666.vip/outputs/a.mp4"}`,
			want: "",
		},
		{
			name: "无地址 → 回落到 /content 路径",
			data: `{"status":"completed","progress":100}`,
			want: "",
		},
		{
			name: "空 data",
			data: ``,
			want: "",
		},
		{
			name: "归档签名地址 → 交给 happywan 分支现查，不当稳定直链",
			data: `{"status":"completed","url":"https://cdn.example/a.mp4?archive_exp=1&archive_sig=x"}`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, artifactURLForProxy([]byte(tc.data), baseURL))
		})
	}
}
