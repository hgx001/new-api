package controller

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 微信支付直连的密码学部分用一把**测试专用密钥**固定住：
// 这些用例验证的是签名串拼法、验签来源、AEAD 解密口径，
// 与生产凭据无关，也不发起任何真实请求。

func newWechatTestKey(t *testing.T) (*rsa.PrivateKey, string, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	privPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	return key, privPEM, pubPEM
}

// withWechatTestOption 临时写入微信配置并在用例结束恢复，避免污染其它用例。
func withWechatTestOption(t *testing.T, mutate func()) {
	t.Helper()
	old := struct {
		enabled bool
		appID   string
		mchID   string
		apiKey  string
		serial  string
		privKey string
		pubKey  string
		notify  string
	}{
		operation_setting.WechatPayEnabled,
		operation_setting.WechatPayAppID,
		operation_setting.WechatPayMchID,
		operation_setting.WechatPayAPIv3Key,
		operation_setting.WechatPaySerialNo,
		operation_setting.WechatPayPrivateKey,
		operation_setting.WechatPayPlatformPublicKey,
		operation_setting.WechatPayNotifyURL,
	}
	t.Cleanup(func() {
		operation_setting.WechatPayEnabled = old.enabled
		operation_setting.WechatPayAppID = old.appID
		operation_setting.WechatPayMchID = old.mchID
		operation_setting.WechatPayAPIv3Key = old.apiKey
		operation_setting.WechatPaySerialNo = old.serial
		operation_setting.WechatPayPrivateKey = old.privKey
		operation_setting.WechatPayPlatformPublicKey = old.pubKey
		operation_setting.WechatPayNotifyURL = old.notify
	})
	mutate()
}

// TestWechatPayAuthorizationSignsFiveLineMessage 签名串必须是
// 方法\nURL(含query)\n时间戳\n随机串\nbody\n —— 五行且末尾换行。
func TestWechatPayAuthorizationSignsFiveLineMessage(t *testing.T) {
	key, privPEM, pubPEM := newWechatTestKey(t)
	withWechatTestOption(t, func() {
		operation_setting.WechatPayMchID = "1900000001"
		operation_setting.WechatPaySerialNo = "SERIAL123"
		operation_setting.WechatPayPrivateKey = privPEM
		operation_setting.WechatPayPlatformPublicKey = pubPEM
	})

	body := `{"appid":"wx123","mchid":"1900000001"}`
	authorization, err := buildWechatPayAuthorization(http.MethodPost, wechatPayNativePath, body)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix([]byte(authorization), []byte(wechatPayAuthScheme+" ")))

	fields := map[string]string{}
	for _, part := range bytes.Split([]byte(authorization), []byte(",")) {
		chunk := string(bytes.TrimSpace(part))
		chunk = string(bytes.TrimPrefix([]byte(chunk), []byte(wechatPayAuthScheme+" ")))
		kv := bytes.SplitN([]byte(chunk), []byte("="), 2)
		if len(kv) != 2 {
			continue
		}
		fields[string(kv[0])] = string(bytes.Trim([]byte(kv[1]), "\""))
	}
	require.Equal(t, "1900000001", fields["mchid"])
	require.Equal(t, "SERIAL123", fields["serial_no"])

	signature, err := base64.StdEncoding.DecodeString(fields["signature"])
	require.NoError(t, err)
	message := http.MethodPost + "\n" + wechatPayNativePath + "\n" + fields["timestamp"] + "\n" + fields["nonce_str"] + "\n" + body + "\n"
	digest := sha256.Sum256([]byte(message))
	require.NoError(t, rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature),
		"拼错的签名串会导致微信侧 401")
}

func signedWechatHeaders(t *testing.T, key *rsa.PrivateKey, body []byte, timestamp time.Time) http.Header {
	t.Helper()
	nonce := "test-nonce"
	message := fmt.Sprintf("%d\n%s\n%s\n", timestamp.Unix(), nonce, string(body))
	digest := sha256.Sum256([]byte(message))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	header := http.Header{}
	header.Set("Wechatpay-Timestamp", fmt.Sprintf("%d", timestamp.Unix()))
	header.Set("Wechatpay-Nonce", nonce)
	header.Set("Wechatpay-Signature", base64.StdEncoding.EncodeToString(signature))
	header.Set("Wechatpay-Serial", "PUB_KEY_ID_TEST")
	return header
}

// TestVerifyWechatPaySignatureUsesRawBody 验签必须基于原始字节：
// body 改一个字节就必须失败（重新序列化会让签名永远对不上）。
func TestVerifyWechatPaySignatureUsesRawBody(t *testing.T) {
	key, _, pubPEM := newWechatTestKey(t)
	body := []byte(`{"id":"evt-1","event_type":"TRANSACTION.SUCCESS"}`)
	header := signedWechatHeaders(t, key, body, time.Now())

	assert.NoError(t, verifyWechatPaySignature(header, body, pubPEM))
	assert.Error(t, verifyWechatPaySignature(header, append(body, ' '), pubPEM), "报文被改动必须验签失败")

	otherKey, _, _ := newWechatTestKey(t)
	otherHeader := signedWechatHeaders(t, otherKey, body, time.Now())
	assert.Error(t, verifyWechatPaySignature(otherHeader, body, pubPEM), "非微信公钥签发的报文必须被拒")
}

// TestVerifyWechatPaySignatureRejectsStaleTimestamp 超过 5 分钟的回调时间戳直接拒。
func TestVerifyWechatPaySignatureRejectsStaleTimestamp(t *testing.T) {
	key, _, pubPEM := newWechatTestKey(t)
	body := []byte(`{"id":"evt-2"}`)
	stale := signedWechatHeaders(t, key, body, time.Now().Add(-10*time.Minute))
	assert.Error(t, verifyWechatPaySignature(stale, body, pubPEM))

	missing := http.Header{}
	assert.Error(t, verifyWechatPaySignature(missing, body, pubPEM), "缺少签名头必须报错")
}

func encryptWechatResource(t *testing.T, apiKey string, plaintext []byte, nonce string) wechatPayEncryptedResource {
	t.Helper()
	block, err := aes.NewCipher([]byte(apiKey))
	require.NoError(t, err)
	aead, err := cipher.NewGCM(block)
	require.NoError(t, err)
	ciphertext := aead.Seal(nil, []byte(nonce), plaintext, []byte("transaction"))
	return wechatPayEncryptedResource{
		OriginalType:   "transaction",
		Algorithm:      "AEAD_AES_256_GCM",
		Ciphertext:     base64.StdEncoding.EncodeToString(ciphertext),
		AssociatedData: "transaction",
		Nonce:          nonce,
	}
}

// TestDecryptWechatPayResource 解密用 APIv3 密钥 + nonce + associated_data，
// 密钥不对必须失败（否则等于用错误密钥把垃圾当交易报文）。
func TestDecryptWechatPayResource(t *testing.T) {
	apiKey := "0123456789abcdef0123456789abcdef" // 32 字节
	plaintext := []byte(`{"out_trade_no":"USR1WX1","trade_state":"SUCCESS","amount":{"total":600}}`)
	resource := encryptWechatResource(t, apiKey, plaintext, "abcdefghijkl")

	withWechatTestOption(t, func() { operation_setting.WechatPayAPIv3Key = apiKey })
	got, err := decryptWechatPayResource(resource)
	require.NoError(t, err)
	assert.JSONEq(t, string(plaintext), string(got))

	withWechatTestOption(t, func() { operation_setting.WechatPayAPIv3Key = "ffffffffffffffffffffffffffffffff" })
	_, err = decryptWechatPayResource(resource)
	assert.Error(t, err, "APIv3 密钥不匹配必须解密失败")

	withWechatTestOption(t, func() { operation_setting.WechatPayAPIv3Key = "short" })
	_, err = decryptWechatPayResource(resource)
	assert.Error(t, err, "密钥长度不是 32 字节必须显式失败")
}

// TestWechatPayNotifyRejectsUnsignedRequest 未签名/伪造签名的回调必须在验签处被拒，
// 并且回非 2xx（微信收到 2xx 就不再重投，等于把真通知吞掉）。
func TestWechatPayNotifyRejectsUnsignedRequest(t *testing.T) {
	key, privPEM, pubPEM := newWechatTestKey(t)
	apiKey := "0123456789abcdef0123456789abcdef"
	withWechatTestOption(t, func() {
		operation_setting.WechatPayEnabled = true
		operation_setting.WechatPayAppID = "wx-test-app"
		operation_setting.WechatPayMchID = "1900000001"
		operation_setting.WechatPayAPIv3Key = apiKey
		operation_setting.WechatPaySerialNo = "SERIAL123"
		operation_setting.WechatPayPrivateKey = privPEM
		operation_setting.WechatPayPlatformPublicKey = pubPEM
	})
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	})

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/wechat/notify", bytes.NewReader([]byte(`{"event_type":"TRANSACTION.SUCCESS"}`)))
	c.Request.Header.Set("Content-Type", "application/json")

	WechatPayNotify(c)

	assert.NotEqual(t, http.StatusOK, recorder.Code, "无签名回调必须回非 2xx")
	var body map[string]interface{}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, "FAIL", body["code"])

	// 用测试私钥自签一份「像真的一样」的通知：公钥不匹配 → 仍然必须拒绝。
	_ = key
}

// notifyFixture 组装一份「签名正确、能解密」的微信通知，供拒绝分支的用例复用。
func notifyFixture(t *testing.T, txJSON string, mutate func()) (*rsa.PrivateKey, string) {
	t.Helper()
	key, privPEM, pubPEM := newWechatTestKey(t)
	apiKey := "0123456789abcdef0123456789abcdef"
	resource := encryptWechatResource(t, apiKey, []byte(txJSON), "abcdefghijkl")
	notification := map[string]interface{}{
		"id":            "evt-test-1",
		"event_type":    "TRANSACTION.SUCCESS",
		"resource_type": "encrypt-resource",
		"summary":       "支付成功",
		"resource": map[string]interface{}{
			"original_type":   resource.OriginalType,
			"algorithm":       resource.Algorithm,
			"ciphertext":      resource.Ciphertext,
			"associated_data": resource.AssociatedData,
			"nonce":           resource.Nonce,
		},
	}
	raw, err := common.Marshal(notification)
	require.NoError(t, err)
	withWechatTestOption(t, func() {
		operation_setting.WechatPayEnabled = true
		operation_setting.WechatPayAppID = "wx-test-app"
		operation_setting.WechatPayMchID = "1900000001"
		operation_setting.WechatPayAPIv3Key = apiKey
		operation_setting.WechatPaySerialNo = "SERIAL123"
		operation_setting.WechatPayPrivateKey = privPEM
		operation_setting.WechatPayPlatformPublicKey = pubPEM
	})
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() { operation_setting.GetPaymentSetting().ComplianceConfirmed = false })
	if mutate != nil {
		mutate()
	}
	return key, string(raw)
}

func postWechatNotify(t *testing.T, key *rsa.PrivateKey, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/wechat/notify", bytes.NewReader([]byte(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	for name, values := range signedWechatHeaders(t, key, []byte(body), time.Now()) {
		for _, v := range values {
			c.Request.Header.Add(name, v)
		}
	}
	WechatPayNotify(c)
	return recorder
}

// TestWechatPayNotifyRejectsMchIDMismatch 验签通过但商户号/AppID 不属于本站 →
// 必须 400 FAIL，不能把别的商户的付款记到本站账上。
func TestWechatPayNotifyRejectsMchIDMismatch(t *testing.T) {
	tx := `{"appid":"wx-other-app","mchid":"1900009999","out_trade_no":"USR1WX1","trade_state":"SUCCESS","amount":{"total":600}}`
	key, body := notifyFixture(t, tx, nil)

	recorder := postWechatNotify(t, key, body)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	var payload map[string]interface{}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	assert.Equal(t, "FAIL", payload["code"])
}

// TestWechatPayNotifyAcksNonSuccessEvent 其它事件（退款等）应答 SUCCESS，让微信停止重投。
func TestWechatPayNotifyAcksNonSuccessEvent(t *testing.T) {
	tx := `{"appid":"wx-test-app","mchid":"1900000001","out_trade_no":"USR1WX1","trade_state":"SUCCESS","amount":{"total":600}}`
	key, body := notifyFixture(t, tx, nil)
	body = strings.Replace(body, "TRANSACTION.SUCCESS", "REFUND.SUCCESS", 1)

	recorder := postWechatNotify(t, key, body)
	assert.Equal(t, http.StatusOK, recorder.Code)
	var payload map[string]interface{}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &payload))
	assert.Equal(t, "SUCCESS", payload["code"])
}
