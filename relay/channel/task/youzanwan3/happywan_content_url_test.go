package youzanwan3

import (
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happywan / happywan-prime 的 completed 回包带的是 archive_sig 签名直链
// （约 10 分钟过期，且裸 /content 带密钥实测 401）。ParseTaskResult 必须把
// 地址丢掉，交给轮询层落成站内代理地址 —— 否则客户拿到的是上游域名，
// 十分钟后再取片必然失败，任务却一直显示 SUCCESS。
func TestParseTaskResultDropsHappyWanSignedURL(t *testing.T) {
	body := []byte(`{
		"id": "task_up001", "model": "happywan", "status": "completed", "progress": 100,
		"url": "https://api.youzan666.vip/v1/videos/task_up001/content?archive_exp=1796977334&archive_sig=abc",
		"video_url": "https://api.youzan666.vip/v1/videos/task_up001/content?archive_exp=1796977334&archive_sig=abc"
	}`)

	a := &TaskAdaptor{baseURL: "https://api.youzan666.vip"}
	result, err := a.ParseTaskResult(body)
	require.NoError(t, err)
	assert.Equal(t, model.TaskStatusSuccess, result.Status)
	assert.Empty(t, result.Url, "happywan 的签名直链不能落库，必须留空走站内代理")
}

// 即使上游没在回包里带 model（只给签名地址），也要按 archive_sig 认出来，
// 不能因为缺 model 字段就把会过期的上游地址透传给客户。
func TestParseTaskResultDropsSignedArchiveURLWithoutModel(t *testing.T) {
	body := []byte(`{
		"id": "task_up002", "status": "completed", "progress": 100,
		"url": "https://api.youzan666.vip/v1/videos/task_up002/content?archive_exp=1&archive_sig=xyz"
	}`)

	a := &TaskAdaptor{baseURL: "https://api.youzan666.vip"}
	result, err := a.ParseTaskResult(body)
	require.NoError(t, err)
	assert.Empty(t, result.Url)
}

// 其它模型的完成地址照旧透传（hk-wan3 等裸地址 + Bearer 还能 302 到 CDN，
// 不能跟着 happywan 一起改，否则会多绕一跳本机 3Mbps 出口）。
func TestParseTaskResultKeepsURLForOtherModels(t *testing.T) {
	body := []byte(`{
		"id": "task_up003", "model": "hk-wan3", "status": "completed", "progress": 100,
		"url": "/outputs/videos/task_up003.mp4"
	}`)

	a := &TaskAdaptor{baseURL: "https://api.youzan666.vip"}
	result, err := a.ParseTaskResult(body)
	require.NoError(t, err)
	assert.Equal(t, "https://api.youzan666.vip/outputs/videos/task_up003.mp4", result.Url)
}
