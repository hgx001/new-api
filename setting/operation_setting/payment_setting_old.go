/**
此文件为旧版支付设置文件，如需增加新的参数、变量等，请在 payment_setting.go 中添加
This file is the old version of the payment settings file. If you need to add new parameters, variables, etc., please add them in payment_setting.go
*/

package operation_setting

import (
	"github.com/QuantumNous/new-api/common"
)

var PayAddress = ""
var CustomCallbackAddress = ""
var EpayId = ""
var EpayKey = ""

// Alipay official computer-website payment configuration.
// Keep disabled until the merchant credentials and callback URL are verified.
var AlipayEnabled = false
var AlipayAppID = ""
var AlipayPrivateKey = ""
var AlipayPublicKey = ""
var AlipayProduction = true
var AlipayNotifyURL = ""
var AlipayReturnURL = ""

// 微信支付（API v3，Native 扫码）官方直连配置。
//
// 与支付宝直连同构，也放在这个旧版文件里：两者都是「凭据型直连通道」，
// 靠 model/option.go 的 option key（WechatPayXxx）读写，与支付宝那批字段
// 同生命周期。config 体系（payment_setting.*）只放合规与金额档位。
//
// 开通前必须齐全：mchid + APIv3 密钥（32 字节）+ 商户证书序列号 +
// 商户私钥 + 微信支付公钥（或平台证书），缺一项 isWechatPayTopUpEnabled() 返回 false。
var WechatPayEnabled = false
var WechatPayAppID = ""
var WechatPayMchID = ""
var WechatPayAPIv3Key = ""
var WechatPaySerialNo = ""
var WechatPayPrivateKey = ""

// WechatPayPlatformPublicKey 既接受「微信支付公钥」PEM，也接受「平台证书」PEM。
// 2024 年后的新商户默认发公钥（公钥ID 形如 PUB_KEY_ID_xxx），老商户是平台证书。
var WechatPayPlatformPublicKey = ""
var WechatPayNotifyURL = ""

// 汇付斗拱「统一收银台」（PC 收银台）直连配置。
//
// 与支付宝/微信同构：都是「凭据型直连通道」，靠 model/option.go 的 option key
// （HuifuXxx）读写，与支付宝那批字段同生命周期。
//
// 开通前必须齐全（缺一项 isHuifuTopUpEnabled() 返回 false，前台不展示该方式）：
//
//	HuifuSysID      商户号（huifu_id / sys_id），如 6666000263717032
//	HuifuProductID  汇付分配的产品号（如 YYZY）
//	HuifuProjectID  收银台项目号（斗拱控台：方案 → 统一收银台 → 项目管理 → H5/PC 收银台）
//	HuifuPrivateKey 商户 RSA 私钥（base64 PKCS8，也接受 PKCS1/PEM）
//	HuifuPublicKey  汇付平台公钥（base64 X509，也接受 PKCS1/PEM）——用于验签异步通知
//
// ⚠️ 汇付 V2 的加签/验签规则（paas.huifu.com/docs/start/#/api_v2jqyq）：
//
//	只对 body.data 加签；data 顶层参数名按 ASCII 升序排序后序列化成紧凑 JSON；
//	嵌套对象（hosting_data 等）本身是 JSON 字符串，不参与内部排序；
//	算法是 SHA256WithRSA（PKCS1v15）。**同步返参要排序后再验签，异步返参不排序**
//	——异步通知必须用收到的原始 data 文本验签，重新序列化会因空白/键序差异验签失败。
var HuifuEnabled = false
var HuifuSysID = ""
var HuifuProductID = ""
var HuifuProjectID = ""
var HuifuPrivateKey = ""
var HuifuPublicKey = ""
var HuifuNotifyURL = ""
var HuifuReturnURL = ""

var Price = 7.3
var MinTopUp = 1
var USDExchangeRate = 7.3

var PayMethods = []map[string]string{
	{
		"name": "支付宝",
		"icon": "SiAlipay",
		"type": "alipay",
	},
	{
		"name": "微信",
		"icon": "SiWechat",
		"type": "wxpay",
	},
	{
		"name":      "自定义1",
		"icon":      "LuCreditCard",
		"type":      "custom1",
		"min_topup": "50",
	},
}

func UpdatePayMethodsByJsonString(jsonString string) error {
	PayMethods = make([]map[string]string, 0)
	return common.Unmarshal([]byte(jsonString), &PayMethods)
}

func PayMethods2JsonString() string {
	jsonBytes, err := common.Marshal(PayMethods)
	if err != nil {
		return "[]"
	}
	return string(jsonBytes)
}

func ContainsPayMethod(method string) bool {
	for _, payMethod := range PayMethods {
		if payMethod["type"] == method {
			return true
		}
	}
	return false
}
