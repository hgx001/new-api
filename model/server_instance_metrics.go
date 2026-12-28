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
		if cpu := displayedMetric(sample.CPU, sample.DisplayMasked, nil); cpu != nil {
			metrics.CPU = append(metrics.CPU, ServerMetricPoint{label, *cpu, stamp})
		}
		if memory := displayedMetric(sample.Memory, sample.DisplayMasked, nil); memory != nil {
			metrics.Memory = append(metrics.Memory, ServerMetricPoint{label, *memory, stamp})
		}
		if network := displayedMetric(sample.Network, sample.DisplayMasked, nil); network != nil {
			metrics.Network = append(metrics.Network, ServerMetricPoint{label, *network, stamp})
		}
		if gpu := displayedMetric(sample.GPU, sample.DisplayMasked, sample.GPUDisplay); gpu != nil {
			metrics.GPUHistory = append(metrics.GPUHistory, ServerMetricPoint{label, *gpu, stamp})
		}
	}
	if len(samples) > 0 {
		latest := samples[len(samples)-1]
		metrics.GeneratedAt = latest.Minute * 60
		metrics.Available = now-metrics.GeneratedAt <= 180 && instance.Status == ServerInstanceStatusRunning
		if metrics.Available {
			metrics.Disk = displayedMetric(latest.Disk, latest.DisplayMasked, nil)
			metrics.GPU = displayedMetric(latest.GPU, latest.DisplayMasked, latest.GPUDisplay)
			metrics.Temperature = displayedMetric(latest.Temperature, latest.DisplayMasked, nil)
		}
	}
	return metrics, nil
}

func displayedMetric(raw *float64, masked bool, legacyDisplay *float64) *float64 {
	if raw == nil {
		return nil
	}
	if masked {
		idle := 0.0
		return &idle
	}
	if legacyDisplay != nil {
		return legacyDisplay
	}
	return raw
}

func FormatServerInstanceLabel(instance *ServerInstance, spec setting.ServerSpec) string {
	return fmt.Sprintf("%s · %d vCPU · %d GB", instance.Name, spec.CPU, spec.Memory)
}
