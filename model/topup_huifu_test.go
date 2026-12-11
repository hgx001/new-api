package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupHuifuTopUpTestState(t *testing.T) {
	t.Helper()
	truncateTables(t)
	require.NoError(t, DB.Exec("DELETE FROM users").Error)
	require.NoError(t, DB.Exec("DELETE FROM top_ups").Error)
	oldRedisEnabled := common.RedisEnabled
	oldBatchUpdateEnabled := common.BatchUpdateEnabled
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	t.Cleanup(func() {
		common.RedisEnabled = oldRedisEnabled
		common.BatchUpdateEnabled = oldBatchUpdateEnabled
	})
}

func TestRechargeHuifuCreditsOnceAndRecordsTopUp(t *testing.T) {
	setupHuifuTopUpTestState(t)

	user := User{
		Id:       1,
		Username: "huifu-user",
		AffCode:  "huifu-user",
		Password: "password",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, DB.Create(&user).Error)
	topUp := TopUp{
		UserId:          user.Id,
		Amount:          10,
		Money:           73,
		TradeNo:         "USR1HUIFUTEST",
		PaymentMethod:   PaymentMethodHuifu,
		PaymentProvider: PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, DB.Create(&topUp).Error)

	require.NoError(t, RechargeHuifu(topUp.TradeNo, decimal.NewFromFloat(73), "127.0.0.1"))

	var gotUser User
	require.NoError(t, DB.First(&gotUser, user.Id).Error)
	assert.Equal(t, 5_000_000, gotUser.Quota)
	var gotTopUp TopUp
	require.NoError(t, DB.Where("trade_no = ?", topUp.TradeNo).First(&gotTopUp).Error)
	assert.Equal(t, common.TopUpStatusSuccess, gotTopUp.Status)

	// 汇付在未收到成功应答时会梯度重试，同一笔通知会被重复推送，绝不能重复加额度。
	require.NoError(t, RechargeHuifu(topUp.TradeNo, decimal.NewFromFloat(73), "127.0.0.1"))
	require.NoError(t, DB.First(&gotUser, user.Id).Error)
	assert.Equal(t, 5_000_000, gotUser.Quota)
}

func TestRechargeHuifuRejectsAmountMismatch(t *testing.T) {
	setupHuifuTopUpTestState(t)

	user := User{Id: 1, Username: "huifu-mismatch", AffCode: "huifu-mismatch", Password: "password", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&user).Error)
	topUp := TopUp{
		UserId:          user.Id,
		Amount:          10,
		Money:           73,
		TradeNo:         "USR1HUIFUMISMATCH",
		PaymentMethod:   PaymentMethodHuifu,
		PaymentProvider: PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, DB.Create(&topUp).Error)

	require.Error(t, RechargeHuifu(topUp.TradeNo, decimal.NewFromFloat(72.99), "127.0.0.1"))
	var gotUser User
	require.NoError(t, DB.First(&gotUser, user.Id).Error)
	assert.Equal(t, 0, gotUser.Quota)
	var gotTopUp TopUp
	require.NoError(t, DB.Where("trade_no = ?", topUp.TradeNo).First(&gotTopUp).Error)
	assert.Equal(t, common.TopUpStatusPending, gotTopUp.Status)
}

func TestRechargeHuifuRejectsOtherProviderOrder(t *testing.T) {
	setupHuifuTopUpTestState(t)

	user := User{Id: 1, Username: "huifu-provider", AffCode: "huifu-provider", Password: "password", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&user).Error)
	topUp := TopUp{
		UserId:          user.Id,
		Amount:          10,
		Money:           73,
		TradeNo:         "USR1HUIFUPROVIDER",
		PaymentMethod:   PaymentMethodAlipay,
		PaymentProvider: PaymentProviderAlipay,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, DB.Create(&topUp).Error)

	err := RechargeHuifu(topUp.TradeNo, decimal.NewFromFloat(73), "127.0.0.1")
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrPaymentMethodMismatch)
}

// TestRechargeHuifuConcurrentCallbacksCreditOnce 锁定「同一笔订单的并发通知只能入账一次」。
//
// 汇付的异步通知是**可重放的合法签名**（签名无法伪造，但报文可以重放），
// 攻击者可以把自己那笔合法通知并发重放多次。防线与支付宝/微信一致：
// model 层行锁 + 条件更新 CAS，controller 层还有进程内 LockOrder。
func TestRechargeHuifuConcurrentCallbacksCreditOnce(t *testing.T) {
	setupHuifuTopUpTestState(t)

	user := User{Id: 1, Username: "huifu-concurrent", AffCode: "huifu-concurrent", Password: "password", Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&user).Error)
	topUp := TopUp{
		UserId:          user.Id,
		Amount:          10,
		Money:           73,
		TradeNo:         "USR1HUIFUCONCURRENT",
		PaymentMethod:   PaymentMethodHuifu,
		PaymentProvider: PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, DB.Create(&topUp).Error)

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			errs[idx] = RechargeHuifu(topUp.TradeNo, decimal.NewFromFloat(73), "127.0.0.1")
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		assert.NoError(t, err, "worker %d 应幂等返回而不是报错", i)
	}

	var gotUser User
	require.NoError(t, DB.First(&gotUser, user.Id).Error)
	assert.Equal(t, 5_000_000, gotUser.Quota, "并发通知只能入账一次")

	var gotTopUp TopUp
	require.NoError(t, DB.Where("trade_no = ?", topUp.TradeNo).First(&gotTopUp).Error)
	assert.Equal(t, common.TopUpStatusSuccess, gotTopUp.Status)

	var logCount int64
	require.NoError(t, DB.Model(&Log{}).Where("user_id = ? AND content LIKE ?", user.Id, "%汇付斗拱收银台充值成功%").Count(&logCount).Error)
	assert.Equal(t, int64(1), logCount, "并发通知只能记一条充值日志")
}
