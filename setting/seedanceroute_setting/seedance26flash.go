package seedanceroute_setting

// Seedance 2.6 flash **聚合商品**（2026-12-23 用户口径）。
//
// 一个对客名字 `seedance-2.6-flash`，背后两条执行链路（同一上游 MegaAI 的 2.6 flash 档）：
//
//	优先（便宜） seedance-2.6-flash-m1：上游 480p 0.09 / 720p 0.15 / 1080p 0.40 元每秒
//	兜底（贵）   seedance-2.6-m3（上游真名 seedance-2.6-flash-m3）：
//	             720p 0.16（带参考 0.32）/ 1080p 0.40（带参考 0.78）
//
// 为什么「优先价格低」在这里等价于「恒先发 m1」：每一档 m1 都不比 m3 贵
// （720p 0.15 < 0.16；1080p 两者无参考同价，但 m3 带参考视频会翻倍），
// 而且 m1 多支持 480p。
//
// **对客定价按贵的那个（m3）**：720p ¥0.21（带参考 ¥0.37）、1080p ¥0.45（带参考 ¥0.83）；
// 480p 只有 m1 能跑，沿用 m1 的 ¥0.14。所以走 m1 时毛利更高，走 m3 兜底也不亏。
//
// ⚠️ 三条硬约束：
//  1. 适配器必须把聚合名显式映射到 m1 —— 上游自己也有一个同名更贵的
//     `seedance-2.6-flash`（0.1852/秒），按恒等映射发出去等于白烧差价。
//  2. 兜底只对「确定未受理」的错误生效，且 **480p 请求不兜底**（m3 没有 480p 档）。
//  3. 计费口径跟 m1 走（参考视频总时长并入计费秒数），不能只算输出秒 ——
//     m1 的实际成本 = (生成 + 参考视频) × 0.15，只收生成秒会在长参考视频的单上倒挂。
const (
	// Seedance26FlashModel 是聚合商品的对外名。
	Seedance26FlashModel = "seedance-2.6-flash"

	// Seedance26FlashM1Model 是优先执行档（对外名 = 上游名，自带 480p 档）。
	//
	// 与 megabyai.Seedance26FlashM1Model 同值（setting 不能 import relay，单测锁住）。
	Seedance26FlashM1Model = "seedance-2.6-flash-m1"

	// Seedance26FlashM3FallbackModel 是兜底目标 —— 用**对外公开名**
	// `seedance-2.6-m3`（不是上游真名 seedance-2.6-flash-m3：那个名字在我们库里
	// 没有渠道，重提会 503）。与 megabyai.Seedance26M3Model 同值。
	Seedance26FlashM3FallbackModel = "seedance-2.6-m3"
)
