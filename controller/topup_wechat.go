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
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// 微信支付 API v3 官方直连（Native 扫码，PC 网站收款）。
//
// 为什么是 Native 而不是 H5/JSAPI：PC 端浏览器没有微信内置 JSAPI 环境，
// H5 支付又要求「手机浏览器 + 微信外拉起」，只有 Native 是给桌面屏用的
// —— 下单拿 code_url，前端渲染二维码，用户用手机微信扫码付款。
//
// 钱怎么进账：只认异步通知（TRANSACTION.SUCCESS），验签 + 解密 + 金额比对后
// 走 model.RechargeWechat 的幂等入账。前端轮询接口只是兜底（通知丢失时主动查单），
// 同样走同一个入账函数，不会重复加额度。

const (
	// wechatPayAPIV3BaseURL 抽成变量：单测要用 httptest 替换成假网关，
	// 不能为了测试在生产代码里塞 if isTest 分支。
	wechatPayNativePath = "/v3/pay/transactions/native"
	wechatPayAuthScheme = "WECHATPAY2-SHA256-RSA2048"
	// wechatPayMaxSkew 是回调时间戳的最大允许偏差。微信官方要求 5 分钟。
	// 超时不代表一定重放（本系统另外靠 CAS 幂等防重复入账），所以只拒绝不报错退出。
	wechatPayMaxSkew = 5 * time.Minute
)

// wechatPayAPIV3BaseURL 是 API v3 的根地址，单测替换为 httptest 服务器。
var wechatPayAPIV3BaseURL = "https://api.mch.weixin.qq.com"

func isWechatPayTopUpEnabled() bool {
	// 合规闸门与支付宝/Stripe/易支付一致：未确认支付合规条款不允许收款。
	if !isPaymentComplianceConfirmed() {
		return false
	}
	// 凭据必须齐全。APIv3 密钥必须是 32 字节（AES-256-GCM 的 key），
	// 少一个字节在运行期会变成「回调永远解不开、钱收了不入账」，所以在这里就拦。
	return operation_setting.WechatPayEnabled &&
		strings.TrimSpace(operation_setting.WechatPayAppID) != "" &&
		strings.TrimSpace(operation_setting.WechatPayMchID) != "" &&
		len(operation_setting.WechatPayAPIv3Key) == 32 &&
		strings.TrimSpace(operation_setting.WechatPaySerialNo) != "" &&
		strings.TrimSpace(operation_setting.WechatPayPrivateKey) != "" &&
		strings.TrimSpace(operation_setting.WechatPayPlatformPublicKey) != ""
}

// parseWechatPayPrivateKey 解析商户 API 证书私钥（apiclient_key.pem）。
//
// 微信下发的就是 PKCS#8 PEM；这里同时兼容 PKCS#1（老工具导出）与
// 「整段 base64 DER」粘贴（用户常把 PEM 头尾删掉）。
func parseWechatPayPrivateKey(value string) (*rsa.PrivateKey, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("商户私钥为空")
	}
	var der []byte
	if block, _ := pem.Decode([]byte(value)); block != nil {
		der = block.Bytes
	} else {
		decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value), ""))
		if err != nil {
			return nil, fmt.Errorf("商户私钥既不是 PEM 也不是合法 base64: %w", err)
		}
		der = decoded
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("商户私钥不是 RSA 私钥")
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("商户私钥解析失败（仅支持 PKCS#8 / PKCS#1）")
}

// parseWechatPayPlatformPublicKey 解析用于验签的微信侧公钥。
//
// 两种形态都收：
//   - 微信支付公钥（PUB_KEY_ID_xxx，2024 年后新商户默认）：PEM "PUBLIC KEY"；
//   - 平台证书（老商户）：PEM "CERTIFICATE"，取证书里的公钥。
func parseWechatPayPlatformPublicKey(value string) (*rsa.PublicKey, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("微信支付公钥为空")
	}
	var der []byte
	if block, _ := pem.Decode([]byte(value)); block != nil {
		der = block.Bytes
		if block.Type == "CERTIFICATE" {
			cert, err := x509.ParseCertificate(der)
			if err != nil {
				return nil, fmt.Errorf("平台证书解析失败: %w", err)
			}
			if pub, ok := cert.PublicKey.(*rsa.PublicKey); ok {
				return pub, nil
			}
			return nil, errors.New("平台证书里的公钥不是 RSA")
		}
	} else {
		decoded, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(value), ""))
		if err != nil {
			return nil, fmt.Errorf("微信支付公钥既不是 PEM 也不是合法 base64: %w", err)
		}
		der = decoded
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("微信支付公钥解析失败: %w", err)
	}
	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("微信支付公钥不是 RSA 公钥")
	}
	return pub, nil
}

func signWechatPayMessage(privateKey *rsa.PrivateKey, message string) (string, error) {
	digest := sha256.Sum256([]byte(message))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// buildWechatPayAuthorization 构造请求头 Authorization。
//
// 签名串是五行：HTTP方法\nURL(含query)\n时间戳\n随机串\n请求体\n，
// body 为空时最后一行就是空的（末尾仍然要换行）。少写这个换行是最常见的 401。
func buildWechatPayAuthorization(method, requestPath, body string) (string, error) {
	privateKey, err := parseWechatPayPrivateKey(operation_setting.WechatPayPrivateKey)
	if err != nil {
		return "", err
	}
	timestamp := time.Now().Unix()
	nonce := common.GetRandomString(32)
	message := method + "\n" + requestPath + "\n" + fmt.Sprintf("%d", timestamp) + "\n" + nonce + "\n" + body + "\n"
	signature, err := signWechatPayMessage(privateKey, message)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`%s mchid="%s",nonce_str="%s",signature="%s",timestamp="%d",serial_no="%s"`,
		wechatPayAuthScheme,
		strings.TrimSpace(operation_setting.WechatPayMchID),
		nonce, signature, timestamp,
		strings.TrimSpace(operation_setting.WechatPaySerialNo)), nil
}

// verifyWechatPaySignature 校验微信侧响应/通知的签名。
//
// 签名串：时间戳\n随机串\n报文主体\n。必须用**原始字节**：先把 body 反序列化
// 再重新序列化会因字段顺序/空白变化导致签名不匹配（钱付了、回调永远验不过）。
func verifyWechatPaySignature(header http.Header, body []byte, platformPublicKey string) error {
	timestamp := strings.TrimSpace(header.Get("Wechatpay-Timestamp"))
	nonce := strings.TrimSpace(header.Get("Wechatpay-Nonce"))
	signature := strings.TrimSpace(header.Get("Wechatpay-Signature"))
	if timestamp == "" || nonce == "" || signature == "" {
		return errors.New("缺少微信支付签名头")
	}
	ts, err := time.ParseDuration(timestamp + "s")
	if err != nil {
		return fmt.Errorf("微信支付签名时间戳非法: %q", timestamp)
	}
	now := time.Now()
	if ts <= 0 || now.Sub(time.Unix(int64(ts.Seconds()), 0)).Abs() > wechatPayMaxSkew {
		return fmt.Errorf("微信支付签名时间戳超出允许范围（%s）", wechatPayMaxSkew)
	}
	publicKey, err := parseWechatPayPlatformPublicKey(platformPublicKey)
	if err != nil {
		return err
	}
	signatureBytes, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return fmt.Errorf("微信支付签名不是合法 base64: %w", err)
	}
	message := timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	digest := sha256.Sum256([]byte(message))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signatureBytes); err != nil {
		return fmt.Errorf("微信支付签名校验失败: %w", err)
	}
	return nil
}

type wechatPayEncryptedResource struct {
	OriginalType   string `json:"original_type"`
	Algorithm      string `json:"algorithm"`
	Ciphertext     string `json:"ciphertext"`
	AssociatedData string `json:"associated_data"`
	Nonce          string `json:"nonce"`
}

type wechatPayNotification struct {
	Id           string                     `json:"id"`
	EventType    string                     `json:"event_type"`
	ResourceType string                     `json:"resource_type"`
	Summary      string                     `json:"summary"`
	Resource     wechatPayEncryptedResource `json:"resource"`
}

// wechatPayTransaction 是解密后的交易报文（只取本系统用到的字段）。
type wechatPayTransaction struct {
	AppID         string `json:"appid"`
	MchID         string `json:"mchid"`
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeState    string `json:"trade_state"`
	SuccessTime   string `json:"success_time"`
	Amount        struct {
		Total      int64  `json:"total"`
		PayerTotal int64  `json:"payer_total"`
		Currency   string `json:"currency"`
	} `json:"amount"`
	Payer struct {
		OpenID string `json:"openid"`
	} `json:"payer"`
}

// decryptWechatPayResource 用 APIv3 密钥做 AEAD_AES_256_GCM 解密。
func decryptWechatPayResource(resource wechatPayEncryptedResource) ([]byte, error) {
	key := []byte(operation_setting.WechatPayAPIv3Key)
	if len(key) != 32 {
		return nil, fmt.Errorf("APIv3 密钥长度必须是 32 字节，当前 %d", len(key))
	}
	if resource.Ciphertext == "" || resource.Nonce == "" {
		return nil, errors.New("加密报文缺少 ciphertext 或 nonce")
	}
	if resource.Algorithm != "" && !strings.EqualFold(resource.Algorithm, "AEAD_AES_256_GCM") {
		return nil, fmt.Errorf("不支持的加密算法: %s", resource.Algorithm)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(resource.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("ciphertext 不是合法 base64: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, []byte(resource.Nonce), ciphertext, []byte(resource.AssociatedData))
	if err != nil {
		return nil, fmt.Errorf("APIv3 密钥不匹配或报文被篡改: %w", err)
	}
	return plaintext, nil
}

func wechatPayNotifyURL() string {
	if value := strings.TrimSpace(operation_setting.WechatPayNotifyURL); value != "" {
		return value
	}
	return strings.TrimRight(service.GetCallbackAddress(), "/") + "/api/user/wechat/notify"
}

// wechatPayRequest 发一个 API v3 请求：算签名、带 Accept、返回原始 body 与头。
func wechatPayRequest(method, requestPath string, payload []byte) ([]byte, http.Header, int, error) {
	authorization, err := buildWechatPayAuthorization(method, requestPath, string(payload))
	if err != nil {
		return nil, nil, 0, err
	}
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, wechatPayAPIV3BaseURL+requestPath, reader)
	if err != nil {
		return nil, nil, 0, err
	}
	req.Header.Set("Authorization", authorization)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Wechatpay-Serial", strings.TrimSpace(operation_setting.WechatPaySerialNo))
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := service.GetHttpClient()
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, nil, resp.StatusCode, err
	}
	return body, resp.Header, resp.StatusCode, nil
}

// RequestWechat 创建待支付订单并返回 Native 下单的 code_url。
//
// 调用方：/api/user/pay 且 payment_method=wechat。
func RequestWechat(c *gin.Context, amount int64, group string) {
	if amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("充值数量不能小于 %d", getMinTopup())})
		return
	}
	payMoney := getPayMoney(amount, group)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "充值金额过低"})
		return
	}
	if !isWechatPayTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "微信支付直连尚未完成配置"})
		return
	}

	userID := c.GetInt("id")
	tradeNo := fmt.Sprintf("USR%dWX%s", userID, common.GetRandomString(24))
	topUpAmount := amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		topUpAmount = decimal.NewFromInt(amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart()
	}
	topUp := &model.TopUp{
		UserId:          userID,
		Amount:          topUpAmount,
		Money:           payMoneyToFloat(payMoney),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodWechat,
		PaymentProvider: model.PaymentProviderWechat,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付创建充值订单失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}

	// 下发给微信的金额必须是「已舍入到分」的那一份：回调里拿 amount.total（分）
	// 与 model.RechargeWechat 用同一份四舍五入结果比对，否则第三位小数是 5 时
	// 会差 1 分，回调永远判金额不一致 → 钱收了额度不加。
	payload, err := common.Marshal(map[string]interface{}{
		"appid":        strings.TrimSpace(operation_setting.WechatPayAppID),
		"mchid":        strings.TrimSpace(operation_setting.WechatPayMchID),
		"description":  fmt.Sprintf("New API 账户充值 %d", amount),
		"out_trade_no": tradeNo,
		"notify_url":   wechatPayNotifyURL(),
		"amount": map[string]interface{}{
			"total":    payMoney.Mul(decimal.NewFromInt(100)).Round(0).IntPart(),
			"currency": "CNY",
		},
	})
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付下单报文编码失败 trade_no=%s error=%q", tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起微信支付失败"})
		return
	}

	body, _, statusCode, err := wechatPayRequest(http.MethodPost, wechatPayNativePath, payload)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付下单请求失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起微信支付失败"})
		return
	}
	if statusCode < 200 || statusCode >= 300 {
		// 上游错误报文里有 code/message，落库日志便于排查（不含密钥）。
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付下单返回异常 user_id=%d trade_no=%s status=%d body=%s", userID, tradeNo, statusCode, truncateForLog(string(body))))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起微信支付失败"})
		return
	}
	var nativeResp struct {
		CodeURL string `json:"code_url"`
	}
	if err := common.Unmarshal(body, &nativeResp); err != nil || strings.TrimSpace(nativeResp.CodeURL) == "" {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付下单返回缺少 code_url trade_no=%s body=%s", tradeNo, truncateForLog(string(body))))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起微信支付失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "success",
		"data": gin.H{
			"code_url": nativeResp.CodeURL,
			"trade_no": tradeNo,
			"amount":   payMoney.StringFixed(2),
			"provider": model.PaymentMethodWechat,
		},
	})
}

func truncateForLog(value string) string {
	if len(value) <= 512 {
		return value
	}
	return value[:512] + "..."
}

// WechatPayNotify 是微信支付异步通知（唯一真正的入账触发点）。
//
// 应答约定：成功回 200 + {"code":"SUCCESS"}，失败必须回非 2xx 且 code=FAIL，
// 微信才会按策略重投。**先提交入账再回 SUCCESS**，不能反过来。
func WechatPayNotify(c *gin.Context) {
	if !isWechatPayTopUpEnabled() {
		logger.LogWarn(c.Request.Context(), "微信支付回调到达，但通道未配置完整，回 FAIL")
		c.JSON(http.StatusInternalServerError, gin.H{"code": "FAIL", "message": "微信支付未配置"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil || len(body) == 0 {
		logger.LogWarn(c.Request.Context(), "微信支付回调读取报文失败")
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "报文读取失败"})
		return
	}
	if err := verifyWechatPaySignature(c.Request.Header, body, operation_setting.WechatPayPlatformPublicKey); err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("微信支付回调验签失败 error=%v", err))
		c.JSON(http.StatusUnauthorized, gin.H{"code": "FAIL", "message": "签名校验失败"})
		return
	}

	var notification wechatPayNotification
	if err := common.Unmarshal(body, &notification); err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("微信支付回调报文解析失败 error=%v", err))
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "报文解析失败"})
		return
	}
	// 只处理支付成功事件；其它事件（退款等）应答 Success 以免微信反复重投。
	if notification.EventType != "TRANSACTION.SUCCESS" {
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
		return
	}

	plaintext, err := decryptWechatPayResource(notification.Resource)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付回调解密失败 error=%v", err))
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "回调解密失败"})
		return
	}
	var tx wechatPayTransaction
	if err := common.Unmarshal(plaintext, &tx); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付回调交易报文解析失败 error=%v", err))
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "交易报文解析失败"})
		return
	}
	// 商户号/AppID 必须与本系统一致：防止「公钥配错 / 串商户」的通知被当成本站付款入账。
	configuredMchID := strings.TrimSpace(operation_setting.WechatPayMchID)
	configuredAppID := strings.TrimSpace(operation_setting.WechatPayAppID)
	if tx.MchID == "" || tx.MchID != configuredMchID || tx.AppID == "" || tx.AppID != configuredAppID {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf(
			"微信支付回调主体不匹配 out_trade_no=%s mchid=%q appid=%q configured_mchid=%q configured_appid=%q",
			tx.OutTradeNo, tx.MchID, tx.AppID, configuredMchID, configuredAppID))
		c.JSON(http.StatusBadRequest, gin.H{"code": "FAIL", "message": "商户信息不匹配"})
		return
	}
	if tx.TradeState != "SUCCESS" {
		// 非成功态（NOTPAY/CLOSED/PAYERROR 等）不入账，但也不再重投。
		c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
		return
	}

	paidCents := tx.Amount.Total
	if paidCents <= 0 && tx.Amount.PayerTotal > 0 {
		paidCents = tx.Amount.PayerTotal
	}

	LockOrder(tx.OutTradeNo)
	defer UnlockOrder(tx.OutTradeNo)
	if err := model.RechargeWechat(tx.OutTradeNo, paidCents, c.ClientIP()); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf(
			"微信支付回调入账失败 out_trade_no=%s transaction_id=%s error=%q",
			tx.OutTradeNo, tx.TransactionID, err.Error()))
		c.JSON(http.StatusInternalServerError, gin.H{"code": "FAIL", "message": "入账失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": "SUCCESS", "message": "成功"})
}

type wechatPayQueryRequest struct {
	TradeNo string `json:"trade_no"`
}

// QueryWechatTopUp 是前端扫码后的状态查询（兜底路径）。
//
// 为什么需要：微信异步通知可能延迟或丢失，前端如果只靠轮询本地订单状态，
// 用户扫了码付了钱却看不到额度。这里主动向微信查单，查到 SUCCESS 就走
// 与通知**完全相同**的幂等入账函数，谁先到谁入账、不会重复加。
func QueryWechatTopUp(c *gin.Context) {
	if !isWechatPayTopUpEnabled() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "微信支付直连尚未完成配置"})
		return
	}
	var req wechatPayQueryRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.TradeNo) == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	topUp := model.GetTopUpByTradeNo(req.TradeNo)
	if topUp == nil || topUp.UserId != c.GetInt("id") || topUp.PaymentProvider != model.PaymentProviderWechat {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "订单不存在"})
		return
	}
	if topUp.Status == common.TopUpStatusSuccess {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "paid", "trade_no": topUp.TradeNo}})
		return
	}

	requestPath := fmt.Sprintf("/v3/pay/transactions/out-trade-no/%s?mchid=%s",
		url.PathEscape(topUp.TradeNo), url.QueryEscape(strings.TrimSpace(operation_setting.WechatPayMchID)))
	body, header, statusCode, err := wechatPayRequest(http.MethodGet, requestPath, nil)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("微信支付查单请求失败 trade_no=%s error=%v", topUp.TradeNo, err))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	if statusCode == http.StatusNotFound {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	// 查单响应同样要验签：不验签等于把「随便谁能改的报文」当付款证据。
	if err := verifyWechatPaySignature(header, body, operation_setting.WechatPayPlatformPublicKey); err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("微信支付查单响应验签失败 trade_no=%s error=%v", topUp.TradeNo, err))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	if statusCode < 200 || statusCode >= 300 {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	var tx wechatPayTransaction
	if err := common.Unmarshal(body, &tx); err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	if tx.TradeState != "SUCCESS" {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo, "trade_state": tx.TradeState}})
		return
	}
	paidCents := tx.Amount.Total
	if paidCents <= 0 && tx.Amount.PayerTotal > 0 {
		paidCents = tx.Amount.PayerTotal
	}
	LockOrder(topUp.TradeNo)
	defer UnlockOrder(topUp.TradeNo)
	if err := model.RechargeWechat(topUp.TradeNo, paidCents, c.ClientIP()); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("微信支付查单入账失败 trade_no=%s error=%q", topUp.TradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "paid", "trade_no": topUp.TradeNo}})
}
