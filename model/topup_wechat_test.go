package model

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupWechatTopUpDB(t *testing.T) {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&TopUp{}, &User{}))
	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB })
}

func newWechatTestTopUp(t *testing.T, tradeNo string, money float64, amount int64, status string) *TopUp {
	t.Helper()
	topUp := &TopUp{
		UserId:          7,
		Amount:          amount,
		Money:           money,
		TradeNo:         tradeNo,
		PaymentMethod:   PaymentMethodWechat,
		PaymentProvider: PaymentProviderWechat,
		CreateTime:      common.GetTimestamp(),
		Status:          status,
	}
	require.NoError(t, topUp.Insert())
	require.NoError(t, DB.Create(&User{Id: 7, Username: "wx-tester", Quota: 0}).Error)
	return topUp
}

func userQuota(t *testing.T, id int) int {
	t.Helper()
	var user User
	require.NoError(t, DB.Select("quota").Where("id = ?", id).First(&user).Error)
	return user.Quota
}

// TestRechargeWechatCreditsOnce 成功回调：置成功 + 加额度，且重复回调不再加额度。
func TestRechargeWechatCreditsOnce(t *testing.T) {
	setupWechatTopUpDB(t)
	newWechatTestTopUp(t, "USR7WXTEST1", 6.00, 100, common.TopUpStatusPending)

	require.NoError(t, RechargeWechat("USR7WXTEST1", 600, "127.0.0.1"))
	expected := int(int64(100) * int64(common.QuotaPerUnit))
	assert.Equal(t, expected, userQuota(t, 7))

	got := GetTopUpByTradeNo("USR7WXTEST1")
	require.NotNil(t, got)
	assert.Equal(t, common.TopUpStatusSuccess, got.Status)

	// 同一条通知重放（合法的可重放签名）不得再次加额度
	require.NoError(t, RechargeWechat("USR7WXTEST1", 600, "127.0.0.1"))
	assert.Equal(t, expected, userQuota(t, 7), "重复回调必须幂等")
}

// TestRechargeWechatRejectsAmountMismatch 验签通过不等于金额正确：
// 少付一分也必须拒绝，订单保持 pending 等人工介入，额度不加。
func TestRechargeWechatRejectsAmountMismatch(t *testing.T) {
	setupWechatTopUpDB(t)
	newWechatTestTopUp(t, "USR7WXTEST2", 6.00, 100, common.TopUpStatusPending)

	err := RechargeWechat("USR7WXTEST2", 599, "127.0.0.1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "金额不一致")
	assert.Equal(t, 0, userQuota(t, 7))

	got := GetTopUpByTradeNo("USR7WXTEST2")
	require.NotNil(t, got)
	assert.Equal(t, common.TopUpStatusPending, got.Status, "金额不符不能把订单置成功")
}

// TestRechargeWechatRejectsForeignProvider 别的通道的订单号不能被微信回调入账。
func TestRechargeWechatRejectsForeignProvider(t *testing.T) {
	setupWechatTopUpDB(t)
	topUp := &TopUp{
		UserId:          7,
		Amount:          100,
		Money:           6.00,
		TradeNo:         "USR7ALIPAYTEST",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderAlipay,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())
	require.NoError(t, DB.Create(&User{Id: 7, Username: "wx-tester"}).Error)

	err := RechargeWechat("USR7ALIPAYTEST", 600, "127.0.0.1")
	assert.ErrorIs(t, err, ErrPaymentMethodMismatch)
	assert.Equal(t, 0, userQuota(t, 7))
}

// TestRechargeWechatRejectsNonPending 失败/过期订单收到成功通知必须报错交给人工，不能静默改成功。
func TestRechargeWechatRejectsNonPending(t *testing.T) {
	setupWechatTopUpDB(t)
	newWechatTestTopUp(t, "USR7WXTEST3", 6.00, 100, common.TopUpStatusFailed)

	err := RechargeWechat("USR7WXTEST3", 600, "127.0.0.1")
	assert.ErrorIs(t, err, ErrTopUpStatusInvalid)
	assert.Equal(t, 0, userQuota(t, 7))
}

// TestRechargeWechatUnknownOrder 未知订单号不得凭空加额度。
func TestRechargeWechatUnknownOrder(t *testing.T) {
	setupWechatTopUpDB(t)
	err := RechargeWechat("USR7WXNOSUCH", 600, "127.0.0.1")
	assert.ErrorIs(t, err, ErrTopUpNotFound)
}
