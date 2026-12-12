package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

// 自有品牌收银台（汇付斗拱托管支付的「前端自绘」模式）。
//
// 背景：汇付的 `api.huifu.com/hostingh5/...` 收银台页面由汇付托管，商户改不了它的
// 样式 —— logo/品牌色只能在斗拱控制台改，布局动不了。要做一个自己说了算的收银台，
// 就得由本站自己渲染界面，二维码内容从汇付取。
//
// 两条链路，职责必须分清：
//  1. 已签名开放平台接口（v2）：预下单 preorder、查单 queryorderinfo —— 已有实现。
//  2. 托管支付页内部接口（hostingpay）：取收银台展示信息 —— 本文实现。
//
// ⚠️ 第 2 条链路与第 1 条的**关键差别**：
//   - hostingpay 的 querypreorder **不验签**，它靠商户号 + pre_order_id 定位交易；
//     它的响应同样不验签，因此**绝不能拿它做入账依据**。
//   - hostingpay 只负责「展示」：金额、倒计时、二维码内容。**入账仍然只认**
//     已验签的异步通知（HuifuNotify）与已验签的主动查单（QueryHuifuTopUp）。
//
// 换句话说：hostingpay 是「读界面数据的接口」，v2 才是「能改钱的接口」。
// 这条边界一旦模糊，就会出现「钱没到账但被标记成功」或反过来的事故。
const (
	// huifuHostingBaseURL 是托管收银台内部接口的根路径。
	huifuHostingBaseURL = "https://api.huifu.com/trade/hostingpay"
	// huifuHostingPreorderPath 取预下单信息（金额、倒计时、商品名、商户名）。
	huifuHostingPreorderPath = "/hosting/querypreorder"
	// huifuCashierPageOrigin 是汇付托管收银台网页的 origin。
	//
	// 微信扫码用的二维码内容就是这个 origin 下的收银台地址（见下方说明）。
	huifuCashierPageOrigin = "https://api.huifu.com/hostingh5/"
)

// huifuHostingClient 单独一个 client：hostingpay 接口不走签名网关，
// 但仍要设超时，避免收银台页面被上游拖死。
var huifuHostingClient = &http.Client{Timeout: 20 * time.Second}

// huifuHostingResponse 是 hostingpay 接口的响应外层。
//
// 注意：与 v2 不同，这里**没有 sign 字段**，也不验签。
type huifuHostingResponse struct {
	Data json.RawMessage `json:"data"`
}

// huifuHostingPreOrder 是 querypreorder 的响应字段（我们关心的部分）。
type huifuHostingPreOrder struct {
	RespCode     string `json:"resp_code"`
	RespDesc     string `json:"resp_desc"`
	PreOrderID   string `json:"pre_order_id"`
	ReqSeqID     string `json:"req_seq_id"`
	ReqDate      string `json:"req_date"`
	HuifuID      string `json:"huifu_id"`
	TransAmt     string `json:"trans_amt"`
	GoodsDesc    string `json:"goods_desc"`
	MerShortName string `json:"mer_short_name"`
	TimeExpire   string `json:"time_expire"`
	CurrentTime  string `json:"current_time"`
	NotifyURL    string `json:"notify_url"`
	JumpURL      string `json:"jump_url"`
}

// huifuHostingRequest 发一个 hostingpay 请求。
func huifuHostingRequest(path string, payload map[string]any) (*huifuHostingResponse, error) {
	body, err := json.Marshal(map[string]any{"data": payload})
	if err != nil {
		return nil, fmt.Errorf("汇付收银台请求组装失败: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, huifuHostingBaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := huifuHostingClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("汇付收银台请求失败: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("汇付收银台响应读取失败: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("汇付收银台 HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed huifuHostingResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("汇付收银台响应解析失败: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, errors.New("汇付收银台响应缺少 data")
	}
	return &parsed, nil
}

// huifuCashierPreOrder 取收银台展示信息（金额、倒计时、商品名、商户名）。
//
// 这个接口不验签，只用于展示；调用方必须自己核对返回的 req_seq_id 是否等于本单。
func huifuCashierPreOrder(preOrderID string) (*huifuHostingPreOrder, error) {
	parsed, err := huifuHostingRequest(huifuHostingPreorderPath, map[string]any{
		"pre_order_id": preOrderID,
	})
	if err != nil {
		return nil, err
	}
	var result huifuHostingPreOrder
	if err := json.Unmarshal(parsed.Data, &result); err != nil {
		return nil, fmt.Errorf("汇付收银台预下单信息解析失败: %w", err)
	}
	if result.RespCode != "" && result.RespCode != huifuRespCodeSuccess {
		return nil, fmt.Errorf("汇付收银台预下单查询失败: %s %s", result.RespCode, result.RespDesc)
	}
	return &result, nil
}

// huifuCashierQRContent 拼微信扫码用的二维码内容（汇付自己的收银台地址）。
//
// 为什么微信不能用「服务端直接拿二维码」：
//
//	汇付托管支付的微信通道只有 T_JSAPI（微信 JSAPI），而 JSAPI 必须带用户的
//	openId —— openId 只在微信客户端内才有。实测服务端调 hostingpay 建 T_JSAPI
//	支付会返回「openId和subOpenId不能都为空」。
//
// 所以微信扫码的正确做法与汇付官方 PC 收银台**完全一致**：二维码内容是汇付自己的
// 收银台地址（source=pc & order_id & jump_id & huifu_id & req_date & c）。
// 用户用微信扫一扫打开它 → 微信客户端内带 openId → 汇付完成 JSAPI 支付。
//
// 参数与汇付收银台内部拼法保持一致，c（部署标识）直接取自预下单返回的 jump_url，
// 不要自己拼 —— 拼错会让汇付走错环境。
func huifuCashierQRContent(preOrder *huifuHostingPreOrder, tradeNo string) (string, error) {
	if strings.TrimSpace(preOrder.PreOrderID) == "" {
		return "", errors.New("汇付收银台缺少 pre_order_id")
	}

	// 优先从预下单返回的 jump_url **派生**：那是汇付自己给的地址，参数最全。
	// 汇付官方 PC 收银台的地址里除 jump_id/huifu_id/c 外还带 bank_switch 等参数，
	// 漏抄一个会让汇付把 bank_switch 拼成 undefined（实测确实如此）。
	// 但 origin 仍固定用本站写死的汇付地址 —— 只取参数，不取来源地址。
	values := url.Values{}
	if parsed, err := url.Parse(preOrder.JumpURL); err == nil && parsed.Host == "api.huifu.com" {
		for key, list := range parsed.Query() {
			values[key] = list
		}
	}

	values.Set("source", "pc")
	values.Set("order_id", tradeNo)
	values.Set("jump_id", preOrder.PreOrderID)
	values.Set("huifu_id", preOrder.HuifuID)
	values.Set("req_date", preOrder.ReqDate)
	// c 参数带部署标识；从预下单返回的 jump_url 里取原值。
	if cloudFlag := huifuCashierCloudFlag(preOrder.JumpURL); cloudFlag != "" {
		values.Set("c", cloudFlag)
	}
	return huifuCashierPageOrigin + "?" + values.Encode(), nil
}

// huifuCashierCloudFlag 从汇付返回的收银台地址里取出部署标识（c 参数）。
func huifuCashierCloudFlag(jumpURL string) string {
	parsed, err := url.Parse(jumpURL)
	if err != nil {
		return ""
	}
	return parsed.Query().Get("c")
}

// huifuCashierRemainingSeconds 算收银台剩余支付时间（秒）。
//
// current_time 与 time_expire 都是汇付给的时间串（同一时区），直接相减即可；
// 不依赖服务器本地时区，避免部署到不同时区时算错。
func huifuCashierRemainingSeconds(preOrder *huifuHostingPreOrder) int64 {
	expire, err := time.ParseInLocation("20060102150405", preOrder.TimeExpire, time.UTC)
	if err != nil {
		return 0
	}
	current, err := time.ParseInLocation("20060102150405", preOrder.CurrentTime, time.UTC)
	if err != nil {
		return 0
	}
	remaining := int64(expire.Sub(current).Seconds())
	if remaining < 0 {
		return 0
	}
	return remaining
}

// loadHuifuCashierOrder 按 trade_no 取订单并校验归属。
//
// pre_order_id 不在本地库里（汇付只在跳转地址里给），所以由前端回传；
// 后端在这里做两件事：确认订单属于当前用户、确认订单确实是汇付渠道。
// 另外还会在拿到汇付数据后二次核对 req_seq_id，防止前端传了别人的 pre_order_id。
func loadHuifuCashierOrder(tradeNo string, userID int) (*model.TopUp, error) {
	topUp := model.GetTopUpByTradeNo(tradeNo)
	if topUp == nil {
		return nil, errors.New("订单不存在")
	}
	if topUp.UserId != userID {
		return nil, errors.New("订单不存在")
	}
	if topUp.PaymentProvider != model.PaymentProviderHuifu {
		return nil, errors.New("订单不存在")
	}
	return topUp, nil
}

// HuifuCashierInfo 返回自有收银台的展示信息。
//
// 供收银台页面渲染：金额、倒计时、商品名、收款商户、订单号、二维码内容。
// 这个接口只读，不改订单状态，也**不参与入账**。
func HuifuCashierInfo(c *gin.Context) {
	tradeNo := strings.TrimSpace(c.Query("trade_no"))
	preOrderID := strings.TrimSpace(c.Query("pre_order_id"))
	if tradeNo == "" || preOrderID == "" {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	topUp, err := loadHuifuCashierOrder(tradeNo, c.GetInt("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "订单不存在"})
		return
	}
	// 已支付或已关闭的订单直接告诉前端状态，不再去汇付拉展示信息。
	//
	// 金额用**本地订单**的 money（这是实际付掉的数，也是入账依据），不能空着 ——
	// 支付成功的页面上金额显示「--」很奇怪。
	if topUp.Status == common.TopUpStatusSuccess {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{
			"trade_no": topUp.TradeNo,
			"amount":   strconv.FormatFloat(topUp.Money, 'f', 2, 64),
			"status":   string(topUp.Status),
		}})
		return
	}
	if topUp.Status != common.TopUpStatusPending {
		c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{
			"trade_no": topUp.TradeNo,
			"amount":   strconv.FormatFloat(topUp.Money, 'f', 2, 64),
			"status":   string(topUp.Status),
		}})
		return
	}
	preOrder, err := huifuCashierPreOrder(preOrderID)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付收银台信息查询失败 trade_no=%s error=%v", tradeNo, err))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "获取收银台信息失败"})
		return
	}
	// 二次校验：汇付返回的流水号必须与本地订单一致，防止前端传了别人的 pre_order_id。
	if preOrder.ReqSeqID != topUp.TradeNo {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付收银台流水号不匹配 trade_no=%s remote_seq=%s", tradeNo, preOrder.ReqSeqID))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "订单信息不匹配"})
		return
	}
	// 再校验一次商户号，避免拿到别家商户的预下单信息。
	if sysID := strings.TrimSpace(operation_setting.HuifuSysID); sysID != "" && preOrder.HuifuID != "" && preOrder.HuifuID != sysID {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付收银台商户号不匹配 trade_no=%s remote_sys=%s", tradeNo, preOrder.HuifuID))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "订单信息不匹配"})
		return
	}
	qrContent, err := huifuCashierQRContent(preOrder, topUp.TradeNo)
	if err != nil {
		logger.LogWarn(c.Request.Context(), fmt.Sprintf("汇付收银台二维码内容生成失败 trade_no=%s error=%v", tradeNo, err))
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "获取支付二维码失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": gin.H{
		"trade_no":           topUp.TradeNo,
		"pre_order_id":       preOrderID,
		"req_date":           preOrder.ReqDate,
		"amount":             preOrder.TransAmt,
		"goods_desc":         preOrder.GoodsDesc,
		"merchant_name":      preOrder.MerShortName,
		"remaining_seconds":  huifuCashierRemainingSeconds(preOrder),
		"time_expire":        preOrder.TimeExpire,
		"current_time":       preOrder.CurrentTime,
		"qr_content":        qrContent,
		"status":            string(topUp.Status),
	}})
}
