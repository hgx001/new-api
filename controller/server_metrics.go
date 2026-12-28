package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func RotateServerMetricsCredential(c *gin.Context) {
	id, ok := parseServerInstanceId(c)
	if !ok {
		return
	}
	token, err := model.RotateServerMetricCredential(id)
	if err != nil {
		serverErrorFrom(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	common.ApiSuccess(c, gin.H{"token": token})
}

func ReportServerMetrics(c *gin.Context) {
	authorization := c.GetHeader("Authorization")
	if !strings.HasPrefix(authorization, "Bearer ") {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	var body struct {
		model.ServerMetricSample
		ActiveTaskIDs         []string `json:"active_task_ids"`
		VerifiedNewAPITaskIDs []string `json:"verified_newapi_task_ids"`
		LeaseActive           *bool    `json:"lease_active"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if err := model.RecordServerMetricSample(strings.TrimPrefix(authorization, "Bearer "), body.ServerMetricSample, body.ActiveTaskIDs, body.VerifiedNewAPITaskIDs, common.GetTimestamp(), body.LeaseActive); err != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Status(http.StatusNoContent)
}
