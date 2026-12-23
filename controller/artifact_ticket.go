package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	taskwan3 "github.com/QuantumNous/new-api/relay/channel/task/wan3"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

// artifactTicketTTLSeconds 是回给下游的签名有效期提示。
//
// 有赞签名约 10 分钟有效，这里取更保守的 5 分钟：下游据此决定何时换票，
// 估短只会多换一次票，估长才会中途 403。
const artifactTicketTTLSeconds = 300

// errArtifactNotTicketable 表示这条任务只能走 /content 代理（需要渠道密钥）。
//
// 票据接口的边界：**只发自签名地址**。任何需要「带渠道密钥才能取」的地址
// 都不能下发给下游 —— 那等于把渠道密钥交给第三方。这类任务回 409，下游
// 自动回退现有代理路径。
var errArtifactNotTicketable = errors.New("artifact requires channel credentials")

// errArtifactPending 表示上游任务已 completed，但产物还在 transferring（还没签名直链）。
//
// 与「需要渠道密钥」必须分开：这类任务是**可等待的**，下游应按 retry_after 再换票；
// 归成 proxy_only 会让下游立刻落到慢代理，正好把要解决的尾部又请回来。
var errArtifactPending = errors.New("artifact is still transferring")

// GetArtifactTicket 给内部下游（ArcReel）签发一条短期成片直链。
//
// 背景：/v1/videos/{id}/content 是回源流式代理，字节要经过本机出口（3Mbps），
// 10MB 成片实测 20~40 分钟。这里只返回地址，字节由下游直连上游 CDN，
// 不再占用本机带宽，也不再受本机 502 窗口影响。
//
// 语义（与 docs/proposals/video-artifact-delivery.md 对齐）：
//
//	200 {"url": "...", "expires_at": ..., "delivery_status": "ready"}
//	409 code=artifact_generating | artifact_transferring | artifact_proxy_only
//	410 code=artifact_failed
//	404 任务不存在
func GetArtifactTicket(c *gin.Context) {
	taskID := strings.TrimSpace(c.Param("task_id"))
	if taskID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": "invalid_request", "message": "task_id is required"})
		return
	}

	task, exists, err := model.GetByTaskIdGlobal(taskID)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to query task %s: %s", taskID, err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"code": "server_error", "message": "Failed to query task"})
		return
	}
	if !exists || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": "task_not_found", "message": "Task not found"})
		return
	}

	switch task.Status {
	case model.TaskStatusSuccess:
		// 继续解析地址
	case model.TaskStatusFailure:
		c.JSON(http.StatusGone, gin.H{"code": "artifact_failed", "message": "Task failed upstream"})
		return
	default:
		// 生成中：下游应按 retry_after 退避，不要盲重试。
		c.JSON(http.StatusConflict, gin.H{
			"code":        "artifact_generating",
			"retry_after": 15,
			"message":     fmt.Sprintf("Task is not completed yet, current status: %s", task.Status),
		})
		return
	}

	channel, err := model.CacheGetChannel(task.ChannelId)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to get channel for task %s: %s", taskID, err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"code": "server_error", "message": "Failed to retrieve channel"})
		return
	}

	artifactURL, err := resolveTicketArtifactURL(c.Request.Context(), task, channel)
	if errors.Is(err, errArtifactPending) {
		// 上游已完成、产物还在搬：可重试，别让下游立刻落入慢代理。
		c.JSON(http.StatusConflict, gin.H{
			"code":        "artifact_transferring",
			"retry_after": 15,
			"message":     "artifact is still transferring upstream",
		})
		return
	}
	if errors.Is(err, errArtifactNotTicketable) {
		c.JSON(http.StatusConflict, gin.H{
			"code":        "artifact_proxy_only",
			"retry_after": 5,
			"message":     "artifact requires channel credentials, use /content proxy",
		})
		return
	}
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Failed to resolve artifact for task %s: %s", taskID, err.Error()))
		c.JSON(http.StatusBadGateway, gin.H{"code": "artifact_unavailable", "message": "Failed to resolve artifact URL"})
		return
	}

	artifactURL = strings.TrimSpace(artifactURL)
	if artifactURL == "" || strings.HasPrefix(artifactURL, "data:") {
		c.JSON(http.StatusConflict, gin.H{"code": "artifact_proxy_only", "retry_after": 5, "message": "artifact is not a public URL"})
		return
	}

	// 与代理路径同一套 SSRF 闸门：票据地址同样可能指向内网。
	fetchSetting := system_setting.GetFetchSetting()
	if err := common.ValidateURLWithFetchSetting(artifactURL, fetchSetting.EnableSSRFProtection, fetchSetting.AllowPrivateIp, fetchSetting.DomainFilterMode, fetchSetting.IpFilterMode, fetchSetting.DomainList, fetchSetting.IpList, fetchSetting.AllowedPorts, fetchSetting.ApplyIPFilterForDomain); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("Artifact URL blocked for task %s: %v", taskID, err))
		c.JSON(http.StatusForbidden, gin.H{"code": "artifact_blocked", "message": fmt.Sprintf("request blocked: %v", err)})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"url":             artifactURL,
		"expires_at":      time.Now().Unix() + artifactTicketTTLSeconds,
		"delivery_status": "ready",
	})
}

// resolveTicketArtifactURL 解析「可下发给下游的自签名地址」。
//
// 与 VideoProxy 的 switch 是**有意的子集**：这里只覆盖能产生自签名 / 公网直链
// 的渠道；需要渠道密钥的一律返回 errArtifactNotTicketable，让下游回退代理。
// 改动 VideoProxy 的渠道分支时，这里要同步评估（反之亦然）。
func resolveTicketArtifactURL(ctx context.Context, task *model.Task, channel *model.Channel) (string, error) {
	baseURL := channel.GetBaseURL()
	if baseURL == "" {
		baseURL = "https://api.openai.com"
	}
	proxy := channel.GetSetting().Proxy

	switch channel.Type {
	case constant.ChannelTypeYouzanWan3:
		// happywan / hk-wan3 等：现签 archive_exp/archive_sig 直链；
		// 上游还在 transferring（拿不到签名）→ 可等待（409 artifact_transferring）；
		// needsAuth=true 说明确实只能带渠道密钥回源 → 不可下发。
		resolved, needsAuth, rerr := resolveYouzanVideoURL(ctx, baseURL, channel.Key, proxy, task)
		if errors.Is(rerr, errYouzanArtifactNotReady) {
			return "", errArtifactPending
		}
		if needsAuth {
			return "", errArtifactNotTicketable
		}
		return resolved, nil

	case constant.ChannelTypeGemini:
		// Gemini 文件地址必须带 x-goog-api-key 才取得到（代理分支正是这么做的）。
		// 下发给下游要么等于交密钥、要么必然 403 —— 一律回退代理。
		return "", errArtifactNotTicketable

	case constant.ChannelTypeWan3, constant.ChannelTypeXinbi, constant.ChannelTypeYuanmeng:
		// 官网直链（OSS / 3 天 token）自带签名；COS 产物需现签。
		return resolveStoredOrCOSURL(ctx, task.GetResultURL())

	case constant.ChannelTypeOpenAI, constant.ChannelTypeSora, constant.ChannelTypeYoukou,
		constant.ChannelTypeMegaAI, constant.ChannelTypeMiliAPI:
		if artifact := artifactURLForProxy(task.Data, baseURL); artifact != "" {
			return artifact, nil
		}
		return "", errArtifactNotTicketable

	case constant.ChannelTypeManwu:
		raw := task.GetResultURL()
		if bucket, region, objectPath, ok := taskwan3.ParseCOSProxyMarker(raw); ok {
			signed, err := taskwan3.PresignCOSURL(ctx, bucket, region, objectPath)
			if err != nil {
				return "", err
			}
			return signed, nil
		}
		resolved, needsAuth, err := resolveManwuResultURL(baseURL, channel.Key, proxy, task)
		if err != nil {
			return "", err
		}
		if needsAuth {
			return "", errArtifactNotTicketable
		}
		return resolved, nil

	case constant.ChannelTypeKemeitv:
		// 上游 data[0].url 本身就是带签名的临时直链，下游可直取。
		return resolveKemeitvResultURL(baseURL, channel.Key, proxy, task)
	case constant.ChannelTypeApoul:
		// Apoul 结果 URL 需要通过带渠道密钥的任务查询实时获取，且会过期；
		// 不把渠道凭证交给内部下游，统一回退到本站视频代理。
		return "", errArtifactNotTicketable

	default:
		return resolveStoredOrCOSURL(ctx, task.GetResultURL())
	}
}

// resolveStoredOrCOSURL 处理「库里已存地址」的两种形态：
// cos-proxy:// 标记 → 现签；公网 http(s) → 原样；站内代理路径 → 不可下发。
func resolveStoredOrCOSURL(ctx context.Context, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errArtifactNotTicketable
	}
	if bucket, region, objectPath, ok := taskwan3.ParseCOSProxyMarker(raw); ok {
		signed, err := taskwan3.PresignCOSURL(ctx, bucket, region, objectPath)
		if err != nil {
			return "", err
		}
		return signed, nil
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return "", errArtifactNotTicketable
	}
	if isSelfProxyPath(raw) {
		return "", errArtifactNotTicketable
	}
	return raw, nil
}
