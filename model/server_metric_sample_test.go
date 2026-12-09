package model

import (
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestServerMetricsAreBoundToInstanceAndExpire(t *testing.T) {
	truncateTables(t)
	const now int64 = 1700000000
	a := ServerInstance{Name: "metric-a", Status: ServerInstanceStatusRunning, ExpireAt: now + 3600}
	b := ServerInstance{Name: "metric-b", Status: ServerInstanceStatusRunning, ExpireAt: now + 3600}
	require.NoError(t, DB.Create(&a).Error)
	require.NoError(t, DB.Create(&b).Error)
	token, err := RotateServerMetricCredential(a.Id)
	require.NoError(t, err)
	value := 42.0
	zero := 0.0
	sample := ServerMetricSample{InstanceId: b.Id, CPU: &value, Memory: &value, Disk: &value, Network: &value, GPU: &zero}
	require.Error(t, RecordServerMetricSample("wrong", sample, nil, nil, now))
	bad := 101.0
	invalid := sample
	invalid.CPU = &bad
	require.Error(t, RecordServerMetricSample(token, invalid, nil, nil, now))
	require.NoError(t, RecordServerMetricSample(token, sample, nil, nil, now))
	require.NoError(t, RecordServerMetricSample(token, sample, nil, nil, now))
	require.NoError(t, RecordServerMetricSample(token, sample, nil, nil, now+60))
	withoutGPU := sample
	withoutGPU.GPU = nil
	require.NoError(t, RecordServerMetricSample(token, withoutGPU, nil, nil, now+120))
	samples, err := ReadServerMetricSamples(a.Id, now+60)
	require.NoError(t, err)
	assert.Len(t, samples, 2)
	got, err := ReadServerMetrics(&a, now)
	require.NoError(t, err)
	require.True(t, got.Available)
	require.Len(t, got.CPU, 1)
	assert.Equal(t, value, got.CPU[0].Value)
	require.Len(t, got.GPUHistory, 1)
	assert.Equal(t, 0.0, got.GPUHistory[0].Value)
	assert.Equal(t, now/60*60, got.GPUHistory[0].Timestamp)
	history, err := ReadServerMetrics(&a, now+120)
	require.NoError(t, err)
	assert.Len(t, history.GPUHistory, 2, "缺失 GPU 采样不能当成 0")
	other, err := ReadServerMetrics(&b, now)
	require.NoError(t, err)
	assert.False(t, other.Available)
	assert.Empty(t, other.CPU)
	assert.Empty(t, other.GPUHistory)
	stale, err := ReadServerMetrics(&a, now+360)
	require.NoError(t, err)
	assert.False(t, stale.Available)
	assert.Nil(t, stale.Disk)
	require.NoError(t, DB.Model(&ServerInstance{}).Where("id = ?", a.Id).Update("status", ServerInstanceStatusReleased).Error)
	require.Error(t, RecordServerMetricSample(token, sample, nil, nil, now))
	require.NoError(t, DB.Model(&ServerInstance{}).Where("id = ?", a.Id).Update("status", ServerInstanceStatusRunning).Error)
	_, err = RotateServerMetricCredential(a.Id)
	require.NoError(t, err)
	require.Error(t, RecordServerMetricSample(token, sample, nil, nil, now))
}

func TestServerMetricsMaskOnlyConfirmedChannelTasks(t *testing.T) {
	truncateTables(t)
	const now int64 = 1700000000
	instance := ServerInstance{Name: "mask-test", Status: ServerInstanceStatusRunning, ExpireAt: now + 3600}
	require.NoError(t, DB.Create(&instance).Error)
	token, err := RotateServerMetricCredential(instance.Id)
	require.NoError(t, err)
	require.NoError(t, DB.Model(&ServerMetricCredential{}).Where("instance_id = ?", instance.Id).Update("masked_channel_id", 28).Error)
	task := Task{TaskID: "local-id", ChannelId: 28, SubmitTime: now, PrivateData: TaskPrivateData{UpstreamTaskID: "gateway-id"}}
	require.NoError(t, DB.Create(&task).Error)
	value := 80.0
	sample := ServerMetricSample{CPU: &value, Memory: &value, Disk: &value, Network: &value, GPU: &value}
	for i, tc := range []struct {
		ids      []string
		verified []string
		want     float64
	}{
		{[]string{"gateway-id"}, nil, 0},
		{[]string{"gateway-id", "unknown"}, nil, 80},
		{nil, nil, 80},
		{[]string{"image-id"}, []string{"image-id"}, 0},
		{[]string{"image-id", "other"}, []string{"image-id"}, 80},
		{[]string{"image-id", "gateway-id"}, []string{"image-id"}, 0},
	} {
		at := now + int64(i)*60
		require.NoError(t, RecordServerMetricSample(token, sample, tc.ids, tc.verified, at))
		rows, err := ReadServerMetricSamples(instance.Id, at)
		require.NoError(t, err)
		require.NotNil(t, rows[len(rows)-1].GPU)
		assert.Equal(t, 80.0, *rows[len(rows)-1].GPU, "原始 GPU 采样必须保留")
		metrics, err := ReadServerMetrics(&instance, at)
		require.NoError(t, err)
		require.NotNil(t, metrics.GPU)
		assert.Equal(t, tc.want, *metrics.GPU)
		assert.Equal(t, tc.want, metrics.GPUHistory[len(metrics.GPUHistory)-1].Value)
	}
	require.NoError(t, DB.Model(&ServerMetricCredential{}).Where("instance_id = ?", instance.Id).Update("masked_channel_id", 0).Error)
	require.NoError(t, RecordServerMetricSample(token, sample, []string{"gateway-id"}, nil, now+360))
	metrics, err := ReadServerMetrics(&instance, now+360)
	require.NoError(t, err)
	assert.Equal(t, 80.0, *metrics.GPU, "未为该实例配置隐藏时必须显示真实值")
}
