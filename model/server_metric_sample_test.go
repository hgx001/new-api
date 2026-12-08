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
	sample := ServerMetricSample{InstanceId: b.Id, CPU: &value, Memory: &value, Disk: &value, Network: &value}
	require.Error(t, RecordServerMetricSample("wrong", sample, now))
	bad := 101.0
	invalid := sample
	invalid.CPU = &bad
	require.Error(t, RecordServerMetricSample(token, invalid, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now))
	require.NoError(t, RecordServerMetricSample(token, sample, now+60))
	samples, err := ReadServerMetricSamples(a.Id, now+60)
	require.NoError(t, err)
	assert.Len(t, samples, 2)
	got, err := ReadServerMetrics(&a, now)
	require.NoError(t, err)
	require.True(t, got.Available)
	require.Len(t, got.CPU, 1)
	assert.Equal(t, value, got.CPU[0].Value)
	other, err := ReadServerMetrics(&b, now)
	require.NoError(t, err)
	assert.False(t, other.Available)
	assert.Empty(t, other.CPU)
	stale, err := ReadServerMetrics(&a, now+240)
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
