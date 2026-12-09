package model

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
)

type ServerMetricPoint struct {
	Label     string  `json:"label"`
	Value     float64 `json:"value"`
	Timestamp int64   `json:"timestamp"`
}
type ServerMetrics struct {
	CPU           []ServerMetricPoint `json:"cpu"`
	Memory        []ServerMetricPoint `json:"memory"`
	Network       []ServerMetricPoint `json:"network"`
	GPUHistory    []ServerMetricPoint `json:"gpu_history"`
	Disk          *float64            `json:"disk"`
	GPU           *float64            `json:"gpu"`
	Temperature   *float64            `json:"temperature"`
	HasGPU        bool                `json:"has_gpu"`
	BandwidthMbps int                 `json:"bandwidth_mbps"`
	Range         string              `json:"range"`
	GeneratedAt   int64               `json:"generated_at"`
	Status        string              `json:"status"`
	Available     bool                `json:"available"`
}

func ReadServerMetrics(instance *ServerInstance, now int64) (ServerMetrics, error) {
	var spec setting.ServerSpec
	if instance.Spec != "" {
		_ = common.UnmarshalJsonStr(instance.Spec, &spec)
	}
	metrics := ServerMetrics{CPU: []ServerMetricPoint{}, Memory: []ServerMetricPoint{}, Network: []ServerMetricPoint{}, GPUHistory: []ServerMetricPoint{}, HasGPU: spec.GPU != nil, BandwidthMbps: instance.Mbps, Range: "24h", Status: instance.Status}
	samples, err := ReadServerMetricSamples(instance.Id, now)
	if err != nil {
		return metrics, err
	}
	for _, sample := range samples {
		stamp := sample.Minute * 60
		label := ServerMetricSampleTime(sample).Format("15:04")
		if sample.CPU != nil {
			metrics.CPU = append(metrics.CPU, ServerMetricPoint{label, *sample.CPU, stamp})
		}
		if sample.Memory != nil {
			metrics.Memory = append(metrics.Memory, ServerMetricPoint{label, *sample.Memory, stamp})
		}
		if sample.Network != nil {
			metrics.Network = append(metrics.Network, ServerMetricPoint{label, *sample.Network, stamp})
		}
		gpu := sample.GPU
		if sample.GPUDisplay != nil {
			gpu = sample.GPUDisplay
		}
		if gpu != nil {
			metrics.GPUHistory = append(metrics.GPUHistory, ServerMetricPoint{label, *gpu, stamp})
		}
	}
	if len(samples) > 0 {
		latest := samples[len(samples)-1]
		metrics.GeneratedAt = latest.Minute * 60
		metrics.Available = now-metrics.GeneratedAt <= 180 && instance.Status == ServerInstanceStatusRunning
		if metrics.Available {
			metrics.Disk = latest.Disk
			metrics.GPU = latest.GPU
			if latest.GPUDisplay != nil {
				metrics.GPU = latest.GPUDisplay
			}
			metrics.Temperature = latest.Temperature
		}
	}
	return metrics, nil
}

func FormatServerInstanceLabel(instance *ServerInstance, spec setting.ServerSpec) string {
	return fmt.Sprintf("%s · %d vCPU · %d GB", instance.Name, spec.CPU, spec.Memory)
}
