package controller

import (
	"fmt"
	"io"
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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// 自有品牌收银台（/pay/huifu）的后端用例。
//
// 这个接口**只读**：返回金额、倒计时、商户名与二维码内容，不改订单状态、不入账。
// 所以用例重点在两件事：
//  1. 归属校验 —— 别人的订单拿不到展示信息（防止拿到别人的 pre_order_id 套出金额）。
//  2. 二维码内容 —— 必须是汇付收银台地址，且带上正确的 order_id / jump_id / c。
//
// 入账路径（异步通知 + 主动查单）由 topup_huifu_notify_test.go /
// topup_huifu_query_test.go 覆盖，本文件不重复。

func setupHuifuCashierTestDB(t *testing.T) *gorm.DB {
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

// stubHuifuCashierPreOrder 让 hostingpay 的 querypreorder 返回固定内容。
//
// hostingpay 是真实外网接口，测试里必须打桩 —— 这也是为什么「归属校验」要在
// 打桩可控的前提下单独测：桩返回的 req_seq_id 与订单不一致时必须被拒。
func stubHuifuCashierPreOrder(t *testing.T, payload string) {
	t.Helper()
	original := huifuHostingClient
	huifuHostingClient = &http.Client{
		Timeout: original.Timeout,
		Transport: roundTripFuncStub(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(payload)),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		}),
	}
	t.Cleanup(func() { huifuHostingClient = original })
}

type roundTripFuncStub func(*http.Request) (*http.Response, error)

func (f roundTripFuncStub) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func huifuCashierTestSettings(t *testing.T) {
	t.Helper()
	oldSysID := operation_setting.HuifuSysID
	oldProjectID := operation_setting.HuifuProjectID
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProjectID = "PROJECTID2026121194753661"
	t.Cleanup(func() {
		operation_setting.HuifuSysID = oldSysID
		operation_setting.HuifuProjectID = oldProjectID
	})
}

func huifuCashierTestTopUp(t *testing.T, db *gorm.DB, userID int, tradeNo string) *model.TopUp {
	t.Helper()
	topUp := &model.TopUp{
		UserId:          userID,
		Amount:          500000,
		Money:           1,
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodHuifu,
		PaymentProvider: model.PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, db.Create(topUp).Error)
	return topUp
}

// callHuifuCashierInfo 以指定用户身份调用收银台信息接口。
func callHuifuCashierInfo(t *testing.T, userID int, tradeNo string, preOrderID string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	target := "/api/user/huifu/cashier/info"
	if tradeNo != "" || preOrderID != "" {
		query := url.Values{}
		query.Set("trade_no", tradeNo)
		query.Set("pre_order_id", preOrderID)
		target += "?" + query.Encode()
	}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, target, nil)
	ctx.Set("id", userID)
	HuifuCashierInfo(ctx)
	return w
}

func TestHuifuCashierInfoReturnsDisplayData(t *testing.T) {
	db := setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	const tradeNo = "USR28HUIFUcashier0001"
	const preOrderID = "H202612121200000000000001"
	huifuCashierTestTopUp(t, db, 28, tradeNo)

	stubHuifuCashierPreOrder(t, fmt.Sprintf(`{"data":{"resp_code":"00000000","pre_order_id":%q,"req_seq_id":%q,"req_date":"20261212","huifu_id":"6666000263717032","trans_amt":"7.30","goods_desc":"New API 账户充值 1","mer_short_name":"heibaidao算力","time_expire":"20261212121000","current_time":"20261212120000","jump_url":"https://api.huifu.com/hostingh5/?jump_id=%s&huifu_id=6666000263717032&c=sysid-6666000263717032~hf_cloud_flag-aliyun&bank_switch=Y"}}`, preOrderID, tradeNo, preOrderID))

	w := callHuifuCashierInfo(t, 28, tradeNo, preOrderID)
	require.Equal(t, http.StatusOK, w.Code)

	body := w.Body.String()
	assert.Contains(t, body, `"message":"success"`)
	// 展示信息
	assert.Contains(t, body, "7.30")
	assert.Contains(t, body, "heibaidao")
	assert.Contains(t, body, "600") // 剩余 600 秒
	// 二维码内容：必须是汇付收银台地址，且带上正确的单号与部署标识
	assert.Contains(t, body, "source=pc")
	assert.Contains(t, body, url.QueryEscape(tradeNo))
	assert.Contains(t, body, url.QueryEscape(preOrderID))
	assert.Contains(t, body, "hf_cloud_flag-aliyun")
}

// 别人的订单拿不到展示信息 —— 防止拿到他人 pre_order_id 套出金额与商户名。
func TestHuifuCashierInfoRejectsOtherUsersOrder(t *testing.T) {
	db := setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	const tradeNo = "USR28HUIFUcashier0002"
	huifuCashierTestTopUp(t, db, 28, tradeNo)

	stubHuifuCashierPreOrder(t, `{"data":{"resp_code":"00000000","req_seq_id":"USR28HUIFUcashier0002","trans_amt":"7.30"}}`)

	// 用另一个用户 id 请求同一笔订单
	w := callHuifuCashierInfo(t, 99, tradeNo, "H202612121200000000000002")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "订单不存在")
	assert.NotContains(t, w.Body.String(), "7.30")
}

// 汇付返回的流水号与本地订单不一致时必须拒绝 —— 这是防「拿别人的 pre_order_id」的关键。
func TestHuifuCashierInfoRejectsMismatchedSeqID(t *testing.T) {
	db := setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	const tradeNo = "USR28HUIFUcashier0003"
	huifuCashierTestTopUp(t, db, 28, tradeNo)

	// 桩返回的是**另一笔**订单的流水号
	stubHuifuCashierPreOrder(t, `{"data":{"resp_code":"00000000","req_seq_id":"USR99HUIFUsomeoneelse","trans_amt":"999.00","mer_short_name":"别人"}}`)

	w := callHuifuCashierInfo(t, 28, tradeNo, "H202612121200000000000003")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "订单信息不匹配")
	assert.NotContains(t, w.Body.String(), "999.00")
}

// 汇付返回的商户号不是本站时必须拒绝 —— 防止拿到别家商户的预下单信息。
func TestHuifuCashierInfoRejectsForeignMerchant(t *testing.T) {
	db := setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	const tradeNo = "USR28HUIFUcashier0004"
	huifuCashierTestTopUp(t, db, 28, tradeNo)

	stubHuifuCashierPreOrder(t, `{"data":{"resp_code":"00000000","req_seq_id":"USR28HUIFUcashier0004","huifu_id":"6666999999999999","trans_amt":"7.30"}}`)

	w := callHuifuCashierInfo(t, 28, tradeNo, "H202612121200000000000004")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "订单信息不匹配")
}

// 已支付的订单直接回状态，不再去汇付拉展示信息。
func TestHuifuCashierInfoReturnsPaidStatusWithoutUpstream(t *testing.T) {
	db := setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	const tradeNo = "USR28HUIFUcashier0005"
	topUp := huifuCashierTestTopUp(t, db, 28, tradeNo)
	topUp.Status = common.TopUpStatusSuccess
	topUp.Money = 7.3
	require.NoError(t, db.Save(topUp).Error)

	// 桩即使被调用也返回失败；正确实现不该走到这里
	stubHuifuCashierPreOrder(t, `{"data":{"resp_code":"10000000","resp_desc":"boom"}}`)

	w := callHuifuCashierInfo(t, 28, tradeNo, "H202612121200000000000005")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"success"`)
	// 金额取本地订单（实际付掉的数），不能空着
	assert.Contains(t, w.Body.String(), `"amount":"7.30"`)
	assert.NotContains(t, w.Body.String(), "收银台信息失败")
}

// 参数缺失时返回参数错误，不去打汇付。
func TestHuifuCashierInfoRejectsMissingParams(t *testing.T) {
	setupHuifuCashierTestDB(t)
	huifuCashierTestSettings(t)

	w := callHuifuCashierInfo(t, 28, "", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "参数错误")
}

// 二维码内容构造：参数与汇付官方收银台一致，且 c 取自预下单返回的 jump_url。
func TestHuifuCashierQRContentMatchesHuifuFormat(t *testing.T) {
	preOrder := &huifuHostingPreOrder{
		PreOrderID: "H202612121200000000000009",
		ReqDate:    "20261212",
		HuifuID:    "6666000263717032",
		JumpURL:    "https://api.huifu.com/hostingh5/?jump_id=H202612121200000000000009&huifu_id=6666000263717032&c=sysid-6666000263717032~hf_cloud_flag-aliyun&bank_switch=Y",
	}

	content, err := huifuCashierQRContent(preOrder, "USR28HUIFUqrcontent0001")
	require.NoError(t, err)

	parsed, err := url.Parse(content)
	require.NoError(t, err)
	assert.Equal(t, "api.huifu.com", parsed.Host)
	assert.Equal(t, "/hostingh5/", parsed.Path)

	query := parsed.Query()
	assert.Equal(t, "pc", query.Get("source"))
	assert.Equal(t, "USR28HUIFUqrcontent0001", query.Get("order_id"))
	assert.Equal(t, "H202612121200000000000009", query.Get("jump_id"))
	assert.Equal(t, "6666000263717032", query.Get("huifu_id"))
	assert.Equal(t, "20261212", query.Get("req_date"))
	assert.Equal(t, "sysid-6666000263717032~hf_cloud_flag-aliyun", query.Get("c"))
	// bank_switch 必须从 jump_url 带过来：漏掉它汇付页面会拼成 bank_switch=undefined。
	assert.Equal(t, "Y", query.Get("bank_switch"))
}

// jump_url 指向别的域名时，只取参数不取来源地址 —— 不能让外部地址进二维码。
func TestHuifuCashierQRContentIgnoresForeignJumpURL(t *testing.T) {
	preOrder := &huifuHostingPreOrder{
		PreOrderID: "H202612121200000000000010",
		ReqDate:    "20261212",
		HuifuID:    "6666000263717032",
		JumpURL:    "https://evil.example.com/hostingh5/?jump_id=X&bank_switch=Z",
	}

	content, err := huifuCashierQRContent(preOrder, "USR28HUIFUqrcontent0002")
	require.NoError(t, err)

	parsed, err := url.Parse(content)
	require.NoError(t, err)
	assert.Equal(t, "api.huifu.com", parsed.Host)
	assert.Equal(t, "", parsed.Query().Get("bank_switch"))
}

// 剩余时间用汇付给的两个时间串相减，不依赖服务器本地时区。
func TestHuifuCashierRemainingSeconds(t *testing.T) {
	preOrder := &huifuHostingPreOrder{
		TimeExpire:  "20261212121000",
		CurrentTime: "20261212120000",
	}
	assert.Equal(t, int64(600), huifuCashierRemainingSeconds(preOrder))

	// 过期订单剩余 0，不返回负数
	preOrder.CurrentTime = "20261212122000"
	assert.Equal(t, int64(0), huifuCashierRemainingSeconds(preOrder))

	// 时间串解析失败时返回 0，不 panic
	preOrder.CurrentTime = "bad"
	assert.Equal(t, int64(0), huifuCashierRemainingSeconds(preOrder))
}
