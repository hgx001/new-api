package seedanceroute_setting

// Seedance 2.6 flash **聚合商品**（2026-12-23 接入，2026-12-28 主力切有赞）。
//
// 一个对客名字 `seedance-2.6-flash`，按分辨率分派到两条执行链路：
//
//	720P / 1080P → 有赞 z-seedance-2.6（上游 o-seedance-2.6-flash，
//	              上游 ¥0.079/秒 720p、¥0.354/秒 1080p，参考视频秒数并入）
//	480P / 未指定 → MegaAI seedance-2.6-flash-m1（上游现价 480p ¥0.06/秒，
//	              有赞没有 480p 档）
//
// 主力切有赞后**不再做二次兜底**（原 m3 兜底已移除）：失败即把原错误还给客户，
// 避免同一请求在两家上游重复受理/计费。
//
// 对客定价不变：480p ¥0.14/秒、720p ¥0.21（带参考 ¥0.37）、1080p ¥0.45（带参考 ¥0.83）；
// 计费秒数含参考视频总时长，与有赞 z-seedance-2.6 与 m1 的上游口径一致。
//
// ⚠️ 硬约束：
//  1. 有赞映射由 youzanwan3 adaptor 的 upstreamModelFor 负责，渠道 model_mapping 留空 {}，
//     不要配重复映射。
//  2. MegaAI 适配器必须把聚合名显式映射到 m1 —— 上游自己也有一个同名更贵的
//     `seedance-2.6-flash`（0.1852/秒），按恒等映射发出去等于白烧差价。
//  3. 计费原点必须是客户请求的源模型 seedance-2.6-flash（中间件改派带 RouteOriginModel）。
const (
	// Seedance26FlashModel 是聚合商品的对外名。
	Seedance26FlashModel = "seedance-2.6-flash"

	// Seedance26FlashM1Model 是 480P 执行档（对外名 = 上游名，自带 480p 档）。
	//
	// 与 megabyai.Seedance26FlashM1Model 同值（setting 不能 import relay，单测锁住）。
	Seedance26FlashM1Model = "seedance-2.6-flash-m1"

	// Seedance26FlashYouzanPrimaryModel 是 720P/1080P 的主力执行模型（有赞 ch17）。
	// 上游真名 o-seedance-2.6-flash 由 youzanwan3 adaptor 负责映射，对客不可见。
	Seedance26FlashYouzanPrimaryModel = "z-seedance-2.6"

	// Seedance26FlashYouzanPromoModel 是有赞 ch17 的 720P 特惠兜底档
	// （2026-12-29：上游目录实有同名 ID，仅 720P；主链路 z-seedance-2.6
	// 明确提交失败时按 720P 兜底一次，再失败才落 MegaAI m1）。
	Seedance26FlashYouzanPromoModel = "z-seedance-2.6-flash-720p-promo"
)
