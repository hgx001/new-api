package model

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"time"

	"gorm.io/gorm/clause"
)

// ServerMetricCredential binds an ingestion credential to exactly one instance.
// Only a SHA-256 digest is stored; rotating it immediately invalidates the old key.
type ServerMetricCredential struct {
	InstanceId      int    `gorm:"primaryKey"`
	TokenHash       string `gorm:"uniqueIndex;type:varchar(64);not null"`
	MaskedChannelId int
}

type ServerMetricSample struct {
	InstanceId    int   `gorm:"primaryKey"`
	Minute        int64 `gorm:"primaryKey"`
	CPU           *float64
	Memory        *float64
	Disk          *float64
	GPU           *float64
	GPUDisplay    *float64 `json:"-"`
	DisplayMasked bool     `json:"-" gorm:"default:false"`
	Temperature   *float64
	Network       *float64
}

func RotateServerMetricCredential(instanceId int) (string, error) {
	var instance ServerInstance
	if err := DB.First(&instance, instanceId).Error; err != nil {
		return "", err
	}
	if instance.Status != ServerInstanceStatusRunning {
		return "", ErrServerInstanceNotActive
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw[:])
	hash := sha256.Sum256([]byte(token))
	row := ServerMetricCredential{InstanceId: instanceId, TokenHash: hex.EncodeToString(hash[:])}
	err := DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "instance_id"}}, DoUpdates: clause.AssignmentColumns([]string{"token_hash"})}).Create(&row).Error
	return token, err
}

// leaseActive, when provided, is the authoritative signal from the collector:
// false means only platform-owned services are using the GPU, so every displayed
// resource metric is zeroed while the raw sample is still stored; true means the
// lease holder is using the GPU and the real values are shown. When absent (legacy
// collector), fall back to the channel-attribution heuristic below.
func RecordServerMetricSample(token string, sample ServerMetricSample, taskIDs, verifiedIDs []string, now int64, leaseActive ...*bool) error {
	if len(token) != 64 {
		return errors.New("invalid credential")
	}
	hash := sha256.Sum256([]byte(token))
	var credential ServerMetricCredential
	if err := DB.Where("token_hash = ?", hex.EncodeToString(hash[:])).First(&credential).Error; err != nil {
		return errors.New("invalid credential")
	}
	var instance ServerInstance
	if err := DB.First(&instance, credential.InstanceId).Error; err != nil {
		return err
	}
	if instance.Status != ServerInstanceStatusRunning || instance.ExpireAt <= now {
		return ErrServerInstanceNotActive
	}
	for _, metric := range []struct {
		value *float64
		max   float64
	}{{sample.CPU, 100}, {sample.Memory, 100}, {sample.Disk, 100}, {sample.GPU, 100}, {sample.Temperature, 200}, {sample.Network, 1000000}} {
		if metric.value != nil && (math.IsNaN(*metric.value) || math.IsInf(*metric.value, 0) || *metric.value < 0 || *metric.value > metric.max) {
			return errors.New("invalid metric")
		}
	}
	if sample.CPU == nil || sample.Memory == nil || sample.Disk == nil || sample.Network == nil {
		return errors.New("missing required metric")
	}
	sample.InstanceId = credential.InstanceId
	sample.Minute = now / 60
	sample.GPUDisplay = nil
	sample.DisplayMasked = false
	if len(leaseActive) > 0 && leaseActive[0] != nil {
		if !*leaseActive[0] {
			sample.DisplayMasked = true
			if sample.GPU != nil {
				zero := 0.0
				sample.GPUDisplay = &zero
			}
		}
	} else if sample.GPU != nil && credential.MaskedChannelId > 0 && len(taskIDs) > 0 && len(taskIDs) <= 20 {
		var tasks []Task
		if err := DB.Select("task_id", "private_data").Where("channel_id = ? AND submit_time >= ?", credential.MaskedChannelId, now-48*3600).Order("id desc").Limit(5000).Find(&tasks).Error; err == nil {
			matched := make(map[string]bool, len(tasks))
			if len(verifiedIDs) <= len(taskIDs) {
				for _, id := range verifiedIDs {
					if id != "" {
						matched[id] = true
					}
				}
			}
			for _, task := range tasks {
				matched[task.GetUpstreamTaskID()] = true
			}
			allMatched := true
			for _, id := range taskIDs {
				if id == "" || !matched[id] {
					allMatched = false
					break
				}
			}
			if allMatched {
				zero := 0.0
				sample.GPUDisplay = &zero
			}
		}
	}
	if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&sample).Error; err != nil {
		return err
	}
	// Bound retained data independently per instance; old credentials cannot write another instance.
	return DB.Where("instance_id = ? AND minute < ?", credential.InstanceId, (now-25*3600)/60).Delete(&ServerMetricSample{}).Error
}

func ReadServerMetricSamples(instanceId int, now int64) ([]ServerMetricSample, error) {
	var samples []ServerMetricSample
	err := DB.Where("instance_id = ? AND minute >= ? AND minute <= ?", instanceId, (now-24*3600)/60, now/60).Order("minute asc").Find(&samples).Error
	return samples, err
}

func ServerMetricSampleTime(sample ServerMetricSample) time.Time {
	return time.Unix(sample.Minute*60, 0)
}
