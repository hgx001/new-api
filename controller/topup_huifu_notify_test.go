package controller

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// 汇付异步通知是唯一权威入账入口。这组用例走完整 HTTP 链路：
// 构造真实签名的表单报文 → HuifuNotify → 验签 → 商户校验 → RechargeHuifu 入账，
// 并覆盖「重复通知只入账一次」「篡改/金额不符/商户不符不入账」。
//
// 2026-12-11 的事故（字段名 resp_data、ACK 不是动态串、以及关闭开关后旧订单回调被拒）
// 都必须在这里有回归。

func setupHuifuNotifyTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gin.SetMode(gin.TestMode)
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.Log{}))
	model.DB = db
	model.LOG_DB = db
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func huifuNotifyBackup(t *testing.T) {
	t.Helper()
	oldPublicKey := operation_setting.HuifuPublicKey
	oldSysID := operation_setting.HuifuSysID
	oldEnabled := operation_setting.HuifuEnabled
	t.Cleanup(func() {
		operation_setting.HuifuPublicKey = oldPublicKey
		operation_setting.HuifuSysID = oldSysID
		operation_setting.HuifuEnabled = oldEnabled
	})
}

func signHuifuPayload(t *testing.T, key *rsa.PrivateKey, payload string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(payload))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(signature)
}

// postHuifuNotify 以汇付真实形态（form-urlencoded + resp_data 字段）投递通知。
func postHuifuNotify(t *testing.T, body url.Values) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(http.MethodPost, "/api/user/huifu/notify", bytes.NewBufferString(body.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ctx.Request = request
	HuifuNotify(ctx)
	return recorder
}

func huifuNotifyValues(t *testing.T, key *rsa.PrivateKey, rawData string) url.Values {
	t.Helper()
	values := url.Values{}
	values.Set("resp_data", rawData)
	values.Set("sign", signHuifuPayload(t, key, rawData))
	return values
}

func createHuifuPendingTopUp(t *testing.T, tradeNo string, money float64, amount int64) model.TopUp {
	t.Helper()
	user := model.User{
		Id:       1,
		Username: "huifu-notify",
		AffCode:  "huifu-notify",
		Password: "password",
		Status:   common.UserStatusEnabled,
	}
	require.NoError(t, model.DB.Create(&user).Error)
	topUp := model.TopUp{
		UserId:          user.Id,
		Amount:          amount,
		Money:           money,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodHuifu,
		PaymentProvider: model.PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, model.DB.Create(&topUp).Error)
	return topUp
}

func TestHuifuNotifyCreditsOnceEndToEnd(t *testing.T) {
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)

	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"
	// 关键回归：通知处理不得依赖「能不能新下单」的开关。
	operation_setting.HuifuEnabled = false

	const tradeNo = "USR1HUIFUNOTIFY"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	rawData := `{"resp_code":"00000000","req_seq_id":"` + tradeNo + `","huifu_id":"6666000263717032","trans_amt":"7.30","trans_stat":"S"}`
	values := huifuNotifyValues(t, key, rawData)

	recorder := postHuifuNotify(t, values)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "RECV_ORD_ID_"+tradeNo, recorder.Body.String())

	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 500_000, user.Quota)

	var topUp model.TopUp
	require.NoError(t, model.DB.Where("trade_no = ?", tradeNo).First(&topUp).Error)
	assert.Equal(t, common.TopUpStatusSuccess, topUp.Status)

	// 重复通知（合法签名、可重放）必须幂等：金额不再增加、状态不变。
	recorder = postHuifuNotify(t, values)
	assert.Equal(t, "RECV_ORD_ID_"+tradeNo, recorder.Body.String())
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 500_000, user.Quota)
}

func TestHuifuNotifyRejectsMismatchedMerchant(t *testing.T) {
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)

	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"

	const tradeNo = "USR1HUIFUOTHERMER"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	rawData := `{"resp_code":"00000000","req_seq_id":"` + tradeNo + `","huifu_id":"6666000000000001","trans_amt":"7.30","trans_stat":"S"}`
	recorder := postHuifuNotify(t, huifuNotifyValues(t, key, rawData))
	assert.Equal(t, "fail", recorder.Body.String())

	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 0, user.Quota, "别家商户的通知不能给本站用户加额度")
}

func TestHuifuNotifyRejectsTamperedPayload(t *testing.T) {
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)

	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"

	const tradeNo = "USR1HUIFUTAMPER"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	signed := `{"resp_code":"00000000","req_seq_id":"` + tradeNo + `","huifu_id":"6666000263717032","trans_amt":"7.30","trans_stat":"S"}`
	values := huifuNotifyValues(t, key, signed)
	// 改动金额但沿用原签名
	values.Set("resp_data", strings.Replace(signed, "7.30", "7300.00", 1))

	recorder := postHuifuNotify(t, values)
	assert.Equal(t, "fail", recorder.Body.String())

	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 0, user.Quota)
}

func TestHuifuNotifyRejectsAmountMismatchWithValidSignature(t *testing.T) {
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)

	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"

	const tradeNo = "USR1HUIFUAMOUNT"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	rawData := `{"resp_code":"00000000","req_seq_id":"` + tradeNo + `","huifu_id":"6666000263717032","trans_amt":"0.01","trans_stat":"S"}`
	recorder := postHuifuNotify(t, huifuNotifyValues(t, key, rawData))
	assert.Equal(t, "fail", recorder.Body.String())

	var topUp model.TopUp
	require.NoError(t, model.DB.Where("trade_no = ?", tradeNo).First(&topUp).Error)
	assert.Equal(t, common.TopUpStatusPending, topUp.Status)
	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 0, user.Quota)
}

func TestHuifuNotifyAcksWithoutCreditingWhenNotSuccess(t *testing.T) {
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)

	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"

	const tradeNo = "USR1HUIFUPAYING"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	rawData := `{"resp_code":"00000000","req_seq_id":"` + tradeNo + `","huifu_id":"6666000263717032","trans_amt":"7.30","trans_stat":"P"}`
	recorder := postHuifuNotify(t, huifuNotifyValues(t, key, rawData))
	// 处理中不是入账时机，但要应答成功避免无谓重试。
	assert.Equal(t, "RECV_ORD_ID_"+tradeNo, recorder.Body.String())

	var topUp model.TopUp
	require.NoError(t, model.DB.Where("trade_no = ?", tradeNo).First(&topUp).Error)
	assert.Equal(t, common.TopUpStatusPending, topUp.Status)
}

func TestHuifuValidateNotifyMerchant(t *testing.T) {
	huifuNotifyBackup(t)
	operation_setting.HuifuSysID = "6666000263717032"

	require.NoError(t, huifuValidateNotifyMerchant(huifuCallbackData{HuifuID: "6666000263717032"}))
	require.NoError(t, huifuValidateNotifyMerchant(huifuCallbackData{SysID: "6666000263717032"}))
	assert.Error(t, huifuValidateNotifyMerchant(huifuCallbackData{HuifuID: "6666000000000001"}))
	assert.Error(t, huifuValidateNotifyMerchant(huifuCallbackData{}))

	operation_setting.HuifuSysID = ""
	assert.Error(t, huifuValidateNotifyMerchant(huifuCallbackData{HuifuID: "6666000263717032"}))
}

// 管理员补单也要同步额度缓存（历史实现漏了这一步）。这里在没有 Redis 的环境下
// 只能验证它不阻塞入账；Redis 侧的一致性由 SyncUserQuotaCacheDelta 的缺失即失效逻辑保证。
func TestManualCompleteHuifuTopUpCreditsOnce(t *testing.T) {
	setupHuifuNotifyTestDB(t)

	const tradeNo = "USR1HUIFUMANUAL"
	topUp := createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	require.NoError(t, model.ManualCompleteTopUp(tradeNo, "127.0.0.1"))
	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	quotaFromAmount := int(decimal.NewFromInt(topUp.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart())
	assert.Equal(t, quotaFromAmount, user.Quota)

	// 已成功订单再次补单：幂等，不重复加额度。
	require.NoError(t, model.ManualCompleteTopUp(tradeNo, "127.0.0.1"))
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, quotaFromAmount, user.Quota)
}
