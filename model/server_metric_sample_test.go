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
	require.Error(t, RecordServerMetricSample("wrong", sample, now))
	bad := 101.0
	invalid := sample
	invalid.CPU = &bad
	require.Error(t, RecordServerMetricSample(token, invalid, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now+60))
	withoutGPU := sample
	withoutGPU.GPU = nil
	require.NoError(t, RecordServerMetricSample(token, withoutGPU, now+120))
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
	require.Error(t, RecordServerMetricSample(token, sample, now))
	require.NoError(t, DB.Model(&ServerInstance{}).Where("id = ?", a.Id).Update("status", ServerInstanceStatusRunning).Error)
	_, err = RotateServerMetricCredential(a.Id)
	require.NoError(t, err)
	require.Error(t, RecordServerMetricSample(token, sample, now))
}
