package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetTokenRemainQuotaReadsDBWhenRedisDisabled(t *testing.T) {
	truncateTables(t)
	require.False(t, common.RedisEnabled)

	token := Token{
		Id:         1,
		UserId:     1,
		Key:        "sk-quota-read",
		Name:       "quota-read",
		RemainQuota: 123456,
		UsedQuota:  654321,
	}
	require.NoError(t, DB.Create(&token).Error)

	remain, err := GetTokenRemainQuota(token.Id, token.Key)
	require.NoError(t, err)
	assert.Equal(t, 123456, remain)

	used, err := GetTokenUsedQuota(token.Id)
	require.NoError(t, err)
	assert.Equal(t, 654321, used)
}

func TestGetTokenRemainQuotaReturnsNegativeForUnlimitedToken(t *testing.T) {
	truncateTables(t)

	// unlimited 令牌的 remain_quota 是从 0 起扣的负数记账垃圾，
	// model 层必须原样返回，unlimited 语义由 controller 解释。
	token := Token{
		Id:            2,
		UserId:        1,
		Key:           "sk-unlimited",
		Name:          "unlimited",
		RemainQuota:   -64201877,
		UsedQuota:     64105986,
		UnlimitedQuota: true,
	}
	require.NoError(t, DB.Create(&token).Error)

	remain, err := GetTokenRemainQuota(token.Id, token.Key)
	require.NoError(t, err)
	assert.Equal(t, -64201877, remain)
}

func TestTokenGetIpLimits(t *testing.T) {
	tests := []struct {
		name     string
		allowIps *string
		want     []string
	}{
		{name: "nil means no restriction", allowIps: nil, want: []string{}},
		{name: "empty string means no restriction", allowIps: common.GetPointer(""), want: []string{}},
		{name: "blank characters mean no restriction", allowIps: common.GetPointer("  \n , \n "), want: []string{}},
		{name: "single ip", allowIps: common.GetPointer("8.220.223.209"), want: []string{"8.220.223.209"}},
		{
			name:     "newline comma and surrounding spaces",
			allowIps: common.GetPointer(" 8.220.223.209 \n10.0.0.0/8, 192.168.1.1\n"),
			want:     []string{"8.220.223.209", "10.0.0.0/8", "192.168.1.1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			token := Token{AllowIps: tt.allowIps}
			assert.Equal(t, tt.want, token.GetIpLimits())
		})
	}
}

func TestTokenUpdatePersistsAllowIps(t *testing.T) {
	truncateTables(t)

	token := Token{
		UserId:         1,
		Key:            "sk-allow-ips-update",
		Name:           "allow-ips-update",
		Status:         common.TokenStatusEnabled,
		ExpiredTime:    -1,
		UnlimitedQuota: true,
		AllowIps:       common.GetPointer("8.220.223.209"),
	}
	require.NoError(t, DB.Create(&token).Error)

	token.AllowIps = common.GetPointer("8.220.223.209\n10.0.0.0/8")
	require.NoError(t, token.Update())

	var stored Token
	require.NoError(t, DB.First(&stored, "id = ?", token.Id).Error)
	require.NotNil(t, stored.AllowIps)
	assert.Equal(t, "8.220.223.209\n10.0.0.0/8", *stored.AllowIps)
}
