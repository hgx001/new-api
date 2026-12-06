package setting

import "github.com/QuantumNous/new-api/setting/config"

// 云服务器售卖的总闸门（2026-12-06 起默认关闭）。
//
// 背景：机器不是付款即开，要靠人工排期装机。库存在售罄时，客户在收银台点
// 「支付」只会在几分钟后收到一句「暂未开通」，钱还得退 —— 所以先整体停售：
// 目录与报价照常开放（客户仍能看配置、看价格、找管理员问），只有真正付钱
// 那一步回「暂无此型号服务器可以使用」。
//
// 为什么不按型号逐一开关：停售是库存整体状态，不是某个规格的差异；等有货
// 时一次性恢复才是运营想要的动作。真要按型号放行，改的是 ServerPlans 里的
// 目录本身（下架该档），不是这里。
//
// 默认值为「暂停」：新部署、漏配、option 行被删掉，都应该落到「卖不出去」，
// 而不是悄无声息接下一堆没人能交付的订单。
type ServerPurchaseSetting struct {
	// Paused=true 暂停接单；false 恢复售卖。
	Paused bool `json:"paused"`
}

var serverPurchaseSetting = ServerPurchaseSetting{Paused: true}

func init() {
	// DB 键：server_purchase.paused（系统设置 / model.UpdateOption 都能改，
	// 改完走 handleConfigUpdate 直接更新本结构体指针，不需要重启）。
	config.GlobalConfig.Register("server_purchase", &serverPurchaseSetting)
}

// ServerPurchasePaused 返回当前是否暂停接单。
func ServerPurchasePaused() bool {
	return serverPurchaseSetting.Paused
}

// ServerPurchaseOptionKey 是对外暴露的选项键，供管理端写回。
const ServerPurchaseOptionKey = "server_purchase.paused"
