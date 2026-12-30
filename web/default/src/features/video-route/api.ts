/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { api } from '@/lib/api'

/**
 * 视频条件路由（跨模型改派）的策略快照。
 *
 * 字段与后端 controller.doubaoRouteAdminState 一一对应。注意 `pause_source`：
 * 运营需要区分「额度用完自动停的」和「人为停的」—— 前者到点自己恢复，
 * 后者不会，混在一起会让人误判。
 */
/**
 * 单个源模型的改派开关。
 *
 * 促销族两个成员的经营口径不同：母本按秒（改派豆包赚差价）、活动版按次
 * （改派豆包每单倒贴）。全局暂停一停就是两个一起停，所以运营需要一个
 * 只作用于单个模型的开关。
 */
export type VideoRouteSourceSwitch = {
  source_model: string
  seconds_rule_enabled: boolean
  target_model: string
}

export type VideoRoutePolicy = {
  paused: boolean
  paused_until: number
  paused_until_text: string
  pause_source: '' | 'manual' | 'auto'
  pause_reason: string
  seconds_rule_enabled: boolean
  ratio_rule_enabled: boolean
  frames_rule_enabled: boolean
  source_switches: VideoRouteSourceSwitch[]
  source_model: string
  target_model: string
  trigger_seconds: number
  ratio_target_model: string
  trigger_ratio: string
  frames_target_model: string
  /**
   * 规则六（短时长分流 → 心笔内链）的全局链路开关。
   * true = 短请求改派 short_target_model；false = 不路由，走原链路。
   * 与豆包链路开关同款语义，但没有自动恢复时间（心笔没有日额度）。
   */
  short_link_enabled: boolean
  /** 规则六的目标模型（心笔内链）。空 = 规则六未配置。 */
  short_target_model: string
  /** 规则六的时长阈值（秒），≤ 该值命中。 */
  short_trigger_seconds: number
  /**
   * 规则六的「有赞标准版兜底」开关（2026-11-14）。
   * true = 心笔接不住时短请求改派 short_youzan_target_model；
   * false（默认）= 不兜底。心笔开关优先，两个都关闭走原链路。
   */
  short_youzan_enabled: boolean
  /** 有赞兜底的目标模型（有赞标准版 wan3.0-video）。 */
  short_youzan_target_model: string
  /**
   * 规则六的**第三条分支**（CapCut 出口 cp-seedance-2.5flash）的开关。
   *
   * ⚠️ 三条短时长分支**同时只能有一条生效**：心笔内链 / 有赞标准版 /
   * CapCut 满血档。打开本条会自动关掉另外两条（后端写入口保证），
   * 读侧还有一层按「心笔 > 有赞 > CapCut」的优先级兜底。
   */
  short_capcut_enabled: boolean
  /** CapCut 满血档的目标模型。 */
  short_capcut_target_model: string
  /**
   * 两个短时长出口的**分界线**（秒，后端给值，默认 10）。
   *
   * < 该值 → CapCut 满血档；≥ 该值（且 ≤ short_trigger_seconds）→ 有赞标准版。
   * 卡片文案必须写出这条分界，否则运营看到两个按钮都亮着，会以为
   * 两个开关在跑同一批请求。
   *
   * 可选：老版本后端没有该字段时前端回退到 10（见两个短时长卡片的取值）。
   */
  short_capcut_min_seconds?: number
  /**
   * 当前生效的短时长分支（读侧优先级兜底后的结果）。
   * 空串 = 三条都没开 = 短请求走原链路。
   */
  short_active_target: string
  /** 配置上开着的短时长分支列表（按优先级排序）。 */
  short_active_targets: string[]

  /**
   * 促销族「自营短档」开关（2026-11-23）：≤15 秒且 9:16 的请求改派
   * sd-seedance-2.0fast（漫屋 ch20，固定 720p/9:16）。
   * false（默认）= 这类请求走豆包 Fast（seedance-2-0-fast）。
   */
  promo_short_own_enabled?: boolean
  /** 自营短档的目标模型（sd-seedance-2.0fast 快档 / sd-seedance-2.0 标准档）。 */
  promo_short_own_model?: string
  /** 自营短档的触发比例（9:16）；非该比例不走自营档。 */
  promo_short_own_ratio?: string
  /**
   * 自营短档的参考图上限（张，默认 9）。
   *
   * 与模型广场描述同源（官网 Video 档上限 9 张）；前端不写死数字。
   */
  promo_short_own_max_images?: number
  /** 自营短档的一句话状态文案（后端给，与开关行为同源）。 */
  promo_short_own_note?: string
  /**
   * 促销族「满血档」开关（2026-11-25）：≤15 秒的短请求改派 seedance-2-0
   * （豆包官网标准版，固定 720p，4–15 秒）。
   *
   * ⚠️ 与自营短档**三选一互斥**：最多勾一个（勾一个自动关另一个），
   * 都不勾 → 豆包 Fast（seedance-2-0-fast）。
   */
  promo_short_full_enabled?: boolean
  /** 满血档的目标模型（seedance-2-0）。 */
  promo_short_full_model?: string
  /** 满血档的时长下界（秒，标准版 4 秒起）。 */
  promo_short_full_min_seconds?: number
  /** 满血档的时长上界（秒，标准版只到 15 秒）。 */
  promo_short_full_max_seconds?: number
  /** 满血档的一句话状态文案（后端给，与开关行为同源）。 */
  promo_short_full_note?: string
  /**
   * sd-seedance-2.0fast 手动改派开关（2026-12-19）：总开关。
   *
   * 打开：`sd-seedance-2.0fast` 的请求默认改派到 tiktok_fast_reroute_target；
   * 关闭（默认）：留在原链路；请求级 route_target 也不生效。
   * 计费仍按源档（sd-seedance-2.0fast）。
   */
  tiktok_fast_reroute_enabled?: boolean
  /** 默认改派目标：sd-seedance-2.0（标准档）或 sd-seedance-2.0mini（豆包 2.0 Mini）。 */
  tiktok_fast_reroute_target?: string
  /** 源模型（sd-seedance-2.0fast），后端给值，前端不写死。 */
  tiktok_fast_reroute_source?: string
  /** 可选目标集合（后端给值，前端不维护平行枚举）。 */
  tiktok_fast_reroute_targets?: string[]
  /** 一句话状态文案（后端给，与开关行为同源）。 */
  tiktok_fast_reroute_note?: string
  /** 请求级覆盖字段名（默认 route_target，写在 metadata 或顶层）。 */
  tiktok_fast_reroute_request_field?: string
  /**
   * seedance2.5-特惠「手动优先路由」（2026-12-25）：独立开关与目标。
   *
   * 打开后 2.5 特惠优先走 promo25_manual_target（排在自动规则与常驻改派之前）；
   * 目标接不住的请求自动回落常规路由，计费仍按 seedance2.5-特惠。
   */
  promo25_manual_enabled?: boolean
  /** 默认优先目标（3 个白名单之一，默认 seedance-2.6-flash-m1；含源模型自身 = 留原链路）。 */
  promo25_manual_target?: string
  /** 源模型（seedance2.5-特惠）。 */
  promo25_manual_source?: string
  /** 可选目标白名单（后端给值，前端不维护平行枚举）。 */
  promo25_manual_targets?: string[]
  /** 当前常驻模型（关闭手动优先时的兜底去向，仅展示用）。 */
  promo25_manual_resident_model?: string
  /** 一句话状态文案（后端给）。 */
  promo25_manual_note?: string
  /** 请求级覆盖字段名（route_target）。 */
  promo25_manual_request_field?: string
  /**
   * seedance-2.0fast 的「豆包优先」开关（2026-12-22）。
   *
   * true（默认）：豆包官网 Fast 优先，提交失败（确定未受理）兜底一次 m1；
   * false：直走 m1，豆包一个请求都不发（成本/稳定性应急开关）。
   * 两条链路同价同档（480p ¥0.11 / 720p ¥0.18 元每秒），对客账单不变。
   */
  seedance_20_fast_doubao_enabled?: boolean
  /** 对客公开名（seedance-2.0fast，2026-12-22 由 seedance-2-0-fast 改名）。 */
  seedance_20_fast_model?: string
  /** 兜底执行模型（seedance-2.0-fast-m1，MegaAI 渠道）。 */
  seedance_20_fast_m1_model?: string
  /**
   * seedance-2-0（2.0 标准版）的同一套开关（2026-12-22「同样的」）。
   *
   * true（默认）：豆包官网标准版优先，提交失败兜底一次 seedance-2.0-m1；
   * false：直走 m1。与 fast 档开关**互相独立**（两档成本不同）。
   * 对客价：480p ¥0.13 / 720p ¥0.25 元每秒。
   */
  seedance_20_std_doubao_enabled?: boolean
  /** 标准版对客公开名（seedance-2-0）。 */
  seedance_20_std_model?: string
  /** 标准版兜底执行模型（seedance-2.0-m1）。 */
  seedance_20_std_m1_model?: string
  /**
   * seedance-2.6-flash 的「有赞优先 / 关掉留 MegaAI m1」开关（2026-12-29）。
   *
   * true（默认）：720P/1080P 走有赞 z-seedance-2.6；明确提交失败时
   * 720P 先兜底有赞特惠档 z-seedance-2.6-flash-720p-promo，再兜底 MegaAI m1。
   * false（或目标选 m1）：720P/1080P 也直走 MegaAI m1，有赞一个请求都不发。
   * 计费与展示恒按 seedance-2.6-flash。
   */
  seedance_26_flash_youzan_enabled?: boolean
  /** 当前主执行目标（有赞主力 / 有赞 720P 特惠 / MegaAI m1）。 */
  seedance_26_flash_youzan_target?: string
  /** 可选目标白名单（后端给值）。 */
  seedance_26_flash_youzan_targets?: string[]
  /** 对客公开名（seedance-2.6-flash）。 */
  seedance_26_flash_model?: string
  /** 有赞主力执行模型（z-seedance-2.6）。 */
  seedance_26_flash_youzan_model?: string
  /** MegaAI 执行模型（seedance-2.6-flash-m1）。 */
  seedance_26_flash_m1_model?: string
  /**
   * 规则一对主源模型的时长下界（秒，0 = 不设下界）。
   *
   * 2026-11-23 起促销族母本改为「> 15 秒才改派豆包」，
   * 豆包链路的文案必须用这个值，否则会写成「不带参考音视频全量改派」。
   */
  seconds_trigger_seconds?: number
  /**
   * 规则七（电商/产品推荐内容 → 有赞优先，接不住才 CapCut）的总开关。
   *
   * 打开：提示词命中电商/产品推荐关键词（或勾选的参数条件命中）的请求
   * **留在常驻有赞链路**（10–29 秒走标准版、30 秒由 adaptor 映射 prime）；
   * 只有有赞物理接不住的（<10 秒 / 带参考音视频）才改派 cp-seedance-2.5flash。
   * 关闭（默认）：这类请求按原规则走。
   *
   * ⚠️ 带参考音视频的请求会改派 CapCut —— 有赞上游只收参考图。
   */
  ecommerce_enabled: boolean
  /** 规则七的兜底目标模型（默认 cp-seedance-2.5flash，有赞接不住时才用）。 */
  ecommerce_target_model: string
  /** 是否勾选「9:16 比例」入口。 */
  ecommerce_ratio_condition: boolean
  /** 是否勾选「时长超过阈值」入口。 */
  ecommerce_seconds_condition: boolean
  /** 「时长条件」的阈值（秒），**超过**该值命中。 */
  ecommerce_trigger_seconds: number
  /**
   * 「万相官网 → 客美 tj」手动换货开关（2026-11-19）。
   *
   * 打开：`wan3_guanwang_tj_source_model`（wan3.0-video-官网）的请求
   * 内部改名为 `wan3_guanwang_tj_target_model`（wan3.0-video-tj，渠道 32
   * 客美 Kemeitv）执行，计费仍按客户请求的官网模型；
   * 关闭（默认）：留在官网渠道。
   *
   * ⚠️ 与上面那批促销族规则**不同商品、不同源模型**，也不依赖
   * `enabled`（规则总开关）—— 两个按钮互不连坐。
   */
  wan3_guanwang_tj_enabled: boolean
  /** 换货开关的源模型（客户请求的那个名字）。 */
  wan3_guanwang_tj_source_model: string
  /** 换货开关的目标模型（实际执行的渠道上的那个名字）。 */
  wan3_guanwang_tj_target_model: string
  /**
   * 「万相官网 → wan3-新大陆」手动换货开关（2026-11-27）。
   *
   * 打开：`wan3_guanwang_xindalu_source_model`（wan3.0-video-官网）的请求
   * 内部改名为 `wan3_guanwang_xindalu_target_model`（wan3-新大陆，渠道 34
   * 二春 Erchun，上游 Wan3.0 新线路）执行，计费仍按客户请求的官网模型；
   * 关闭（默认）：留在官网渠道。
   *
   * ⚠️ 与上面的客美开关**互斥**：两者都表达「官网商品由谁跑」，
   * 打开任一都会自动关掉另一个。
   */
  wan3_guanwang_xindalu_enabled?: boolean
  /** 换货开关的源模型（客户请求的那个名字）。 */
  wan3_guanwang_xindalu_source_model?: string
  /** 换货开关的目标模型（实际执行的渠道上的那个名字）。 */
  wan3_guanwang_xindalu_target_model?: string
  /**
   * 「hk-wan3 → 客美 tj」手动换货开关（2026-11-22）。
   *
   * 打开：`wan3_hk_wan3_tj_source_model`（hk-wan3）的请求（不带参考视频）
   * 内部改名为 `wan3_hk_wan3_tj_target_model`（wan3.0-video-tj，渠道 32
   * 客美 Kemeitv）执行，计费仍按客户请求的 hk-wan3；
   * 关闭（默认）：留在 hk-wan3。
   *
   * 带参考视频的请求不改派：客美会把参考视频秒数并入计费。
   */
  wan3_hk_wan3_tj_enabled: boolean
  /** 换货开关的源模型（客户请求的那个名字）。 */
  wan3_hk_wan3_tj_source_model: string
  /** 换货开关的目标模型（实际执行的渠道上的那个名字）。 */
  wan3_hk_wan3_tj_target_model: string
  /**
   * 「MegaAI T3-flash / T5 → seedance-2-5」手动改派开关（2026-12-04，默认关闭）。
   *
   * 打开：`t3t5_seedance25_source_models`（T3-seedance-2.5-flash /
   * T5-seedance-2.5，MegaAI 渠道）的请求（命中下面那组条件时）内部改名为
   * `t3t5_seedance25_target_model`（seedance-2-5，渠道 20 漫屋）执行，
   * 计费仍按客户请求的 T3-flash / T5 按次价；关闭（默认）：留在 MegaAI 渠道。
   *
   * ⚠️ T3 母本（T3-seedance-2.5）**不在**源清单里：2026-12-06 用户口径
   * 「只接 T3-seedance-2.5-flash」。
   *
   * 与其它换货开关**不互斥**：这是另一个商品，勾哪个都不影响别的按钮。
   */
  t3t5_seedance25_enabled?: boolean
  /** 本开关覆盖的源模型（对外名字，2026-12-06 起为 flash + T5）。 */
  t3t5_seedance25_source_models?: string[]
  /** 本开关的目标模型（实际执行的渠道上的那个名字）。 */
  t3t5_seedance25_target_model?: string
  /**
   * T3-flash / T5 每日最多改派多少条（2026-12-06）。0 / 未配 = 不限。
   *
   * 计数周期按北京时间**凌晨 2 点**滚动（与豆包额度重置点同口径）。
   * 用完即停：后续请求留在 MegaAI 原链路，不会报错、不会扣豆包额度。
   *
   * ⚠️ 与 kivo 那组 `seedance25_kivo_*` **各自独立**：两个商品的成本曲线
   * 不同（按次 vs 按秒），共用一个计数器会让一边偷另一边的额度。
   */
  t3t5_seedance25_max_per_day?: number
  /** 本周期已改派条数（跨周期自动归零）。 */
  t3t5_seedance25_routed_today?: number
  /** 本周期还能改派几条（不限时返回 0）。 */
  t3t5_seedance25_quota_remaining?: number
  /** 本周期配额是否已用完。 */
  t3t5_seedance25_quota_exhausted?: boolean
  /** 计数所属周期的日期键（YYYY-MM-DD，北京时间 2 点分界）。 */
  t3t5_seedance25_count_day?: string
  /** 配额恢复时刻（Unix 秒，下一个北京时间 02:00）。 */
  t3t5_seedance25_quota_reset_at?: number
  /**
   * T3-flash / T5 改派时长窗口（秒，闭区间，2026-12-06）。
   * 0 / 未配表示该侧不限。
   *
   * 例：`min_seconds=20` = 只把 ≥20 秒的请求送去豆包，短单留在 MegaAI。
   */
  t3t5_seedance25_min_seconds?: number
  t3t5_seedance25_max_seconds?: number
  /**
   * 「seedance-2.5-kivo → seedance-2-5」手动改派开关（2026-12-04，默认关闭）。
   *
   * 打开：`seedance25_kivo_source_models`（seedance-2.5-kivo，渠道 17 有赞 Wan3）
   * 的请求内部改名为 `seedance25_kivo_target_model`（seedance-2-5，渠道 20 漫屋）
   * 执行，计费仍按客户请求的 kivo 按次价；关闭（默认）：留在有赞渠道。
   *
   * ⚠️ 与 T3/T5 那个开关**不互斥**：只是目标模型相同，源商品/源渠道不同。
   */
  seedance25_kivo_enabled?: boolean
  /** 本开关覆盖的源模型（对外的那个名字）。 */
  seedance25_kivo_source_models?: string[]
  /** 本开关的目标模型（与 T3/T5 同一个货源）。 */
  seedance25_kivo_target_model?: string
  /**
   * 每日最多改派多少条（2026-12-04）。0 / 未配 = 不限。
   *
   * 计数周期按北京时间**凌晨 2 点**滚动（与豆包额度重置点同口径）。
   * 用完即停：后续 kivo 请求留在有赞原链路，不会报错、不会扣豆包额度。
   */
  seedance25_kivo_max_per_day?: number
  /** 本周期已改派条数（跨周期自动归零）。 */
  seedance25_kivo_routed_today?: number
  /** 本周期还能改派几条（不限时返回 0）。 */
  seedance25_kivo_quota_remaining?: number
  /** 本周期配额是否已用完。 */
  seedance25_kivo_quota_exhausted?: boolean
  /** 计数所属周期的日期键（YYYY-MM-DD，北京时间 2 点分界）。 */
  seedance25_kivo_count_day?: string
  /** 配额恢复时刻（Unix 秒，下一个北京时间 02:00）。 */
  seedance25_kivo_quota_reset_at?: number
  /**
   * 改派时长窗口（秒，闭区间，2026-12-04）。0 / 未配表示该侧不限。
   *
   * 例：`min_seconds=20` = 只把 ≥20 秒的 kivo 请求送去豆包，短单留在有赞。
   */
  seedance25_kivo_min_seconds?: number
  seedance25_kivo_max_seconds?: number
  /**
   * kivo 的**第二个**改派目标：T3-seedance-2.5-flash（2026-12-04，默认关闭）。
   *
   * 与 `seedance25_kivo_enabled`（豆包 seedance-2-5）**互斥**：
   * 打开这一个会自动关掉另一个（后端写入口保证）。
   */
  seedance25_kivo_flash_enabled?: boolean
  /** 第二个目标的实际执行模型名（T3-seedance-2.5-flash）。 */
  seedance25_kivo_flash_target_model?: string
  /** flash 那一路的时长窗口（秒，闭区间，0 / 未配 = 该侧不限）。 */
  seedance25_kivo_flash_min_seconds?: number
  seedance25_kivo_flash_max_seconds?: number
  /**
   * 「带参考视频的万相请求 → hk-wan3」开关（2026-11-20）。
   *
   * **缺省开启**（后端 nil = 开）：带 reference_video 的官网/tj/prime-tj
   * 请求（生成 4–15 秒）改派 hk-wan3 执行 —— hk-wan3 不收参考视频的钱，
   * 而官网适配器会把音视频素材整段丢弃、tj 会把参考视频秒数并入计费。
   * 关掉 = 这类请求留在原链路（即现状）。
   */
  wan3_ref_video_hk_enabled: boolean
  /** 这个开关有没有被显式配过（false = 一直在吃缺省「开启」）。 */
  wan3_ref_video_hk_configured: boolean
  /** 目标模型（固定 hk-wan3）。 */
  wan3_ref_video_hk_target_model: string
  /** 适用的源模型清单（官网 / tj / prime-tj）。 */
  wan3_ref_video_hk_source_models: string[]
  /** 可路由的生成时长下界（秒，hk-wan3 上游 4 秒起）。 */
  wan3_ref_video_hk_min_seconds?: number
  /** 可路由的生成时长上界（秒，带参考视频时 hk-wan3 上限 15 秒）。 */
  wan3_ref_video_hk_max_seconds?: number
  /**
   * 「9:16 比例」入口对应的比例 —— 由后端给出唯一事实源，
   * 前端不硬编码比例字符串（两处各写一份必然漂）。
   */
  ecommerce_ratio_condition_default: string
  /** 当前生效的电商关键词表（运营配了就给配的，否则给默认表）。 */
  ecommerce_keywords: string[]
  /** 默认关键词表（供前端做「恢复默认」用）。 */
  ecommerce_keywords_default: string[]
  /**
   * 规则八（全量兜底 → cp-seedance-2.5flash）的开关。
   *
   * 打开：seedance2.5-特惠 / seedance2.5-活动 收到的**所有**请求无条件
   * 改派 cp-seedance-2.5flash，不看时长/比例/提示词内容/首尾帧。
   *
   * 用途只有一个：**源链路（有赞）彻底不能用**时的逃生口。日常不要开 ——
   * 一开就等于把这两个模型的全部流量挪到另一条上游。
   *
   * ⚠️ 目标链路的物理能力仍然生效：1080P / 2–3 秒 / 带首尾帧 /
   * 自适应比例带参考图 这四类仍留在原链路（改派过去必 400）。
   * 参考音视频 2026-11-15 起已放开，照常改派。
   *
   * ⚠️ 它**不依赖**规则总开关（enabled）—— 应急时不该要求先确认别的开关。
   */
  total_fallback_enabled: boolean
  /** 规则八的**长档**目标模型（16 秒及以上，默认 cp-seedance-2.5flash）。 */
  total_fallback_target_model: string
  /** 规则八的**短档**目标模型（≤15 秒，默认 cp-seedance-2.0）。 */
  total_fallback_short_target_model: string
  /** 短档时长上界（含），由后端给出，前端不硬编码。 */
  total_fallback_short_max_seconds: number
  /** 短档允许的最大参考图张数；超过时仍走长档，不丢回源链路。 */
  total_fallback_short_max_reference_images: number
  /**
   * 规则一的历史比例闸门。
   *
   * **2026-11-20 起已失效**：规则一不再看时长与比例，只按「带不带参考音视频」
   * 判定。后端也不再下发这两个字段（判定函数已删除），类型标记为可选只是为了
   * 兼容旧版本后端返回的策略快照。前端不展示、也不写入。
   */
  seconds_rule_ratio_gate?: string
  /** 同上，历史字段，后端已停发，仅供旧快照解析。 */
  seconds_rule_ratio_gate_default?: string
  updated_at: number
  /**
   * 豆包链路开关：true = 运营关闭了豆包（规则一停用 + 故障转移强制生效），
   * 到 doubao_link_off_until（下一个北京时间凌晨 2 点，豆包额度重置点）自动恢复。
   */
  doubao_link_off: boolean
  doubao_link_off_until: number
  /** 自动恢复时间文案（北京时间，仅关闭时返回）。 */
  doubao_link_off_until_text?: string
  /**
   * 「最多接多少单」。0 = 不限（默认状态）。
   *
   * 豆包链路上游给的是运营自己掌握的一小批额度：设成 3 就是
   * 「这批只接 3 单，接满自动关闭，我手动再打开时又来 3 单」。
   */
  doubao_link_max_tasks: number
  /** 本轮已受理多少单。手动重新打开时归零。 */
  doubao_link_accepted_tasks: number
  /** 还能接几单。0 = 不限。由后端算，前端不做减法。 */
  doubao_link_remaining: number
  /**
   * 关闭原因：'manual'（人工关，有自动恢复时间）/ 'limit'（接满，等人再打开）/ ''。
   */
  doubao_link_off_reason: '' | 'manual' | 'limit'
}

/**
 * 规则五（故障转移）的状态。
 *
 * 核心区分：**`failover_enabled` 是「要不要改派」，`failover_unavailable`
 * 是「源链路现在好不好使」**。两者不是一回事 ——
 * 源链路挂着但故障转移没开 = 请求照旧打过去并失败；
 * 源链路好好的但故障转移开着 = 请求照旧打过去，什么也没发生。
 * 界面上必须分开，否则运营会以为「开着就等于源链路没问题」。
 */
export type VideoRouteFailoverState = {
  /** 规则五总开关。 */
  failover_enabled: boolean
  /** 源/目标模型是否都配好了（不要求开关开着）。 */
  failover_configured: boolean
  failover_source_model: string
  failover_target_model: string
  /** 源链路当前在分组下有没有启用中的渠道（静态可用性）。 */
  failover_source_available: boolean
  /** 备胎链路当前有没有可用渠道。 */
  failover_target_available: boolean
  /** 源链路当前是否被判定为不可用（静态没渠道 或 动态被标记）。 */
  failover_unavailable: boolean
  failover_unavailable_reason: string
  failover_unavailable_until: number
  /** 标记来源：auto（额度探针）/ manual（人工）/ ''（未标记）。 */
  failover_unavailable_source: '' | 'auto' | 'manual'
  failover_unavailable_until_text: string
  /**
   * 备选备胎（CapCut 2.5 Flash）的开关 —— 决定「改派到哪一条」。
   *
   * 与 `failover_enabled` 是两件事：后者决定「要不要改派」，
   * 这个决定改派到班车还是 CapCut。两者都开着时 CapCut 优先。
   */
  failover_alt_enabled: boolean
  /** 配置的备选模型名（可能为空 = 用默认值）。 */
  failover_alt_model: string
  /** 生效的备选模型名（空配置时回落默认 cp-seedance-2.5flash）。 */
  failover_alt_target_model: string
  /** 备选模型名是否被本链路支持（只有 2.5 Flash 一档生效）。 */
  failover_alt_target_supported: boolean
  /** CapCut 那条路上当前有没有可用渠道。 */
  failover_alt_target_available: boolean
  /** 超分链路（腾讯 MPS）是否配好 —— 没配就只能走班车。 */
  failover_alt_upscale_configured: boolean
  /**
   * 综合结论：开关 + 模型名 + 超分配置 + 渠道可用 四项全满足。
   *
   * ⚠️ 只有它为 true 时「豆包挂了真的会走 CapCut」。开关开着但它是 false
   * 的四种情况必须由 `failover_alt_note` 说明，否则运营会以为已经生效。
   */
  failover_alt_effective: boolean
  /** 一句话说明当前处于哪种状态（后端算，前端直接展示）。 */
  failover_alt_note: string
}

export async function getVideoRoutePolicy(): Promise<VideoRoutePolicy> {
  const res = await api.get('/api/video-route/policy')
  return res.data.data
}

export async function getVideoRouteFailover(): Promise<VideoRouteFailoverState> {
  const res = await api.get('/api/video-route/policy/failover')
  return res.data.data
}

/** 配置规则五的源/目标模型（一次性配置，与开关分开）。 */
export async function setVideoRouteFailoverModels(
  sourceModel: string,
  targetModel: string
): Promise<VideoRouteFailoverState> {
  const res = await api.post('/api/video-route/policy/failover/models', {
    source_model: sourceModel,
    target_model: targetModel,
  })
  return res.data.data
}

/**
 * 切换规则五的**备选备胎**（CapCut 2.5 Flash，480p 生成 + 超分 720P 交付）。
 *
 * 打开：豆包不可用时改派 cp-seedance-2.5flash（按 480p 生成，交付前用腾讯
 * MPS 超分到 720P）；关闭（默认）：仍走 wan3.0-班车。
 *
 * 前提不变：只有豆包链路真的不可用（渠道被关 / AutoBan / 额度探针标记 /
 * 豆包链路开关人工关闭）时才触发，豆包好用的时候这条链路永远不参与调度。
 *
 * ⚠️ 超分没配好时后端会自动回落班车 —— 返回的 `failover_alt_effective`
 * 会是 false，界面必须据此提示「已打开但不会生效」。
 */
export async function setFailoverAltEnabled(
  enabled: boolean,
  model?: string
): Promise<VideoRouteFailoverState> {
  const res = await api.post('/api/video-route/policy/failover/alt', {
    enabled,
    ...(model === undefined ? {} : { model }),
  })
  return res.data.data
}

/**
 * 单独开关某个源模型的「按时长改派」。
 *
 * 全局暂停优先级更高：豆包真没额度时，把单个模型打开也跑不通。
 */
export async function setSourceSecondsRule(
  sourceModel: string,
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/source-switch', {
    source_model: sourceModel,
    enabled,
  })
  return res.data.data
}

/**
 * 切换豆包链路开关 —— 运营唯一的豆包开关（一个开关 = 豆包通不通）。
 *
 * 关闭：超时长请求留在常驻链路（特惠→有赞、活动→心笔）、seedance-2-5
 * 全部改派备胎（wan3.0-班车），到下一个北京时间凌晨 2 点自动恢复；
 * 开启：立即恢复，并清掉旧式人工标记（开关是唯一事实源）。
 * 额度探针的自动标记保留 —— 人工开关不能覆盖真实额度状态。
 */
export async function setDoubaoLinkEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/doubao-link', {
    enabled,
  })
  return res.data.data
}

/**
 * 设置「豆包链路最多接多少单」。
 *
 * 0 = 不限（默认状态）。正数 = 这一轮总共接多少单，接满后豆包链路自动关闭，
 * 后续请求落备胎班车。
 *
 * ⚠️ 设置上限会把接单计数**清零**：这是「给一批新的 N 单额度」的意思。
 * 运营手动重新打开开关时同样归零 —— 那也是「我给了一批新额度」。
 */
export async function setDoubaoLinkMaxTasks(
  maxTasks: number
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/doubao-link-max-tasks', {
    max_tasks: maxTasks,
  })
  return res.data.data
}

/**
 * 切换规则六（短时长分流）的全局链路开关 —— 与豆包链路开关同款语义。
 *
 * 打开：≤阈值（默认 10 秒）的短请求改派到心笔内链（480P 生成 + 超分 720P）；
 * 关闭：规则六对所有源模型停用，短请求走原链路。
 * 纯手动开关：心笔没有按天重置的额度，无自动恢复时间。
 */
export async function setShortLinkEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/short-link', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换规则六的「有赞标准版兜底」开关（2026-11-14）。
 *
 * 打开：心笔内链接不住（关闭 / 无可用渠道 / 契约不兼容）时，
 * ≤阈值的短请求改派有赞标准版 wan3.0-video（同一 adaptor，绕开
 * prime 的 PRIME_DURATION_TOO_SHORT）；
 * 关闭（默认）：不兜底，短请求走原链路。
 *
 * 优先级：心笔开关 > 本开关；两个都关闭 = 不路由。
 */
export async function setShortYouzanEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/short-youzan-link', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换规则六的**第三条分支**（CapCut 出口 cp-seedance-2.5flash）。
 *
 * 打开：心笔与有赞标准版都接不住时，≤阈值的短请求改派
 * cp-seedance-2.5flash；关闭（默认）：不走这条。
 *
 * ⚠️ 打开本条会**自动关掉**另外两条短时长分支（心笔内链 / 有赞标准版）——
 * 三条是同一个时长区间的三个出口，同时开着时「落到哪一条」必须是明确的
 * 经营意图，而不是「谁写在配置里靠前」。关掉本条时不动另外两条。
 */
export async function setShortCapcutEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/short-capcut-link', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换促销族「自营短档」开关（2026-11-23）。
 *
 * 打开：≤15 秒且 9:16（不带参考音视频/首尾帧、参考图 ≤9 张）的请求
 * 改派 sd-seedance-2.0fast（漫屋 ch20，固定 720p/9:16）；
 * 关闭（默认）：这类请求走豆包 Fast（seedance-2-0-fast）。
 *
 * 与规则六四条分支不互斥：自营档先判，接不住时豆包 Fast 自然接手。
 */
export async function setPromoShortOwnEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/promo-short-own', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换自营短档的目标档位（2026-12-05）：快档 sd-seedance-2.0fast（¥0.10/秒）
 * 或标准档 sd-seedance-2.0（¥0.22/秒，画质优先）。
 *
 * 只改档、不动开关：打开状态维持原样，关闭状态切完档下次打开即生效。
 * 两档能力口径一致（固定 720p / 9:16 / 4–15 秒 / 参考图 ≤9 张）。
 */
export async function setPromoShortOwnModel(
  model: string
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/promo-short-own', {
    model,
  })
  return res.data.data
}

/**
 * 设置「seedance-2.0fast 是否优先走豆包官网」（2026-12-22）。
 *
 * 关掉 = 直走 seedance-2.0-fast-m1（豆包一个请求都不发）；计费与任务展示
 * 仍按 seedance-2.0fast（两条链路同价同档：480p ¥0.11 / 720p ¥0.18 元每秒）。
 */
export async function setSeedance20FastDoubaoEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post(
    '/api/video-route/policy/seedance-20-fast-doubao',
    {
      enabled,
    }
  )
  return res.data.data
}

/**
 * seedance-2.6-flash 供货方切换（2026-12-29）：
 * enabled=false（或 target=seedance-2.6-flash-m1）应急切到 MegaAI m1；
 * enabled=true 可在有赞主力与有赞 720P 特惠兜底之间选目标。
 */
export async function setSeedance26FlashYouzanRoute(
  enabled: boolean,
  target?: string
): Promise<VideoRoutePolicy> {
  const res = await api.post(
    '/api/video-route/policy/seedance-26-flash-youzan',
    {
      enabled,
      ...(target ? { target } : {}),
    }
  )
  return res.data.data
}

/**
 * sd-seedance-2.0fast 手动改派（2026-12-19）：启停 / 切换目标档。
 *
 * 两种传法：只传 enabled（切开关，目标保持原值），只传 target（切档），
 * 两者都传则一起改。目标为空串 = 清空默认目标（开关同时归一为关）。
 * 请求级覆盖用 metadata.route_target（总开关关则不生效）。
 */
export async function setSeedance20StdDoubaoEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/seedance-20-std-doubao', {
    enabled,
  })
  return res.data.data
}

/**
 * 设置「seedance-2-0（2.0 标准版）是否优先走豆包官网」（2026-12-22）。
 *
 * 关掉 = 直走 seedance-2.0-m1；计费与展示仍按 seedance-2-0
 * （480p ¥0.13 / 720p ¥0.25 元每秒）。与 fast 档开关互相独立。
 */
export async function setTiktokFastReroute(payload: {
  enabled?: boolean
  target?: string
}): Promise<VideoRoutePolicy> {
  const res = await api.post(
    '/api/video-route/policy/tiktok-fast-reroute',
    payload
  )
  return res.data.data
}

/**
 * seedance2.5-特惠 手动优先路由（2026-12-25）：启停 / 切换优先目标。
 *
 * 返回的是本功能的状态片段（后端合并进统一快照），前端合并进已有 policy，
 * 不要整体替换掉其它路由字段。立即生效、无需重启。
 */
export async function setPromo25ManualRoute(payload: {
  enabled?: boolean
  target?: string
}): Promise<Partial<VideoRoutePolicy>> {
  const res = await api.post('/api/video-route/policy/promo25-manual', payload)
  return res.data.data
}

/**
 * 切换促销族「满血档」开关（2026-11-25）。
 *
 * 打开：≤15 秒（不带参考音视频/首尾帧、720P 或未指定）的请求改派
 * seedance-2-0（豆包官网标准版，固定 720p）；
 * 关闭（默认）：这批请求走自营短档（若勾选）或豆包 Fast（seedance-2-0-fast）。
 *
 * ⚠️ 与自营短档**三选一互斥**：打开本档会自动关掉自营短档，反之亦然。
 * 回包同时带两个档位的状态（后端合并），旁边的卡片可以据此立刻更新。
 */
export async function setPromoShortFullEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/promo-short-full', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换规则七（电商/产品推荐内容 → 有赞优先，接不住才 CapCut）的总开关。
 *
 * 打开：seedance2.5-特惠 / seedance2.5-活动 的请求，只要提示词命中
 * 电商/产品推荐关键词（或勾选的参数条件命中），就**留在常驻有赞链路**；
 * 只有有赞接不住的（<10 秒 / 带参考音视频）才改派 cp-seedance-2.5flash。
 * 关闭（默认）：这类请求按原规则走。
 *
 * ⚠️ 带参考音视频的请求会改派 CapCut（有赞上游只收参考图）。
 */
export async function setEcommerceEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/ecommerce', {
    enabled,
  })
  return res.data.data
}

/**
 * 设置规则七的**参数条件**（后台勾选）。
 *
 * 命中 = 内容命中（电商关键词）**或** 参数命中（勾选的项）——
 * 两者是并列的进料口，不是串联的闸门。
 *
 * - ratioEnabled：勾上「9:16 比例」入口（比例由后端给默认值）；
 * - secondsEnabled：勾上「时长超过阈值」入口；
 * - triggerSeconds：时长阈值；不传则沿用当前配置（避免「只改勾选却把阈值重置」）。
 */
export async function setEcommerceConditions(
  ratioEnabled: boolean,
  secondsEnabled: boolean,
  triggerSeconds?: number
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/ecommerce/conditions', {
    ratio_enabled: ratioEnabled,
    seconds_enabled: secondsEnabled,
    ...(triggerSeconds === undefined
      ? {}
      : { trigger_seconds: triggerSeconds }),
  })
  return res.data.data
}

/**
 * 设置规则七的电商关键词表。
 *
 * 判定口径是大小写不敏感的**子串**匹配。传空数组 = 回落后端默认表
 * （不是「关掉内容判定」—— 内容判定是这条规则的主入口）。
 */
export async function setEcommerceKeywords(
  keywords: string[]
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/ecommerce/keywords', {
    keywords,
  })
  return res.data.data
}

/**
 * 切换规则八（全量兜底 → cp-seedance-2.5flash）。
 *
 * 打开：seedance2.5-特惠 / seedance2.5-活动 的**所有**请求无条件改派
 * cp-seedance-2.5flash —— 不看时长、不看比例、不看提示词内容、不看首尾帧。
 *
 * 只有一个用途：源链路（有赞）彻底不能用时的逃生口。日常必须关着 ——
 * 开着就等于把这两个模型的全部流量挪到另一条上游。
 *
 * ⚠️ 目标链路的物理能力边界仍然生效（1080P / 2–3 秒 / 参考视频音频 /
 * 自适应比例带参考图 留原链路），那几类改派过去必然 400。
 */
export async function setTotalFallbackEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/total-fallback', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换「万相官网 → 客美 tj」手动换货开关（2026-11-19）。
 *
 * 打开：wan3.0-video-官网 的请求内部改名为 wan3.0-video-tj（渠道 32 客美
 * Kemeitv）执行，计费仍按客户请求的官网模型；
 * 关闭（默认）：请求留在官网渠道。
 *
 * 与豆包/规则六七八那批**不同商品、不同源模型**，也**不受它们的总开关
 * Enabled 影响** —— 两个按钮互不连坐。
 *
 * 中间件会放行两类请求（留在官网）：目标模型在当前分组没有可用渠道、
 * 请求画幅是 adaptive（客美没有这一档）。
 */
export async function setWan3GuanwangTjEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/wan3-guanwang-tj', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换「万相官网 → wan3-新大陆」手动换货开关（2026-11-27）。
 *
 * 打开：wan3.0-video-官网 的请求内部改名为 wan3-新大陆（渠道 34 二春
 * Erchun，上游阿里云 Wan3.0 新线路）执行，计费仍按客户请求的官网模型；
 * 关闭（默认）：请求留在官网渠道。
 *
 * ⚠️ 与客美换货开关**互斥**：打开本开关会自动关掉客美开关，反之亦然。
 *
 * 中间件会放行三类请求（留在官网）：目标模型在当前分组没有可用渠道、
 * 带参考视频（新大陆会把参考视频秒数并入计费）、素材过不了目标链路校验。
 * 与客美不同，自适应画幅可以改派 —— 新大陆有 adaptive 档。
 */
export async function setWan3GuanwangXindaluEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/wan3-guanwang-xindalu', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换「MegaAI T3-flash / T5 → seedance-2-5」改派开关（2026-12-04，默认关闭）。
 *
 * 打开：`t3t5_seedance25_source_models`（T3-seedance-2.5-flash /
 * T5-seedance-2.5，MegaAI 渠道）的请求内部改名为
 * `t3t5_seedance25_target_model`（seedance-2-5，渠道 20 漫屋）执行，
 * 计费仍按客户请求的 T3-flash / T5 按次价；关闭：请求留在 MegaAI 渠道。
 *
 * ⚠️ 与其它换货开关**不互斥**：T3-flash/T5 是另一个商品，打开它不会关掉别的开关。
 *
 * 中间件会放行两类请求（留在 MegaAI）：目标模型在当前分组没有可用渠道、
 * 带参考视频或参考音频（目标链路不接音视频，静默改派会变成静默 400 / 改价）。
 */
export async function setT3T5Seedance25Enabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/t3t5-seedance25', {
    enabled,
  })
  return res.data.data
}

/**
 * 保存 T3-flash / T5 改派的每日条数与时长窗口（2026-12-06）。
 *
 * 只传要改的字段：后端把「没传」当成「这次不动它」——
 * 保存配置不应该顺带把开关重发一遍（那会把别人刚改的状态覆盖掉）。
 */
export async function setT3T5Seedance25Limits(payload: {
  maxPerDay?: number
  minSeconds?: number
  maxSeconds?: number
}): Promise<VideoRoutePolicy> {
  const body: Record<string, number> = {}
  if (payload.maxPerDay !== undefined) body.max_per_day = payload.maxPerDay
  if (payload.minSeconds !== undefined) body.min_seconds = payload.minSeconds
  if (payload.maxSeconds !== undefined) body.max_seconds = payload.maxSeconds
  const res = await api.post('/api/video-route/policy/t3t5-seedance25', body)
  return res.data.data
}

/**
 * 切换「seedance-2.5-kivo → seedance-2-5」改派开关（2026-12-04，默认关闭）。
 *
 * 打开：`seedance25_kivo_source_models`（seedance-2.5-kivo，渠道 17 有赞 Wan3）
 * 的请求内部改名为 `seedance25_kivo_target_model`（seedance-2-5，渠道 20 漫屋）
 * 执行，计费仍按客户请求的 kivo 按次价；关闭：请求留在有赞渠道。
 *
 * ⚠️ 与 T3/T5 那个开关**不互斥**：只是目标模型相同，源商品/源渠道不同，
 * 勾哪个都不影响别的按钮。
 *
 * 中间件会放行三类请求（留在有赞）：目标模型在当前分组没有可用渠道、
 * 带参考视频或参考音频、参考图超过 10 张（目标只收 10 张，改派过去必 400）。
 */
export async function setSeedance25KivoEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/seedance25-kivo', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换 kivo 的第二个改派目标（T3-seedance-2.5-flash，2026-12-04）。
 *
 * 与豆包那一路**互斥**：打开它，后端会一并把 `seedance25_kivo_enabled` 关掉，
 * 返回的策略里两个字段都是最新值（前端直接整体覆盖即可）。
 */
export async function setSeedance25KivoFlash(payload: {
  enabled?: boolean
  minSeconds?: number
  maxSeconds?: number
}): Promise<VideoRoutePolicy> {
  const body: Record<string, boolean | number> = {}
  if (payload.enabled !== undefined) body.flash_enabled = payload.enabled
  if (payload.minSeconds !== undefined)
    body.flash_min_seconds = payload.minSeconds
  if (payload.maxSeconds !== undefined)
    body.flash_max_seconds = payload.maxSeconds
  const res = await api.post('/api/video-route/policy/seedance25-kivo', body)
  return res.data.data
}

/**
 * 保存 kivo 改派的每日条数与时长窗口（2026-12-04）。
 *
 * 只传要改的字段：后端把「没传」当成「这次不动它」——
 * 保存配置不应该顺带把开关重发一遍（那会把别人刚改的状态覆盖掉）。
 */
export async function setSeedance25KivoLimits(payload: {
  maxPerDay?: number
  minSeconds?: number
  maxSeconds?: number
}): Promise<VideoRoutePolicy> {
  const body: Record<string, number> = {}
  if (payload.maxPerDay !== undefined) body.max_per_day = payload.maxPerDay
  if (payload.minSeconds !== undefined) body.min_seconds = payload.minSeconds
  if (payload.maxSeconds !== undefined) body.max_seconds = payload.maxSeconds
  const res = await api.post('/api/video-route/policy/seedance25-kivo', body)
  return res.data.data
}

/**
 * 切换「hk-wan3 → 客美 tj」开关（2026-11-22，默认关闭）。
 *
 * 打开：`wan3_hk_wan3_tj_source_model`（hk-wan3）上**不带参考视频**的请求改派
 * `wan3_hk_wan3_tj_target_model`（wan3.0-video-tj，渠道 32 客美）执行，
 * 计费仍按客户请求的 hk-wan3；关闭：留在 hk-wan3。
 */
export async function setWan3HkWan3TjEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/wan3-hk-wan3-tj', {
    enabled,
  })
  return res.data.data
}

/**
 * 切换「带参考视频的万相请求 → hk-wan3」开关（2026-11-20）。
 *
 * 打开（默认）：`wan3_ref_video_hk_source_models`（官网 / tj / prime-tj）上带
 * `reference_video`、生成时长 4–15 秒的请求改派 `wan3_ref_video_hk_target_model`
 * （hk-wan3）执行 —— 该模型**不收参考视频的钱**，计费仍按客户请求的源模型。
 * 关闭：这类请求留在原链路（官网会丢弃素材、tj 会把参考视频秒数并入计费）。
 *
 * 准入不满足的请求即使开关开着也留在原链路：时长不在 4–15 秒、画幅 adaptive、
 * 带首尾帧、素材超 hk-wan3 上限、目标模型无可用渠道。
 */
export async function setWan3RefVideoHkEnabled(
  enabled: boolean
): Promise<VideoRoutePolicy> {
  const res = await api.post('/api/video-route/policy/wan3-ref-video-hk', {
    enabled,
  })
  return res.data.data
}
