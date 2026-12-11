package controller

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 汇付主动查单是异步通知丢失时的兜底。这组用例用 httptest 假冒汇付接口，
// 验证：请求加签、响应验签、trans_stat 分支，以及「查到成功就走同一个入账函数」。

func setupHuifuQueryTest(t *testing.T) {
	t.Helper()
	setupHuifuNotifyTestDB(t)
	huifuNotifyBackup(t)
	oldPreorder := huifuPreorderURL
	oldQuery := huifuQueryOrderURL
	oldClient := huifuHTTPClient
	t.Cleanup(func() {
		huifuPreorderURL = oldPreorder
		huifuQueryOrderURL = oldQuery
		huifuHTTPClient = oldClient
	})
}

// newHuifuFakeServer 返回一个假的汇付同步接口：校验请求报文里确实带了 sign，
// 然后用测试私钥对 data 排序后签名返回给调用方。
func newHuifuFakeServer(t *testing.T, key *rsa.PrivateKey, data map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request huifuAPIRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		assert.NotEmpty(t, request.Sign, "请求必须带签名")

		rawData, err := json.Marshal(data)
		require.NoError(t, err)
		var rawMap map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(rawData, &rawMap))
		canonical := huifuCanonicalJSONRawMessage(rawMap)
		digest := sha256.Sum256([]byte(canonical))
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		require.NoError(t, err)

		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
			"data": json.RawMessage(rawData),
			"sign": base64.StdEncoding.EncodeToString(signature),
		}))
	}))
}

func TestHuifuQueryOrderVerifiesSignatureAndStatus(t *testing.T) {
	setupHuifuQueryTest(t)

	key, privateKeyBase64, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPrivateKey = privateKeyBase64
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProductID = "EDUSTD"

	server := newHuifuFakeServer(t, key, map[string]string{
		"resp_code":  "00000000",
		"resp_desc":  "查询成功",
		"trans_stat": "S",
		"trans_amt":  "7.30",
	})
	defer server.Close()
	huifuQueryOrderURL = server.URL
	huifuHTTPClient = server.Client()

	result, err := huifuQueryOrder("20261211", "USR1HUIFUQUERY")
	require.NoError(t, err)
	assert.Equal(t, "S", result.TransStat)
	assert.Equal(t, "7.30", result.TransAmt)
}

func TestHuifuQueryOrderRejectsForgedResponse(t *testing.T) {
	setupHuifuQueryTest(t)

	// 用另一把私钥签名：本站公钥验不过，必须报错而不是采信。
	_, _, publicKeyBase64 := huifuTestKeyPair(t)
	forgedKey, forgedPrivate, _ := huifuTestKeyPair(t)
	operation_setting.HuifuPrivateKey = forgedPrivate
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProductID = "EDUSTD"

	server := newHuifuFakeServer(t, forgedKey, map[string]string{
		"resp_code":  "00000000",
		"trans_stat": "S",
		"trans_amt":  "7.30",
	})
	defer server.Close()
	huifuQueryOrderURL = server.URL
	huifuHTTPClient = server.Client()

	_, err := huifuQueryOrder("20261211", "USR1HUIFUQUERY")
	assert.Error(t, err)
}

func TestQueryHuifuTopUpCreditsPendingOrder(t *testing.T) {
	setupHuifuQueryTest(t)

	key, privateKeyBase64, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPrivateKey = privateKeyBase64
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProductID = "EDUSTD"

	const tradeNo = "USR1HUIFUQUERYTOP"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	server := newHuifuFakeServer(t, key, map[string]string{
		"resp_code":  "00000000",
		"trans_stat": "S",
		"trans_amt":  "7.30",
	})
	defer server.Close()
	huifuQueryOrderURL = server.URL
	huifuHTTPClient = server.Client()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/user/huifu/query",
		strings.NewReader(`{"trade_no":"`+tradeNo+`"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 1)
	QueryHuifuTopUp(ctx)

	var body struct {
		Message string `json:"message"`
		Data    struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "success", body.Message)
	assert.Equal(t, "paid", body.Data.Status)

	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 500_000, user.Quota)
	var topUp model.TopUp
	require.NoError(t, model.DB.Where("trade_no = ?", tradeNo).First(&topUp).Error)
	assert.Equal(t, common.TopUpStatusSuccess, topUp.Status)
}

func TestQueryHuifuTopUpKeepsPendingWhenGatewaySaysPending(t *testing.T) {
	setupHuifuQueryTest(t)

	key, privateKeyBase64, publicKeyBase64 := huifuTestKeyPair(t)
	operation_setting.HuifuPrivateKey = privateKeyBase64
	operation_setting.HuifuPublicKey = publicKeyBase64
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProductID = "EDUSTD"

	const tradeNo = "USR1HUIFUQUERYWAIT"
	createHuifuPendingTopUp(t, tradeNo, 7.30, 1)

	server := newHuifuFakeServer(t, key, map[string]string{
		"resp_code":  "00000000",
		"trans_stat": "P",
		"trans_amt":  "7.30",
	})
	defer server.Close()
	huifuQueryOrderURL = server.URL
	huifuHTTPClient = server.Client()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/user/huifu/query",
		strings.NewReader(`{"trade_no":"`+tradeNo+`"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 1)
	QueryHuifuTopUp(ctx)

	var body struct {
		Data struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "pending", body.Data.Status)

	var user model.User
	require.NoError(t, model.DB.First(&user, 1).Error)
	assert.Equal(t, 0, user.Quota)

}
