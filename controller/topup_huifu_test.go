package controller

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/url"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 汇付 v2 加签规则（paas.huifu.com/open/doc/guide/#/api_v2jqyq）：
// 只对 body.data 加签；data 顶层参数名按 ASCII 升序排序（区分大小写）后序列化成紧凑 JSON；
// 嵌套对象（hosting_data 等）本身是 JSON 字符串，内部不排序。
//
// 这些用例把协议钉死：签名串一旦和汇付算的不一致，验签必失败（钱扣了、额度不加）。

func TestHuifuCanonicalJSONSortsTopLevelKeys(t *testing.T) {
	cases := []struct {
		name string
		data map[string]string
		want string
	}{
		{
			name: "单参数",
			data: map[string]string{"req_date": "20261211"},
			want: `{"req_date":"20261211"}`,
		},
		{
			name: "多参数按 ASCII 升序",
			data: map[string]string{
				"trans_amt":      "10.00",
				"req_seq_id":     "USR1HUIFUABC",
				"req_date":       "20261211",
				"pre_order_type": "1",
			},
			want: `{"pre_order_type":"1","req_date":"20261211","req_seq_id":"USR1HUIFUABC","trans_amt":"10.00"}`,
		},
		{
			name: "大写字母排在小写前面（ASCII 区分大小写）",
			data: map[string]string{
				"goods_desc":  "充值",
				"Goods_desc2": "充值2",
			},
			want: `{"Goods_desc2":"充值2","goods_desc":"充值"}`,
		},
		{
			name: "嵌套 JSON 字符串原样参与外层排序",
			data: map[string]string{
				"hosting_data": `{"project_id":"P1","project_title":"充值"}`,
				"notify_url":   "https://api.example.com/api/user/huifu/notify",
			},
			want: `{"hosting_data":"{\"project_id\":\"P1\",\"project_title\":\"充值\"}","notify_url":"https://api.example.com/api/user/huifu/notify"}`,
		},
		{
			name: "斜杠与中文不转义",
			data: map[string]string{
				"callback_url":  "https://api.example.com/console/log",
				"project_title": "New API 账户充值",
			},
			want: `{"callback_url":"https://api.example.com/console/log","project_title":"New API 账户充值"}`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, huifuCanonicalJSON(testCase.data))
		})
	}
}

func huifuTestKeyPair(t *testing.T) (*rsa.PrivateKey, string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	return key,
		base64.StdEncoding.EncodeToString(privateDER),
		base64.StdEncoding.EncodeToString(publicDER)
}

func TestHuifuSignAndVerifyRoundTrip(t *testing.T) {
	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	publicKey, err := parseHuifuPublicKey(publicKeyBase64)
	require.NoError(t, err)

	data := map[string]string{
		"req_seq_id":     "USR1HUIFUSIGN",
		"trans_amt":      "10.00",
		"hosting_data":   `{"project_id":"P1"}`,
		"notify_url":     "https://api.example.com/api/user/huifu/notify",
		"goods_desc":     "New API 账户充值 10",
		"req_date":       "20261211",
		"pre_order_type": "1",
	}
	sign, err := huifuSign(key, data)
	require.NoError(t, err)

	verified, err := huifuVerify(publicKey, huifuCanonicalJSON(data), sign)
	require.NoError(t, err)
	assert.True(t, verified, "自己签的报文必须能验过")

	// 篡改金额后签名必须验不过（否则回调可被伪造）
	tampered := map[string]string{}
	for k, v := range data {
		tampered[k] = v
	}
	tampered["trans_amt"] = "0.01"
	verified, err = huifuVerify(publicKey, huifuCanonicalJSON(tampered), sign)
	assert.Error(t, err)
	assert.False(t, verified, "金额被篡改后不能验签通过")
}

func TestHuifuVerifyRejectsEmptyOrBrokenSign(t *testing.T) {
	_, _, publicKeyBase64 := huifuTestKeyPair(t)
	publicKey, err := parseHuifuPublicKey(publicKeyBase64)
	require.NoError(t, err)

	verified, err := huifuVerify(publicKey, `{"a":"b"}`, "")
	assert.Error(t, err)
	assert.False(t, verified)

	verified, err = huifuVerify(publicKey, `{"a":"b"}`, "not-base64!!")
	assert.Error(t, err)
	assert.False(t, verified)
}

func TestHuifuParsePrivateKeyAcceptsPKCS1PKCS8AndPEM(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	pkcs1 := base64.StdEncoding.EncodeToString(x509.MarshalPKCS1PrivateKey(key))
	pkcs8DER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	pkcs8 := base64.StdEncoding.EncodeToString(pkcs8DER)

	for name, value := range map[string]string{
		"PKCS1 base64": pkcs1,
		"PKCS8 base64": pkcs8,
		"PEM":          string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := parseHuifuPrivateKey(value)
			require.NoError(t, err)
			assert.True(t, parsed.Equal(key))
		})
	}

	_, err = parseHuifuPrivateKey("not-a-key")
	assert.Error(t, err)
	_, err = parseHuifuPrivateKey("")
	assert.Error(t, err)
}

// pemBlock 是测试里拼 PEM 头的最小工具。

// TestHuifuExtractCallbackPayloadKeepsRawData 锁定异步通知的取报文方式：
// data 必须是**收到的原始文本**，不能重新序列化。
//
// 汇付的异步返参不排序（官方规则），若我们把 data 重新 map 化再序列化，
// 空白与键序就会和汇付签名时用的文本不一致 → 验签必失败（钱到了、额度不加）。
func TestHuifuExtractCallbackPayloadKeepsRawData(t *testing.T) {
	rawData := `{"resp_code":"00000000","req_seq_id":"USR1HUIFUCB","trans_amt":"10.00","trans_stat":"S"}`
	body := []byte(`{"sys_id":"6666000263717032","product_id":"YYZY","data":` + rawData + `,"sign":"c2ln"}`)

	sign, extracted, err := huifuExtractCallbackPayload(body, "application/json")
	require.NoError(t, err)
	assert.Equal(t, "c2ln", sign)
	assert.Equal(t, rawData, extracted, "data 必须原样取出，不能重新序列化")
}

func TestHuifuExtractCallbackPayloadSupportsFormBody(t *testing.T) {
	rawData := `{"resp_code":"00000000","req_seq_id":"USR1HUIFUCB2","trans_stat":"S"}`
	values := url.Values{}
	values.Set("sign", "c2ln")
	values.Set("data", rawData)

	sign, extracted, err := huifuExtractCallbackPayload([]byte(values.Encode()), "application/x-www-form-urlencoded")
	require.NoError(t, err)
	assert.Equal(t, "c2ln", sign)
	assert.Equal(t, rawData, extracted)
}

// 支付交易类异步通知的表单字段名是 resp_data（不是 data）——2026-12-11 真实付款事故。
func TestHuifuExtractCallbackPayloadSupportsRespDataFormBody(t *testing.T) {
	rawData := `{"resp_code":"00000000","req_seq_id":"USR1HUIFUCB4","trans_amt":"7.30","trans_stat":"S"}`
	values := url.Values{}
	values.Set("sign", "c2ln")
	values.Set("resp_data", rawData)

	sign, extracted, err := huifuExtractCallbackPayload([]byte(values.Encode()), "application/x-www-form-urlencoded")
	require.NoError(t, err)
	assert.Equal(t, "c2ln", sign)
	assert.Equal(t, rawData, extracted)
}

func TestHuifuExtractCallbackPayloadSupportsRespDataJSONString(t *testing.T) {
	rawData := `{"resp_code":"00000000","req_seq_id":"USR1HUIFUCB5","trans_stat":"S"}`
	quoted, err := json.Marshal(rawData)
	require.NoError(t, err)
	body := []byte(`{"sign":"c2ln","resp_data":` + string(quoted) + `}`)

	sign, extracted, err := huifuExtractCallbackPayload(body, "application/json")
	require.NoError(t, err)
	assert.Equal(t, "c2ln", sign)
	assert.Equal(t, rawData, extracted, "resp_data 是 JSON 字符串时必须反转义回原文")
}

func TestHuifuNotifyAckUsesReqSeqID(t *testing.T) {
	assert.Equal(t, "RECV_ORD_ID_USR1HUIFUCB", huifuNotifyAck("USR1HUIFUCB"))
	assert.Equal(t, "success", huifuNotifyAck("  "))
}

func TestHuifuExtractCallbackPayloadRejectsEmptyBody(t *testing.T) {
	_, _, err := huifuExtractCallbackPayload([]byte("   "), "application/json")
	assert.Error(t, err)
}

// TestHuifuAsyncNotifyUsesRawDataForVerification 端到端验签链路：
// 用汇付私钥给「收到的原始 data 文本」签名，回调必须能验过；
// 换成重新序列化的 data（键序不同）则必须验不过。
func TestHuifuAsyncNotifyUsesRawDataForVerification(t *testing.T) {
	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	publicKey, err := parseHuifuPublicKey(publicKeyBase64)
	require.NoError(t, err)

	rawData := `{"resp_code":"00000000","req_seq_id":"USR1HUIFUCB3","trans_amt":"10.00","trans_stat":"S"}`
	digest := sha256.Sum256([]byte(rawData))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	sign := base64.StdEncoding.EncodeToString(signature)

	verified, err := huifuVerify(publicKey, rawData, sign)
	require.NoError(t, err)
	assert.True(t, verified)

	// 同一份数据重新序列化（键序不同）后验签必须失败 —— 这正是异步回调最常见的坑
	var reparsed map[string]string
	require.NoError(t, json.Unmarshal([]byte(rawData), &reparsed))
	verified, err = huifuVerify(publicKey, huifuCanonicalJSON(reparsed), sign)
	assert.Error(t, err)
	assert.False(t, verified, "重新序列化的 data 不能通过验签")
}

func TestHuifuCanonicalJSONRawMessageMatchesStringMap(t *testing.T) {
	raw := map[string]json.RawMessage{
		"b": json.RawMessage(`"2"`),
		"a": json.RawMessage(`"1"`),
	}
	assert.Equal(t, `{"a":"1","b":"2"}`, huifuCanonicalJSONRawMessage(raw))
	assert.Equal(t, `{"a":"1","b":"2"}`, huifuCanonicalJSON(map[string]string{"a": "1", "b": "2"}))
}

func TestHuifuParsePreOrderResponseReadsRespCodeInsideData(t *testing.T) {
	// 真实响应形态（2026-12-11 实测）：顶层只有 data 与 sign，
	// resp_code/resp_desc 在 data 里 —— 早期实现按顶层读，会把成功单判成失败。
	key, _, publicKeyBase64 := huifuTestKeyPair(t)
	data := map[string]string{
		"resp_code":      "00000000",
		"resp_desc":      "成功",
		"jump_url":       "https://api.huifu.com/hostingh5/?jump_id=H2026&huifu_id=6666000263717032",
		"pre_order_id":   "H202612111619360094761941",
		"req_seq_id":     "USR1HUIFUTEST",
		"huifu_id":       "6666000263717032",
		"trans_amt":      "10.00",
		"goods_desc":     "New API 账户充值 10",
		"pre_order_type": "1",
	}
	sign, err := huifuSign(key, data)
	require.NoError(t, err)

	originalPublicKey := operation_setting.HuifuPublicKey
	t.Cleanup(func() { operation_setting.HuifuPublicKey = originalPublicKey })
	operation_setting.HuifuPublicKey = publicKeyBase64

	parsed, err := huifuParsePreOrderResponse(huifuAPIResponse{
		Data: json.RawMessage(huifuCanonicalJSON(data)),
		Sign: sign,
	})
	require.NoError(t, err)
	assert.Equal(t, "H202612111619360094761941", parsed.PreOrderID)
	assert.True(t, strings.HasPrefix(parsed.JumpURL, "https://api.huifu.com/hostingh5/"), "收银台地址应取自 data.jump_url")

	// 失败单：data.resp_code 非 00000000 → 必须报错而不是当成功
	failed := map[string]string{"resp_code": "99010002", "resp_desc": "预下单请求流水重复", "jump_url": "https://api.huifu.com/x"}
	failedSign, err := huifuSign(key, failed)
	require.NoError(t, err)
	_, err = huifuParsePreOrderResponse(huifuAPIResponse{
		Data: json.RawMessage(huifuCanonicalJSON(failed)),
		Sign: failedSign,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "99010002")

	// 签名不对 → 必须报错（不能拿未验签的跳���地址去收钱）
	_, err = huifuParsePreOrderResponse(huifuAPIResponse{
		Data: json.RawMessage(huifuCanonicalJSON(data)),
		Sign: "bm90LWEtc2ln",
	})
	require.Error(t, err)
}

func TestHuifuIsHuifuTopUpEnabledRequiresAllCredentials(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalEnabled := operation_setting.HuifuEnabled
	originalSysID := operation_setting.HuifuSysID
	originalProductID := operation_setting.HuifuProductID
	originalProjectID := operation_setting.HuifuProjectID
	originalPrivateKey := operation_setting.HuifuPrivateKey
	originalPublicKey := operation_setting.HuifuPublicKey
	t.Cleanup(func() {
		operation_setting.HuifuEnabled = originalEnabled
		operation_setting.HuifuSysID = originalSysID
		operation_setting.HuifuProductID = originalProductID
		operation_setting.HuifuProjectID = originalProjectID
		operation_setting.HuifuPrivateKey = originalPrivateKey
		operation_setting.HuifuPublicKey = originalPublicKey
	})

	// 凭据不全时不能收钱
	operation_setting.HuifuEnabled = true
	operation_setting.HuifuSysID = "6666000263717032"
	operation_setting.HuifuProductID = ""
	operation_setting.HuifuProjectID = "P1"
	operation_setting.HuifuPrivateKey = "pk"
	operation_setting.HuifuPublicKey = "pk"
	assert.False(t, isHuifuTopUpEnabled())

	operation_setting.HuifuProductID = "YYZY"
	assert.True(t, isHuifuTopUpEnabled())

	// 关掉开关后也不能收钱
	operation_setting.HuifuEnabled = false
	assert.False(t, isHuifuTopUpEnabled())
}

func TestHuifuNotifyURLDefaultsToCallbackAddress(t *testing.T) {
	original := operation_setting.HuifuNotifyURL
	t.Cleanup(func() { operation_setting.HuifuNotifyURL = original })
	operation_setting.HuifuNotifyURL = ""
	assert.True(t, strings.HasSuffix(huifuNotifyURL(), "/api/user/huifu/notify"))
	operation_setting.HuifuNotifyURL = "https://api.example.com/api/user/huifu/notify"
	assert.Equal(t, "https://api.example.com/api/user/huifu/notify", huifuNotifyURL())
}
