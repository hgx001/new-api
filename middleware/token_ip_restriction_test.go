package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTokenIPRestrictionTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	originalIsMasterNode := common.IsMasterNode
	originalSQLitePath := common.SQLitePath
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	originalSQLDSN, hadSQLDSN := os.LookupEnv("SQL_DSN")
	originalDB, originalLogDB := model.DB, model.LOG_DB
	t.Cleanup(func() {
		model.DB, model.LOG_DB = originalDB, originalLogDB
		common.IsMasterNode = originalIsMasterNode
		common.SQLitePath = originalSQLitePath
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
		if hadSQLDSN {
			_ = os.Setenv("SQL_DSN", originalSQLDSN)
		} else {
			_ = os.Unsetenv("SQL_DSN")
		}
	})

	gin.SetMode(gin.TestMode)
	common.IsMasterNode = false
	common.RedisEnabled = false
	common.SQLitePath = fmt.Sprintf("file:%s_init?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	require.NoError(t, os.Setenv("SQL_DSN", "local"))
	require.NoError(t, model.InitDB())
	if model.DB != nil {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	model.LOG_DB = db
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}))
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func performTokenIPCheck(t *testing.T, allowIps *string, peer string, realIP string) (bool, *httptest.ResponseRecorder) {
	t.Helper()

	engine := gin.New()
	require.NoError(t, ConfigureTrustedProxies(engine, ParseTrustedProxyAddresses("")))
	allowed := false
	engine.GET("/check", func(c *gin.Context) {
		allowed = checkTokenIPRestriction(c, &model.Token{AllowIps: allowIps})
		if allowed {
			c.Status(http.StatusOK)
		}
	})
	req := httptest.NewRequest(http.MethodGet, "/check", nil)
	req.RemoteAddr = peer
	if realIP != "" {
		req.Header.Set("X-Real-IP", realIP)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return allowed, w
}

func TestCheckTokenIPRestrictionSkipsWhenNotConfigured(t *testing.T) {
	allowed, w := performTokenIPCheck(t, nil, "203.0.113.9:1234", "")
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, w.Code)

	allowed, w = performTokenIPCheck(t, common.GetPointer("  \n , "), "203.0.113.9:1234", "")
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestCheckTokenIPRestrictionAcceptsExactIPAndCIDR(t *testing.T) {
	allowed, w := performTokenIPCheck(t, common.GetPointer("8.220.223.209"), "8.220.223.209:1234", "")
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, w.Code)

	allowed, w = performTokenIPCheck(
		t,
		common.GetPointer("8.220.223.209\n10.0.0.0/8"),
		"10.1.2.3:1234",
		"",
	)
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, w.Code)
}

func TestCheckTokenIPRestrictionRejectsUnlistedIP(t *testing.T) {
	allowed, w := performTokenIPCheck(t, common.GetPointer("8.220.223.209"), "165.254.188.202:1234", "")
	assert.False(t, allowed)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "您的 IP 不在令牌允许访问的列表中")
}

func TestCheckTokenIPRestrictionUsesTrustedProxyClientIP(t *testing.T) {
	// Production: peer is nginx on the Docker bridge, real client IP is in X-Real-IP.
	allowed, w := performTokenIPCheck(t, common.GetPointer("8.220.223.209"), "172.18.0.1:43210", "8.220.223.209")
	assert.True(t, allowed)
	assert.Equal(t, http.StatusOK, w.Code)

	// Untrusted peers cannot spoof X-Real-IP to bypass the whitelist.
	allowed, w = performTokenIPCheck(t, common.GetPointer("8.220.223.209"), "165.254.188.202:43210", "8.220.223.209")
	assert.False(t, allowed)
	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestTokenAuthEnforcesTokenIPWhitelist(t *testing.T) {
	db := setupTokenIPRestrictionTestDB(t)
	require.NoError(t, db.Create(&model.User{
		Id:       55,
		Username: "ip-whitelist-user",
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Role:     1,
		Quota:    100,
	}).Error)
	require.NoError(t, db.Create(&model.Token{
		Id:             171,
		UserId:         55,
		Key:            "ipwhitelisttestkey",
		Name:           "ip-whitelist-token",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		AllowIps:       common.GetPointer("8.220.223.209"),
	}).Error)

	engine := gin.New()
	require.NoError(t, ConfigureTrustedProxies(engine, ParseTrustedProxyAddresses("")))
	engine.GET("/v1/test", TokenAuth(), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	call := func(realIP string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/test", nil)
		req.RemoteAddr = "172.18.0.1:43210"
		req.Header.Set("Authorization", "Bearer sk-ipwhitelisttestkey")
		req.Header.Set("X-Real-IP", realIP)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	assert.Equal(t, http.StatusOK, call("8.220.223.209").Code)
	rejected := call("165.254.188.202")
	assert.Equal(t, http.StatusForbidden, rejected.Code)
	assert.Contains(t, rejected.Body.String(), "您的 IP 不在令牌允许访问的列表中")
}
