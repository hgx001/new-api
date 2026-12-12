package controller

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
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

// 汇付斗拱「统一收银台」（PC 收银台）直连。
//
// 官方文档：
//   - 下单接口（H5/PC 预下单）：https://paas.huifu.com/open/doc/api/#/cpjs/api_cpjs_hosting
//   - PC 收银台接入说明：https://paas.huifu.com/docs/bzb/#/ythsk/tyzxsyt/pc_syt
//   - v2 加签验签规则：https://paas.huifu.com/open/doc/guide/#/api_v2jqyq
//
// 交易流程（与支付宝直连同构，前台体验一致）：
//  1. 前台提交充值 → RequestHuifu 建 pending 订单并调用预下单 → 返回 jump_url；
//  2. 浏览器跳转斗拱收银台，用户用微信/支付宝/云闪付付款；
//  3. 汇付异步通知（notify_url）→ HuifuNotify 验签 + 比金额 → RechargeHuifu 入账；
//  4. 浏览器回跳只做展示，入账只认异步通知。
//
// ⚠️ 三条容易踩的规则（都来自官方 v2 文档，改代码前先读）：
//  1. 加签只对 body.data 做，data 顶层参数名按 ASCII 升序排序后序列化成**紧凑 JSON**；
//     嵌套对象（hosting_data 等）本身是 JSON 字符串，不参与内部排序。
//  2. **同步返参要排序后再验签，异步返参不排序**：异步通知必须用收到的原始 data 文本
//     验签；重新序列化会因为空白/键序差异导致验签失败（钱到了、额度不加）。
//  3. 汇付在未收到成功应答时会梯度重试通知（可能持续数小时），入账必须幂等。

const (
	huifuPreorderEndpoint = "https://api.huifu.com/v2/trade/hosting/payment/preorder"
	// huifuQueryOrderEndpoint 是统一收银台交易查询（异步通知丢失时的兜底）。
	// 参数见 v2_trade_hosting_payment_queryorderinfo：org_req_date + org_req_seq_id
	// 定位原交易，响应同样是「data + sign」且同步返参要排序后验签。
	huifuQueryOrderEndpoint = "https://api.huifu.com/v2/trade/hosting/payment/queryorderinfo"
	// huifuRespCodeSuccess 是汇付的「处理成功」业务返回码。
	huifuRespCodeSuccess = "00000000"
	// huifuTransStatSuccess 是异步通知里的交易成功状态。
	huifuTransStatSuccess = "S"
	// huifuPreOrderTypePC = H5/PC 预先下单。
	huifuPreOrderTypePC = "1"
)

// errHuifuRejected 表示汇付**明确拒绝**了这笔下单（业务返回码非成功或 HTTP 4xx）。
//
// 只有这种确定性的拒绝才能把本地订单置为 failed；超时、5xx、响应解析失败都属于
// 「结果未知」—— 上游可能已受理并会继续推送通知，把订单置失败会造成钱到了却不入账。
var errHuifuRejected = errors.New("汇付明确拒绝下单")

// 这三项单独抽成变量，方便单测用 httptest 服务器替换（生产永远是上面的官方地址）。
var (
	huifuPreorderURL   = huifuPreorderEndpoint
	huifuQueryOrderURL = huifuQueryOrderEndpoint
	huifuHTTPClient    = &http.Client{Timeout: 20 * time.Second}
)

// huifuNotifyAck 是异步通知的应答体。
//
// 汇付要求「业务处理成功」后回动态 ACK：RECV_ORD_ID_ + 商户请求流水号(req_seq_id)。
// 回固定字符串会让汇付认为通知未被消费而持续重试；处理失败时回 fail 让它继续重试。
func huifuNotifyAck(reqSeqID string) string {
	if strings.TrimSpace(reqSeqID) == "" {
		return "success"
	}
	return "RECV_ORD_ID_" + reqSeqID
}

// huifuAPIRequest 是汇付 V2 请求体：sys_id + product_id + data + sign。
type huifuAPIRequest struct {
	SysID     string            `json:"sys_id"`
	ProductID string            `json:"product_id"`
	Data      map[string]string `json:"data"`
	Sign      string            `json:"sign"`
}

// huifuAPIResponse 是汇付 V2 响应体。
//
// ⚠️ **顶层没有 resp_code/resp_desc**：它们在 data 里面
// （实测响应顶层只有 data 与 sign 两个键）。Data 保留原始字节：验签时要用它的原始形态。
type huifuAPIResponse struct {
	Data json.RawMessage `json:"data"`
	Sign string          `json:"sign"`
}

// huifuPreOrderResult 是预下单成功后我们关心的字段。
type huifuPreOrderResult struct {
	JumpURL    string
	ReqSeqID   string
	PreOrderID string
	HuifuID    string
}

func isHuifuTopUpEnabled() bool {
	// 合规闸门：与 Stripe / Creem / 易支付 / 支付宝保持一致。
	if !isPaymentComplianceConfirmed() {
		return false
	}
	return operation_setting.HuifuEnabled &&
		strings.TrimSpace(operation_setting.HuifuSysID) != "" &&
		strings.TrimSpace(operation_setting.HuifuProductID) != "" &&
		strings.TrimSpace(operation_setting.HuifuProjectID) != "" &&
		strings.TrimSpace(operation_setting.HuifuPrivateKey) != "" &&
		strings.TrimSpace(operation_setting.HuifuPublicKey) != ""
}

// isHuifuNotifyProcessable 判断回调是否还应该处理。
//
// 它**故意**不检查 HuifuEnabled / 合规确认 / 私钥 / 下单凭据：那些开关决定
// 「能不能新下单」，而已经付款成功的订单必须还能入账。把两者绑在一起的结果是：
// 管理员关掉汇付或重配凭据的那一刻，旧订单的钱进了、通知却被拒，只能人工补单。
func isHuifuNotifyProcessable() bool {
	return strings.TrimSpace(operation_setting.HuifuPublicKey) != ""
}

// huifuJSONString 把字符串编码成 JSON 字面量（不转义 HTML 字符与 Unicode），
// 与汇付各语言示例里的 JSON_UNESCAPED_SLASHES|JSON_UNESCAPED_UNICODE 保持一致。
func huifuJSONString(value string) string {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return `""`
	}
	return strings.TrimRight(buf.String(), "\n")
}

// huifuCanonicalJSON 按汇付要求生成待签名字符串：
// 顶层参数名按 ASCII 升序排序（区分大小写），输出紧凑 JSON。
//
// 注意：这里**只排序第一层**。嵌套对象（hosting_data / wx_data 等）在汇付协议里
// 本身就是「JSON 字符串」字段，值原样参与外层排序即可，内部不排序。
func huifuCanonicalJSON(data map[string]string) string {
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var builder strings.Builder
	builder.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(huifuJSONString(key))
		builder.WriteByte(':')
		builder.WriteString(huifuJSONString(data[key]))
	}
	builder.WriteByte('}')
	return builder.String()
}

// huifuCanonicalJSONRawMessage 与 huifuCanonicalJSON 同规则，但值用原始 JSON 片段，
// 用于验签同步返参（data 里可能有数字/布尔等非字符串字段）。
func huifuCanonicalJSONRawMessage(data map[string]json.RawMessage) string {
	keys := make([]string, 0, len(data))
	for key := range data {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var builder strings.Builder
	builder.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(huifuJSONString(key))
		builder.WriteByte(':')
		value := strings.TrimSpace(string(data[key]))
		if value == "" {
			value = "null"
		}
		builder.WriteString(value)
	}
	builder.WriteByte('}')
	return builder.String()
}

// parseHuifuPrivateKey 解析商户 RSA 私钥：接受 base64(PKCS8) / base64(PKCS1) / PEM。
func parseHuifuPrivateKey(value string) (*rsa.PrivateKey, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("汇付商户私钥未配置")
	}
	if block, _ := pem.Decode([]byte(value)); block != nil {
		return parseHuifuPrivateKeyDER(block.Bytes)
	}
	compact := strings.Join(strings.Fields(value), "")
	der, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, fmt.Errorf("汇付商户私钥不是合法 base64: %w", err)
	}
	return parseHuifuPrivateKeyDER(der)
}

func parseHuifuPrivateKeyDER(der []byte) (*rsa.PrivateKey, error) {
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, fmt.Errorf("汇付商户私钥解析失败: %w", err)
	}
	key, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("汇付商户私钥不是 RSA 私钥")
	}
	return key, nil
}

// parseHuifuPublicKey 解析汇付平台公钥：接受 base64(X509) / base64(PKCS1) / PEM。
func parseHuifuPublicKey(value string) (*rsa.PublicKey, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("汇付平台公钥未配置")
	}
	if block, _ := pem.Decode([]byte(value)); block != nil {
		return parseHuifuPublicKeyDER(block.Bytes)
	}
	compact := strings.Join(strings.Fields(value), "")
	der, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, fmt.Errorf("汇付平台公钥不是合法 base64: %w", err)
	}
	return parseHuifuPublicKeyDER(der)
}

func parseHuifuPublicKeyDER(der []byte) (*rsa.PublicKey, error) {
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("汇付平台公钥解析失败: %w", err)
	}
	key, ok := parsed.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("汇付平台公钥不是 RSA 公钥")
	}
	return key, nil
}

// huifuSign 对 data 加签：SHA256WithRSA（PKCS1v15），输出 base64。
func huifuSign(privateKey *rsa.PrivateKey, data map[string]string) (string, error) {
	digest := sha256.Sum256([]byte(huifuCanonicalJSON(data)))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// huifuVerify 用汇付平台公钥验签。payload 是**参与签名的原文**：
// 同步返参传排序后的紧凑 JSON，异步返参传收到的原始 data 文本。
func huifuVerify(publicKey *rsa.PublicKey, payload string, sign string) (bool, error) {
	sign = strings.TrimSpace(sign)
	if sign == "" {
		return false, errors.New("汇付报文缺少签名")
	}
	raw, err := base64.StdEncoding.DecodeString(sign)
	if err != nil {
		return false, fmt.Errorf("汇付签名不是合法 base64: %w", err)
	}
	digest := sha256.Sum256([]byte(payload))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], raw); err != nil {
		return false, err
	}
	return true, nil
}

// huifuNotifyURL 返回异步通知地址。
func huifuNotifyURL() string {
	if value := strings.TrimSpace(operation_setting.HuifuNotifyURL); value != "" {
		return value
	}
	return strings.TrimRight(service.GetCallbackAddress(), "/") + "/api/user/huifu/notify"
}

// huifuReturnURL 返回支付完成后浏览器回跳地址（只做展示，不入账）。
func huifuReturnURL() string {
	if value := strings.TrimSpace(operation_setting.HuifuReturnURL); value != "" {
		return value
	}
	return paymentReturnPath("/console/log")
}

// huifuPreOrder 调用 H5/PC 预下单接口，返回收银台跳转地址。
//
// 同步返参会验签：**返参的 data 需要排序后**再用汇付公钥验签
// （官方规则：同步返参按参数字典顺序排序生成字符串，异步返参不需要排序）。
func huifuPreOrder(data map[string]string) (*huifuPreOrderResult, error) {
	parsed, err := huifuPostSignedRequest(huifuPreorderURL, data)
	if err != nil {
		return nil, err
	}
	return huifuParsePreOrderResponse(*parsed)
}

// huifuParsePreOrderResponse 校验并解析预下单响应。
//
// ⚠️ 汇付的响应**顶层只有 data 与 sign**，`resp_code`/`resp_desc` 在 data 里面；
// 早期实现按顶层读 resp_code，会把成功订单判成失败。
//
// 同步返参按参数字典顺序排序后验签（官方规则；异步返参不排序）。
func huifuParsePreOrderResponse(parsed huifuAPIResponse) (*huifuPreOrderResult, error) {
	if len(parsed.Data) == 0 {
		return nil, errors.New("汇付下单响应缺少 data")
	}
	if err := huifuVerifyResponseSignature(parsed); err != nil {
		return nil, fmt.Errorf("汇付下单响应验签失败: %w", err)
	}

	var preOrderData struct {
		RespCode   string `json:"resp_code"`
		RespDesc   string `json:"resp_desc"`
		JumpURL    string `json:"jump_url"`
		ReqSeqID   string `json:"req_seq_id"`
		PreOrderID string `json:"pre_order_id"`
		HuifuID    string `json:"huifu_id"`
	}
	if err := json.Unmarshal(parsed.Data, &preOrderData); err != nil {
		return nil, fmt.Errorf("汇付下单响应 data 解析失败: %w", err)
	}
	if preOrderData.RespCode != "" && preOrderData.RespCode != huifuRespCodeSuccess {
		return nil, fmt.Errorf("%w：%s %s", errHuifuRejected, preOrderData.RespCode, preOrderData.RespDesc)
	}
	if strings.TrimSpace(preOrderData.JumpURL) == "" {
		return nil, errors.New("汇付下单未返回收银台跳转地址")
	}
	return &huifuPreOrderResult{
		JumpURL:    preOrderData.JumpURL,
		ReqSeqID:   preOrderData.ReqSeqID,
		PreOrderID: preOrderData.PreOrderID,
		HuifuID:    preOrderData.HuifuID,
	}, nil
}

// RequestHuifu 创建待支付订单并拉起汇付收银台。
// 由 /api/user/pay 在 payment_method=huifu 且汇付直连已启用时调用。
func RequestHuifu(c *gin.Context, amount int64, group string) {
	if amount < getMinTopup() {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": fmt.Sprintf("充值数量不能小于 %d", getMinTopup())})
		return
	}
	payMoney := getPayMoney(amount, group)
	if payMoney.LessThan(decimal.NewFromFloat(0.01)) {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "充值金额过低"})
		return
	}

	userID := c.GetInt("id")
	tradeNo := fmt.Sprintf("USR%dHUIFU%s", userID, common.GetRandomString(20))
	topUpAmount := amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		topUpAmount = decimal.NewFromInt(amount).Div(decimal.NewFromFloat(common.QuotaPerUnit)).IntPart()
	}
	topUp := &model.TopUp{
		UserId:          userID,
		Amount:          topUpAmount,
		Money:           payMoneyToFloat(payMoney),
		TradeNo:         tradeNo,
		PaymentMethod:   model.PaymentMethodHuifu,
		PaymentProvider: model.PaymentProviderHuifu,
		CreateTime:      common.GetTimestamp(),
		Status:          common.TopUpStatusPending,
	}
	if err := topUp.Insert(); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付创建充值订单失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}

	hostingData := map[string]string{
		"project_id":    strings.TrimSpace(operation_setting.HuifuProjectID),
		"project_title": "New API 账户充值",
		"callback_url":  huifuReturnURL(),
		"private_info":  tradeNo,
	}
	hostingJSON, err := json.Marshal(hostingData)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付收银台参数组装失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "创建订单失败"})
		return
	}

	data := map[string]string{
		"req_date":       time.Now().Format("20060102"),
		"req_seq_id":     tradeNo,
		"huifu_id":       strings.TrimSpace(operation_setting.HuifuSysID),
		"trans_amt":      payMoney.StringFixed(2),
		"goods_desc":     fmt.Sprintf("New API 账户充值 %d", amount),
		"pre_order_type": huifuPreOrderTypePC,
		"notify_url":     huifuNotifyURL(),
		"hosting_data":   string(hostingJSON),
		"usage_type":     "P",
	}

	result, err := huifuPreOrder(data)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付拉起收银台失败 user_id=%d trade_no=%s error=%q", userID, tradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "拉起汇付收银台失败"})
		return
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("汇付收银台下单成功 user_id=%d trade_no=%s pre_order_id=%s money=%s", userID, tradeNo, result.PreOrderID, payMoney.StringFixed(2)))
	// 自有品牌收银台：前端跳到本站的收银台页面，由本站渲染金额/倒计时/二维码，
	// 汇付只负责收款。二维码内容与入账口径都仍由汇付侧完成，见 topup_huifu_cashier.go。
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{
		"url":         huifuCashierPageURL(tradeNo, result.PreOrderID),
		"trade_no":    tradeNo,
		"pre_order_id": result.PreOrderID,
		"jump_url":    result.JumpURL,
	}})
}

// huifuCashierPageURL 返回本站自有收银台页面地址。
//
// 相对路径：前端拿去做整页跳转，最终落点由浏览器解析成当前站点地址。
func huifuCashierPageURL(tradeNo string, preOrderID string) string {
	return fmt.Sprintf("/pay/huifu?trade_no=%s&pre_order_id=%s", url.QueryEscape(tradeNo), url.QueryEscape(preOrderID))
}

// huifuValidateNotifyMerchant 校验通知确实属于本站商户。
//
// 验签只能证明报文来自汇付，不能证明是打给本站的钱（同一平台公钥覆盖所有商户）。
// 汇付的支付通知里商户号可能出现在 huifu_id 或 sys_id，两个都认，但必须有一个非空
// 且严格等于本站配置 —— 缺失无法证明归属时直接拒（会让汇付重试，留给人工发现配置异常）。
func huifuValidateNotifyMerchant(callback huifuCallbackData) error {
	configuredSysID := strings.TrimSpace(operation_setting.HuifuSysID)
	if configuredSysID == "" {
		return errors.New("本站未配置汇付商户号，无法校验通知归属")
	}
	notifySysID := strings.TrimSpace(callback.HuifuID)
	if notifySysID == "" {
		notifySysID = strings.TrimSpace(callback.SysID)
	}
	if notifySysID == "" {
		return errors.New("汇付通知未携带商户号")
	}
	if notifySysID != configuredSysID {
		return fmt.Errorf("汇付通知商户号不匹配：notify=%q configured=%q", notifySysID, configuredSysID)
	}
	return nil
}

// huifuVerifyResponseSignature 校验收到的同步返参（data + sign）。
//
// 同步返参用**排序后的紧凑 JSON** 作为签名原文（与异步通知相反），所以这里
// 不能直接用原始字节，必须先用 huifuCanonicalJSONRawMessage 归一化。
func huifuVerifyResponseSignature(parsed huifuAPIResponse) error {
	var rawData map[string]json.RawMessage
	if err := json.Unmarshal(parsed.Data, &rawData); err != nil {
		return fmt.Errorf("data 解析失败: %w", err)
	}
	publicKey, err := parseHuifuPublicKey(operation_setting.HuifuPublicKey)
	if err != nil {
		return err
	}
	verified, err := huifuVerify(publicKey, huifuCanonicalJSONRawMessage(rawData), parsed.Sign)
	if err != nil {
		return err
	}
	if !verified {
		return errors.New("签名不匹配")
	}
	return nil
}

// huifuPostSignedRequest 用商户私钥对 data 加签，向汇付 V2 接口投递并返回原始响应。
func huifuPostSignedRequest(endpoint string, data map[string]string) (*huifuAPIResponse, error) {
	privateKey, err := parseHuifuPrivateKey(operation_setting.HuifuPrivateKey)
	if err != nil {
		return nil, err
	}
	sign, err := huifuSign(privateKey, data)
	if err != nil {
		return nil, fmt.Errorf("汇付加签失败: %w", err)
	}
	payload, err := json.Marshal(huifuAPIRequest{
		SysID:     strings.TrimSpace(operation_setting.HuifuSysID),
		ProductID: strings.TrimSpace(operation_setting.HuifuProductID),
		Data:      data,
		Sign:      sign,
	})
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	response, err := huifuHTTPClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("汇付请求失败: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("汇付响应读取失败: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		bodyText := strings.TrimSpace(string(body))
		if response.StatusCode >= 400 && response.StatusCode < 500 {
			return nil, fmt.Errorf("%w: HTTP %d: %s", errHuifuRejected, response.StatusCode, bodyText)
		}
		return nil, fmt.Errorf("汇付 HTTP %d: %s", response.StatusCode, bodyText)
	}

	var parsed huifuAPIResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("汇付响应解析失败: %w", err)
	}
	return &parsed, nil
}

// huifuQueryOrder 主动查询原交易状态（异步通知丢失/延迟时的兜底）。
//
// 返回 trans_stat 与 trans_amt；只有响应验签通过后才采信。
func huifuQueryOrder(originalReqDate string, tradeNo string) (*huifuQueryOrderResult, error) {
	querySeqID := fmt.Sprintf("Q%s%d", common.GetRandomString(6), common.GetTimestamp())
	data := map[string]string{
		"req_date":       time.Now().Format("20060102"),
		"req_seq_id":     querySeqID,
		"huifu_id":       strings.TrimSpace(operation_setting.HuifuSysID),
		"org_req_date":   originalReqDate,
		"org_req_seq_id": tradeNo,
	}
	parsed, err := huifuPostSignedRequest(huifuQueryOrderURL, data)
	if err != nil {
		return nil, err
	}
	if len(parsed.Data) == 0 {
		return nil, errors.New("汇付查单响应缺少 data")
	}
	if err := huifuVerifyResponseSignature(*parsed); err != nil {
		return nil, fmt.Errorf("汇付查单响应验签失败: %w", err)
	}
	var result huifuQueryOrderResult
	if err := json.Unmarshal(parsed.Data, &result); err != nil {
		return nil, fmt.Errorf("汇付查单响应 data 解析失败: %w", err)
	}
	return &result, nil
}

// huifuQueryOrderResult 是查单响应里我们关心的字段。
type huifuQueryOrderResult struct {
	RespCode  string `json:"resp_code"`
	RespDesc  string `json:"resp_desc"`
	TransStat string `json:"trans_stat"`
	TransAmt  string `json:"trans_amt"`
	ReqSeqID  string `json:"req_seq_id"`
	HFSeqID   string `json:"hf_seq_id"`
}

// QueryHuifuTopUp 是充值的查单兜底：本地订单仍 pending 时主动向汇付查询，
// 查到成功就走**同一个** RechargeHuifu 入账（与异步通知谁先到谁入账）。
func QueryHuifuTopUp(c *gin.Context) {
	if strings.TrimSpace(operation_setting.HuifuPublicKey) == "" || strings.TrimSpace(operation_setting.HuifuPrivateKey) == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "汇付直连尚未完成配置"})
		return
	}
	var req struct {
		TradeNo string `json:"trade_no"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.TradeNo) == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	topUp := model.GetTopUpByTradeNo(req.TradeNo)
	if topUp == nil || topUp.UserId != c.GetInt("id") || topUp.PaymentProvider != model.PaymentProviderHuifu {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "订单不存在"})
		return
	}
	if topUp.Status == common.TopUpStatusSuccess {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "paid", "trade_no": topUp.TradeNo}})
		return
	}
	if topUp.Status != common.TopUpStatusPending {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "closed", "trade_no": topUp.TradeNo}})
		return
	}

	result, err := huifuQueryOrder(time.Unix(topUp.CreateTime, 0).Format("20060102"), topUp.TradeNo)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付查单请求失败 trade_no=%s error=%v", topUp.TradeNo, err))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	if result.RespCode != "" && result.RespCode != huifuRespCodeSuccess {
		logger.LogInfo(c.Request.Context(), fmt.Sprintf("汇付查单业务返回非成功 trade_no=%s resp_code=%s resp_desc=%s", topUp.TradeNo, result.RespCode, result.RespDesc))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo, "trans_stat": result.TransStat}})
		return
	}
	if result.TransStat != huifuTransStatSuccess {
		if result.TransStat == "F" {
			c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "failed", "trade_no": topUp.TradeNo}})
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo, "trans_stat": result.TransStat}})
		return
	}

	totalAmount, err := decimal.NewFromString(result.TransAmt)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付查单金额解析失败 trade_no=%s trans_amt=%s", topUp.TradeNo, result.TransAmt))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}

	LockOrder(topUp.TradeNo)
	defer UnlockOrder(topUp.TradeNo)
	if err := model.RechargeHuifu(topUp.TradeNo, totalAmount, c.ClientIP()); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付查单入账失败 trade_no=%s error=%q", topUp.TradeNo, err.Error()))
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "pending", "trade_no": topUp.TradeNo}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{"status": "paid", "trade_no": topUp.TradeNo}})
}

// huifuCallbackData 是异步通知里我们关心的字段。
type huifuCallbackData struct {
	RespCode  string `json:"resp_code"`
	ReqSeqID  string `json:"req_seq_id"`
	ReqDate   string `json:"req_date"`
	HuifuID   string `json:"huifu_id"`
	SysID     string `json:"sys_id"`
	TransAmt  string `json:"trans_amt"`
	TransStat string `json:"trans_stat"`
	TransType string `json:"trans_type"`
	HFSeqID   string `json:"hf_seq_id"`
	FeeAmount string `json:"fee_amount"`
	EndTime   string `json:"end_time"`
}

// HuifuNotify 是汇付异步通知（唯一权威入账入口）。
//
// 验签用**收到的原始 data 文本**：汇付的异步返参不排序，
// 重新序列化会因为空白/键序差异验签失败（钱到了、额度不加）。
func HuifuNotify(c *gin.Context) {
	if !isHuifuNotifyProcessable() {
		c.String(http.StatusOK, "fail")
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调读取失败 error=%v", err))
		c.String(http.StatusOK, "fail")
		return
	}

	sign, rawData, err := huifuExtractCallbackPayload(body, c.Request.Header.Get("Content-Type"))
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调解析失败 error=%v", err))
		c.String(http.StatusOK, "fail")
		return
	}
	if strings.TrimSpace(rawData) == "" {
		logger.LogWarn(c.Request.Context(), "汇付回调缺少 data 字段")
		c.String(http.StatusOK, "fail")
		return
	}

	publicKey, err := parseHuifuPublicKey(operation_setting.HuifuPublicKey)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付回调验签失败：%v", err))
		c.String(http.StatusOK, "fail")
		return
	}
	verified, err := huifuVerify(publicKey, rawData, sign)
	if err != nil || !verified {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调验签失败 error=%v", err))
		c.String(http.StatusOK, "fail")
		return
	}

	var callback huifuCallbackData
	if err := json.Unmarshal([]byte(rawData), &callback); err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调 data 解析失败 error=%v", err))
		c.String(http.StatusOK, "fail")
		return
	}
	if callback.RespCode != "" && callback.RespCode != huifuRespCodeSuccess {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调业务失败 req_seq_id=%s resp_code=%s", callback.ReqSeqID, callback.RespCode))
		c.String(http.StatusOK, huifuNotifyAck(callback.ReqSeqID))
		return
	}
	if callback.TransStat != huifuTransStatSuccess {
		// 交易未成功：不是入账时机，明确应答成功避免汇付无谓重试。
		logger.LogInfo(c.Request.Context(), fmt.Sprintf("汇付回调交易未成功 req_seq_id=%s trans_stat=%s", callback.ReqSeqID, callback.TransStat))
		c.String(http.StatusOK, huifuNotifyAck(callback.ReqSeqID))
		return
	}
	if err := huifuValidateNotifyMerchant(callback); err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调商户校验失败 req_seq_id=%s error=%v", callback.ReqSeqID, err))
		c.String(http.StatusOK, "fail")
		return
	}
	totalAmount, err := decimal.NewFromString(callback.TransAmt)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付回调金额解析失败 req_seq_id=%s trans_amt=%s", callback.ReqSeqID, callback.TransAmt))
		c.String(http.StatusOK, "fail")
		return
	}

	// 进程内按订单号互斥：汇付未收到成功应答会梯度重试，同一订单可能并发到达。
	LockOrder(callback.ReqSeqID)
	defer UnlockOrder(callback.ReqSeqID)
	if err := model.RechargeHuifu(callback.ReqSeqID, totalAmount, c.ClientIP()); err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("汇付回调入账失败 req_seq_id=%s hf_seq_id=%s error=%q", callback.ReqSeqID, callback.HFSeqID, err.Error()))
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, huifuNotifyAck(callback.ReqSeqID))
}

// huifuExtractCallbackPayload 从回调报文里取出签名与被签名的业务数据原文。
//
// 汇付异步通知的表单字段名随接口类型不同（2026-12-11 实测事故）：
// 支付交易类接口用 `resp_data`，商户配置类接口用 `data`；JSON 报文用同名键。
// 两种都要认，且原文必须原样取出（不重新序列化），否则验签必定失败。
func huifuExtractCallbackPayload(body []byte, contentType string) (sign string, rawData string, err error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return "", "", errors.New("空报文")
	}
	if trimmed[0] == '{' {
		var envelope map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &envelope); err != nil {
			return "", "", err
		}
		return huifuRawJSONText(envelope["sign"]), huifuPayloadRawText(envelope), nil
	}
	// 表单提交：字段值本身就是 JSON 字符串。
	values, err := url.ParseQuery(string(trimmed))
	if err != nil {
		return "", "", err
	}
	if data := values.Get("resp_data"); data != "" {
		return values.Get("sign"), data, nil
	}
	return values.Get("sign"), values.Get("data"), nil
}

// huifuPayloadRawText 按优先级取出被签名的业务数据原文：支付通知 resp_data 优先，
// 配置通知 data 兜底。JSON 字符串形式的字段先反转义成原文。
func huifuPayloadRawText(envelope map[string]json.RawMessage) string {
	for _, key := range []string{"resp_data", "data"} {
		if raw, ok := envelope[key]; ok {
			if text := huifuRawJSONText(raw); text != "" {
				return text
			}
		}
	}
	return ""
}

// huifuRawJSONText 把 RawMessage 还原成签名字符串：字符串字段去引号，对象/数组保留原样。
func huifuRawJSONText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	return string(raw)
}
