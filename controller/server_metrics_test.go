package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServerMetricsReportAuthenticationAndIsolation(t *testing.T) {
	db := setupServerPaymentDB(t)
	require.NoError(t, db.AutoMigrate(&model.ServerMetricCredential{}, &model.ServerMetricSample{}))
	require.NoError(t, db.Exec("DELETE FROM server_metric_samples").Error)
	require.NoError(t, db.Exec("DELETE FROM server_metric_credentials").Error)
	require.NoError(t, db.Exec("DELETE FROM server_instances").Error)
	instance := model.ServerInstance{Name: "gpu-test", Status: model.ServerInstanceStatusRunning, ExpireAt: time.Now().Unix() + 3600}
	instance.UserId = 123
	require.NoError(t, db.Create(&instance).Error)
	token, err := model.RotateServerMetricCredential(instance.Id)
	require.NoError(t, err)
	router := gin.New()
	router.POST("/report", ReportServerMetrics)
	body := `{"cpu":25,"memory":50,"disk":75,"network":2,"gpu":0,"temperature":40,"instance_id":999}`
	send := func(auth string) int {
		request := httptest.NewRequest(http.MethodPost, "/report", strings.NewReader(body))
		request.Header.Set("Authorization", auth)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response.Code
	}
	assert.Equal(t, http.StatusUnauthorized, send(""))
	assert.Equal(t, http.StatusUnauthorized, send("Bearer "+strings.Repeat("0", 64)))
	assert.Equal(t, http.StatusNoContent, send("Bearer "+token))
	samples, err := model.ReadServerMetricSamples(instance.Id, time.Now().Unix())
	require.NoError(t, err)
	require.Len(t, samples, 1)
	assert.Equal(t, instance.Id, samples[0].InstanceId)
	require.NotNil(t, samples[0].GPU)
	assert.Zero(t, *samples[0].GPU)
	reader := gin.New()
	reader.GET("/instances/:id/metrics", func(c *gin.Context) {
		c.Set("id", 456)
		GetServerInstanceMetrics(c)
	})
	response := httptest.NewRecorder()
	reader.ServeHTTP(response, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/instances/%d/metrics", instance.Id), nil))
	assert.NotContains(t, response.Body.String(), `"cpu":[`)
	assert.Contains(t, response.Body.String(), `instance_not_found`)
	owner := gin.New()
	owner.GET("/instances/:id/metrics", func(c *gin.Context) {
		c.Set("id", 123)
		GetServerInstanceMetrics(c)
	})
	response = httptest.NewRecorder()
	owner.ServeHTTP(response, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/instances/%d/metrics", instance.Id), nil))
	assert.Contains(t, response.Body.String(), `"available":true`)
	assert.Contains(t, response.Body.String(), `"gpu":0`)
}
