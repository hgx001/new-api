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
	var sample model.ServerMetricSample
	if err := c.ShouldBindJSON(&sample); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if err := model.RecordServerMetricSample(strings.TrimPrefix(authorization, "Bearer "), sample, common.GetTimestamp()); err != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Status(http.StatusNoContent)
}
