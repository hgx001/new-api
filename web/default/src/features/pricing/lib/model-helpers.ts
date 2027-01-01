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
import { EXCLUDED_GROUPS, QUOTA_TYPE_VALUES } from '../constants'
import type { PricingModel } from '../types'
import { isCapcutFamilyMember } from './capcut-family'
import { getSeedance25SampleResolution } from './seedance25-family'

// ----------------------------------------------------------------------------
// Model Helper Utilities
// ----------------------------------------------------------------------------

/**
 * Get available groups for a model
 */
export function getAvailableGroups(
  model: PricingModel,
  usableGroup: Record<string, { desc: string; ratio: number }>
): string[] {
  const modelEnableGroups = Array.isArray(model.enable_groups)
    ? model.enable_groups
    : []

  return Object.keys(usableGroup)
    .filter((g) => !EXCLUDED_GROUPS.includes(g))
    .filter((g) => modelEnableGroups.includes(g))
}

/**
 * Replace model placeholder in endpoint path
 */
export function replaceModelInPath(path: string, modelName: string): string {
  return path.replaceAll('{model}', modelName)
}

/**
 * Check if model is token-based pricing
 */
export function isTokenBasedModel(model: PricingModel): boolean {
  return model.quota_type === QUOTA_TYPE_VALUES.TOKEN
}

/**
 * Sample `resolution` value for wan3-family video models, or null when the
 * model takes no resolution parameter (callers then skip the field).
 *
 * - `wan3.0-video` / `wan3.0-smart`（有赞标准版）: 2026-11-15 上游切换后仅
 *   720P / 1080P（480P 下架，后端对显式 480P 静默回落 720P），示例取最低档 720P。
 * - `wan3.0-video-官网`（DashScope 通道，不走有赞）: 480P is the default,
 *   720P and 1080P are also accepted.
 * - `wan2.7-r2v`: only 720p/1080p, and the upstream expects lowercase.
 * - `wan3.0-video-prime`（有赞）: 2026-11-15 起**仅 720P**（1080P 已下架），
 *   示例取 720P。
 * - `wan3.0-720p-特惠`: fixed 720P output.
 * - `seedance2.5-活动`: fixed 720P output (按次档，锁死 720P).
 */
export function getWan3SampleResolution(modelName: string): string | null {
  if (modelName === 'wan2.7-r2v') return '720p'
  // 2026-10-28 起 prime 改为 720P/1080P 分档按秒计价，默认取最低档 720P；
  // 旧名 wan3.0-video-prime-1080p 仅历史兼容。
  // seedance2.5-特惠 是 prime 的对外别名（2026-10-29 起），档位与默认值完全一致。
  if (
    modelName === 'wan3.0-video-prime' ||
    modelName === 'wan3.0-video-prime-1080p'
  ) {
    return '720P'
  }
  // seedance2.5 促销族（母本 + 活动版）的示例分辨率统一取 720P。
  //
  // 两者**原因不同**：母本是「720P/1080P 都合法，取最低档」，活动版是
  // 「只有 720P 合法（1080P 成本 1.33 倍，卖同价会倒挂，后端直接 400）」。
  // 判定走促销族定义，新增成员自动同步 —— 逐个列名正是
  // 「母本加了能力、活动版没加」的根源。
  const seedance25Resolution = getSeedance25SampleResolution(modelName)
  if (seedance25Resolution !== null) {
    return seedance25Resolution
  }
  // 官网 720P 成片档：输出档位固定 720P，示例按 720P 写。
  if (modelName === 'wan3.0-720p-特惠') {
    return '720P'
  }
  // 有赞 wan-3.0-pro（2026-11-18 上架）：文档示例 size=1280x720，
  // 档位 720P / 1080P，示例取最低档 720P。
  if (modelName === 'wan-3.0-pro') {
    return '720P'
  }
  // 有赞 wan-3.0-yz（2026-11-18 上架，公开名带 yz 后缀区分渠道）：
  // 新独立模型，档位 720P / 1080P，示例取最低档 720P。
  //
  // ⚠️ 必须**精确匹配**：不能用 startsWith('wan-3.0')，那会把
  // wan-3.0-pro / wan-3.0-特惠 的示例分辨率也带过来（这两档的合法档位
  // 与本模型不同：pro 是 720P/1080P、特惠是固定 480P/720P 口径）。
  if (modelName === 'wan-3.0-yz') {
    return '720P'
  }
  // 有赞 prime（wan3.0-video-prime / 历史别名 wan3.0-video-prime-1080p）：
  // 2026-11-15 上游切换后**仅 720P**（1080P 已下架），示例取 720P。
  //
  // ⚠️ 必须排在下面的 `startsWith('wan3.0-video')` **之前** ——
  //   prime 的名字以 "wan3.0-video" 开头，被那条前缀规则先吃掉的话
  //   会返回 480P，而 prime 根本不接受 480P（示例照抄就被后端 400）。
  if (
    modelName === 'wan3.0-video-prime' ||
    modelName === 'wan3.0-video-prime-1080p'
  ) {
    return '720P'
  }
  // 有赞标准版（直连 wan3.0-video 与历史别名 wan3.0-smart）：
  // 2026-11-15 上游切换后仅 720P/1080P（480P 下架，后端对显式 480P 静默
  // 回落 720P），示例取最低档 720P。
  if (modelName === 'wan3.0-video' || modelName === 'wan3.0-smart') {
    return '720P'
  }
  // 客美 Kemeitv（渠道 71）的两个万相特价变体：
  // `wan3.0-video-tj` / `wan3.0-video-prime-tj`。
  //
  // ⚠️ 必须**精确匹配**且排在下面的 `startsWith('wan3.0-video')` **之前**：
  // 那个前缀分支给的是 480P（官网 DashScope 的缺省），而客美的缺省是 **720P**，
  // 且 480P 是最低价档（tj ¥0.138/秒）。示例是客户**直接照抄**的东西，
  // 写 480P 会让客户照抄出一个比预期便宜但分辨率更低的单子。
  //
  // ⚠️ 也不能用 startsWith('wan3.0-video')：那会连站内标准版
  // wan3.0-video / wan3.0-video-prime 一起吃掉 —— 那些要的是 720P/1080P。
  if (
    modelName === 'wan3.0-video-tj' ||
    modelName === 'wan3.0-video-prime-tj'
  ) {
    return '720P'
  }
  // 官网 DashScope 通道（wan3.0-video-官网）不受有赞切换影响，仍三档齐全。
  if (modelName.startsWith('wan3.0-video')) {
    return '480P'
  }
  return null
}

/**
 * Check if a video model is billed per second.
 *
 * Only adaptors whose EstimateBilling returns a `seconds` ratio bill per
 * second: wan3/youzanwan3 (wan3.0-video / wan3.0-video-prime / wan3.0-smart /
 * wan2.7-r2v), autodl (autodl:* workflows), erchun (wan3.0-480p), the
 * doubao Seedance 2.0 Fast (manwu `seedance-2-0-fast`, per-second since
 * 2026-10-12) and SeetaCloud FastH3 (`minimax_h3_v2` / `minimax_h3_omni`).
 * Models whose EstimateBilling returns nil are billed a fixed price per call
 * (e.g. doubao `seedance-2-5`, dola seedance-2.0/2.5), so they must NOT show
 * the per-second suffix.
 * If a new per-second adaptor goes live, add its model name here AND to the
 * exhaustive table in model-helpers.test.ts.
 *
 * ⚠️ This list is a hand-maintained copy of the backend billing mode and has
 * silently dropped models twice — `seedance-2-0-fast` (2026-10-12) and
 * `wan3.0-480p` (erchun) — both of which rendered a per-second price under a
 * "/ request" unit on the model square. A new per-second model is a silent
 * mispricing until someone remembers to add it here, so the test enumerates
 * every model currently sold.
 *
 * ⚠️ `wan3.0-video-prime` 曾在 2026-10-28 之前是「固定 30 秒按次」的例外，
 * 上游改成按分辨率分档按秒后该例外已取消 —— 不要再为它加 per-call 分支。
 *
 * ⚠️ Seedance must be matched by **exact name**: the doubao pair uses hyphens
 * (`seedance-2-0-fast` per-second, `seedance-2-5` per-call) while the dola pair
 * uses dots (`seedance-2.0`, `seedance-2.5`, both per-call). A prefix check on
 * `seedance-2-0` is fine, but never on `seedance-2` — it would flip both the
 * per-call models to the wrong unit.
 */
/**
 * ElevenLabs 按秒计费的三档（与后端 `ModelElevenlabs*` 常量一一对应，
 * 由 `elevenlabs-family-crosscheck.test.ts` 直接读 Go 源码比对）。
 */
const ELEVENLABS_PER_SECOND_MODELS = new Set([
  'el-seedance-2.5',
  'el-seedance-2.0mini',
  'el-gemini-1.2flash',
])

export function isPerSecondModel(model: PricingModel): boolean {
  const name = model.model_name ?? ''
  // CapCut（剪映国际版）五档：cp-seedance-2.0mini / -2.0fast / -2.0 /
  // -2.5flash / -2.5。**五档全部按秒**（480p 基准价 × 时长 × 分辨率倍率），
  // 不登记的话广场会把 ¥0.05/秒 的牌价挂在「/次」下 —— 客户按次理解就是错价。
  //
  // ⚠️ 用**精确集合**而非前缀：`cp-seedance-2.5flash` 包含子串
  // `cp-seedance-2.5`，前缀匹配会把两档混为一谈（时长上界 15 vs 30 秒）。
  if (isCapcutFamilyMember(name)) {
    return true
  }
  // ElevenLabs（elevenlabs.io 图像和视频创作台，2026-11-22 上架）三档：
  // el-seedance-2.5 / el-seedance-2.0mini / el-gemini-1.2flash。
  //
  // **三档全部按秒**（480p/360p 基准 ¥0.25/秒 × 时长 × 720p 倍率 2.0），
  // 后端口径见 `relay/channel/task/manwu/adaptor.go` 的 kindElevenlabsVideo：
  // EstimateBilling 返回 {seconds, size}，而 `el-*` 不在 IsTaskPerCallModel
  // 名单里 → 倍率照乘（真机 5s/360p 实测 quota=85615 = ¥1.25 = ¥0.25×5）。
  //
  // 不登记的话广场会把 ¥0.25/秒 的牌价挂在「/次」下 —— 客户按次理解就是错价
  // （2026-11-22 用户直接问到这一点）。用**精确集合**而非 `el-` 前缀：
  // 将来若上按次档，前缀匹配会把它一起翻成 /秒。
  if (ELEVENLABS_PER_SECOND_MODELS.has(name)) {
    return true
  }
  // 豆包 Seedance 2.0 Fast 按秒（¥0.10/秒）；豆包 2.5 按次（¥5/次），不命中。
  // 2026-11-22 起 `seedance-2-0`（2.0 标准版，¥0.25/秒）也走这条前缀判定。
  //
  // ⚠️ `seedance-2-5-flash` 曾经在这里（2026-11 初是 ¥0.25/秒，`b2dd3e3fd` 加的），
  // 但 **2026-11-23 起已改成按条一口价 ¥4.0/条（4–30 秒同价）**，
  // 后端 `constant.TaskPerCallModels` 有它、adaptor 的 EstimateBilling 返回 nil。
  // 留着就是反向错价：广场会显示「¥4.0/秒」，客户按 4 秒算成 ¥16。
  // 它**不**匹配下面的 `seedance-2-0` 前缀，也不属于任何按秒族，天然落到「/次」。
  // 回归守卫：billing-unit-crosscheck.test.ts 直接读 Go 的 TaskPerCallModels。
  // Higgsfield 的 Seedance 2.5（2026-11-25 上架，公开名 sd-seedance-2.5）：
  // **按秒** ¥0.25/秒、分辨率固定 720p、时长 4–30 秒。
  // ⚠️ 必须精确匹配：`sd-seedance-2.0*`（TikTok Symphony）与
  // `cp-seedance-2.5`（CapCut）、`el-seedance-2.5`（ElevenLabs）都是不同商品，
  // 前缀匹配会把不同上游不同价挂到同一个「/秒」口径下。
  if (name === 'sd-seedance-2.5') {
    return true
  }
  if (name.startsWith('seedance-2-0')) {
    return true
  }
  // Erchun 的 Wan3 新线路：名字不含 wan3.0-video（那是官网/有赞的命名），
  // 必须单列，否则按秒价会被显示成按次。三档价格为 ¥0.138/0.24/0.5 每秒。
  if (name === 'wan3-新大陆') {
    return true
  }
  // 有赞 Wan3 的对外别名：客户看到 seedance2.5-特惠，实际由 wan3.0-video-prime
  // 执行（2026-10-29 起），**独立定价**：按秒 720P ¥0.20/s、1080P ¥0.30/s，
  // 不跟随 prime（prime 是 ¥0.25 / ¥0.30）。
  // ⚠️ 必须精确匹配：`seedance2.5特惠版` 是历史按次旧名，前缀匹配会把两个单位搞混。
  if (name === 'seedance2.5-特惠') {
    return true
  }
  // wan3.0-720p-特惠（2026-10-29）：官网渠道的 720P 成片档，按秒 ¥0.20/s。
  // ⚠️ 必须单列 —— 它不以 "wan3.0-video" 开头（是 "wan3.0-720p-"），
  // 不加会被显示成按次，价格单位就错了。
  if (name === 'wan3.0-720p-特惠') {
    return true
  }
  // SeetaCloud FastH3 两档（2026-11-07 改版）：seeta 适配器的 EstimateBilling
  // 返回 {"seconds": N, "size": 分辨率倍率}，结算 = 每秒单价 × 秒数 × 倍率。
  // 不登记的话广场会把 ¥0.03/秒 的牌价挂在「/次」下 —— 客户按次理解就是错价。
  // 2026-12-27：PRISM 链对外由 minimax_h3_prism 改名为 minimax_h3，
  // 同为按秒（480P ¥0.10/秒、768p ¥0.15/秒），漏登记会在广场显示「¥0.1/次」。
  // 旧名 minimax_h3-文生 / minimax_h3-图生 已退役，不会再出现在广场，
  // 但它们仍可路由；万一被重新上架也必须显示 /秒，所以一并登记。
  if (
    name === 'minimax_h3' ||
    name === 'minimax_h3_v2' ||
    name === 'minimax_h3_omni' ||
    name === 'minimax_h3-文生' ||
    name === 'minimax_h3-图生'
  ) {
    return true
  }
  // 有赞 wan-3.0-yz（2026-11-18 上架，公开名带 yz 后缀区分渠道）：
  // 上游新上架的独立模型，按**秒**计费（720P ¥0.20/秒、1080P ¥0.25/秒）。
  //
  // ⚠️ 必须单列且用**精确匹配**：它不以 "wan3.0-video" 开头（是连字符的
  // "wan-3.0-yz"），不登记就会落进末尾的按次兜底 —— 广场会把 ¥0.20/秒 的牌价
  // 挂在「/次」下面，客户按次理解就是错价（每条只收 ¥0.20，实际要按秒算）。
  //
  // ⚠️ 也不能用 startsWith('wan-3.0')：那会把 wan-3.0-pro（按条计费，
  // 本来就是 /次）和 wan-3.0-特惠（按次）一起翻成 /秒。
  if (name === 'wan-3.0-yz') {
    return true
  }
  // 有赞 hk-wan3（2026-11-20 上广场）：WAN3 官渠，按**秒**计费
  // （480P ¥0.18 / 720P ¥0.25 / 1080P ¥0.48），参考视频不额外收费。
  // 与 wan-3.0-yz 同样必须精确匹配：不能用 startsWith('wan-3.0')，
  // 否则 wan-3.0-pro（按条）会被误显示成 /秒。
  if (name === 'hk-wan3') {
    return true
  }
  // 有赞 seedance-2.5-kivo（2026-11-30 上广场）：SD2.5 按秒稳定线路，
  // 按**秒**计费（480P ¥0.25 / 720P ¥0.40 / 1080P ¥1.05），参考视频不额外收费。
  // ⚠️ 必须精确匹配：不能用 startsWith('seedance-2.5') —— T3-seedance-2.5（按次）
  // 与 seedance-2.5-plus / -wx 等相近名都是不同商品，前缀匹配会把「/次」翻成「/秒」。
  if (name === 'seedance-2.5-kivo') {
    return true
  }
  // 有赞 happywan / happywan-prime（2026-12-08 上广场）：多模态参考线路，
  // 按**秒**计费（happywan 480P ¥0.18 / 720P ¥0.31 / 1080P ¥0.57，
  // prime 0.258 / 0.466 / 0.869；**参考视频秒数也计费**）。
  // ⚠️ 精确匹配：-prime 是另一件商品，前缀写错会把「/次」翻成「/秒」。
  if (name === 'happywan' || name === 'happywan-prime') {
    return true
  }
  // 有赞 happywan-orbi / z-happywan-prime（2026-12-18 上广场）：
  // 按**输出秒数** × 分辨率档计费（参考视频不另计时长）；
  // happywan-orbi 480P ¥0.166 / 720P ¥0.235 / 1080P ¥0.327，
  // z-happywan-prime 480P ¥0.206 / 720P ¥0.284 / 1080P ¥0.401（元/秒）。
  if (name === 'happywan-orbi' || name === 'z-happywan-prime') {
    return true
  }
  // kling-4.5-preview（2027-01-01 上广场）：可灵 4.5 Preview 聚合商品
  // （MegaAI 优先、客美兑底），按**秒** + 分辨率档计费
  // （480P ¥0.3 / 1080P ¥1，元/秒）。精确匹配：上游 kling-4.5 /
  // T1/T2/T3-kling-4.5 等变体不上广场，不能前缀匹配。
  if (name === 'kling-4.5-preview') {
    return true
  }
  return (
    name.startsWith('wan3.0-video') ||
    name.startsWith('wan3.0-smart') ||
    name.startsWith('wan2.7-r2v') ||
    name.startsWith('autodl:')
  )
}

// ----------------------------------------------------------------------------
// Display name overrides for the Model Square. The actual model_name used in
// API calls, URLs, and copy-to-clipboard behavior is left unchanged.
// ----------------------------------------------------------------------------
const MODEL_DISPLAY_NAME_OVERRIDES: Record<string, string> = {
  'kimi-for-coding': 'kimi-k2.7',
  // sd2.5 慢速满血版实际支持 30 秒（youkou 模型 id 仍保留 "20秒内" 以便路由）
  'sd2.5慢速20秒内排队满血版': 'sd2.5慢速30秒内排队满血版',
  // CapCut 满血档：对外 API 名保持 cp-seedance-2.0 / cp-seedance-2.5
  // （渠道、abilities、manwu adaptor 白名单都按这两个名字匹配），
  // 只在模型广场展示「满血」。
  'cp-seedance-2.0': 'cp-seedance-2.0满血',
  'cp-seedance-2.5': 'cp-seedance-2.5满血',
}

/** Channel namespace prefixes hidden from the user-facing display name. */
const HIDDEN_CHANNEL_PREFIXES = ['autodl:']

/**
 * Get the user-facing display name for a model. Falls back to the internal
 * model_name when no override is configured. Channel namespace prefixes
 * (e.g. `autodl:`) are stripped for readability; the raw model_name is
 * still used for API calls and copy-to-clipboard.
 */
export function getModelDisplayName(model: PricingModel): string {
  const override = MODEL_DISPLAY_NAME_OVERRIDES[model.model_name]
  if (override) return override
  for (const prefix of HIDDEN_CHANNEL_PREFIXES) {
    if (model.model_name.startsWith(prefix)) {
      return model.model_name.slice(prefix.length)
    }
  }
  return model.model_name
}

// ----------------------------------------------------------------------------
// Description fallbacks for the Model Square. Used only when the backend
// provides neither a model description nor a vendor description, so admin
// customizations in the models/vendors tables always take precedence.
// ----------------------------------------------------------------------------
const MODEL_DESCRIPTION_KEYS: Record<string, string> = {
  'wan2.7-r2v':
    'Reference-to-video generation with image, video, and audio references. Supports 720P/1080P and 2-15s output; reference-video requests support 2-10s.',
  'autodl:minimax-h3-text-to-video':
    'Text-to-video, no reference image needed. Duration 1-15s; 480p/768p in vertical, horizontal and 1:1. Billed per second.',
  'autodl:minimax-h3-lightx2v-v5':
    'Multi-reference video, 1-9 reference images required. Duration 1-10s; 480p/768p in vertical, horizontal and 1:1. Supports seed. Billed per second.',
  'autodl:minimax-h3-lightx2v-v5-15s':
    'Multi-reference video, 15s version, 1-9 reference images required. Duration 1-15s; 480p/768p in vertical, horizontal and 1:1. Supports seed. Billed per second.',
  'autodl:minimax-h3-b99-12s':
    'Multi-reference video, 12s version, 1-9 reference images required. Duration 1-12s; 736p only in vertical, horizontal and 1:1. Supports seed. Billed per second.',
  'autodl:minimax-h3-u24':
    'Multi-reference video with audio, quality-priority variant. Requires 1-9 images and accepts up to 3 audio tracks; duration 1-15s; 480p/768p in vertical, horizontal and 1:1; seed accepts 0.',
  'autodl:minimax-h3-u08':
    'Multi-reference video with audio, speed-priority variant. Requires 1-9 images and accepts up to 3 audio tracks; duration 1-15s; 480p/768p in vertical, horizontal and 1:1; seed accepts 0.',
  'autodl:minimax-h3-image-audio-10s':
    'Multi-reference video with audio, 10-second variant. Images and audio are optional; up to 9 images and 3 audio tracks; duration 1-10s; 480p/768p/1080p in vertical and horizontal.',
  'autodl:minimax-h3-image-audio-15s':
    'Multi-reference video with audio, 15-second variant. Images and audio are optional; up to 9 images and 3 audio tracks; duration 1-15s; 480p/768p in vertical and horizontal; no 1080p.',
  'autodl:minimax-h3-lipsync':
    'Single-image audio-synchronized video with automatic lip sync. Requires exactly one image and one audio track; uses audio_duration for 1-15s; supports 480p/768p/1080p and has no prompt field.',
}

/**
 * i18n key for the H3 resolution tier note. ASCII-only on purpose: the
 * project convention is English source strings as keys, and non-ASCII keys
 * silently miss at runtime (t() falls back to the raw key).
 *
 * Tiers: 480p/736p base (¥0.10/s), 768p 720p-tier (×1.2 = ¥0.12/s),
 * 1080p ×2.0 = ¥0.20/s. Formula: ModelPrice × seconds × size ratio.
 */
export const H3_RESOLUTION_TIER_NOTE = 'h3ResolutionTierNote'

const H3_RESOLUTION_TIERED_MODELS = [
  'autodl:minimax-h3-text-to-video',
  'autodl:minimax-h3-lightx2v-v5',
  'autodl:minimax-h3-lightx2v-v5-15s',
  'autodl:minimax-h3-b99-12s',
]

/**
 * Names of the four H3 workflows that share the same resolution tier table.
 */
export function getResolutionTieredModels(): string[] {
  return [...H3_RESOLUTION_TIERED_MODELS]
}

/**
 * Per-model resolution tier note shown in the Model Square detail drawer.
 * Returns the note for the four H3 workflows, null for everything else so
 * callers can fall back to existing description rendering.
 */
export function getResolutionTierNoteKey(model: PricingModel): string | null {
  if (H3_RESOLUTION_TIERED_MODELS.includes(model.model_name ?? '')) {
    return H3_RESOLUTION_TIER_NOTE
  }
  return null
}

/**
 * Get the translated fallback description key for a model, or null when the
 * model has no curated fallback. Callers should prefer backend data:
 * `model.description || (fallback && t(fallback)) || model.vendor_description`.
 */
export function getModelDescriptionKey(model: PricingModel): string | null {
  return MODEL_DESCRIPTION_KEYS[model.model_name] || null
}

/**
 * Get concise capability badges for Model Square cards. These are deliberately
 * separate from the description so the key differences remain visible even
 * when an administrator has configured a custom model description.
 */
export function getModelHighlightKeys(model: PricingModel): string[] {
  switch (model.model_name) {
    case 'autodl:minimax-h3-u24':
      return [
        'Quality priority',
        '1-15s',
        '1-9 images required',
        'Up to 3 audio tracks',
        '1:1 supported',
        'Seed starts at 0',
      ]
    case 'autodl:minimax-h3-u08':
      return [
        'Speed priority',
        '1-15s',
        '1-9 images required',
        'Up to 3 audio tracks',
        '1:1 supported',
        'Seed starts at 0',
      ]
    case 'autodl:minimax-h3-image-audio-10s':
      return [
        'Images/audio optional',
        '1-10s',
        'Up to 9 images',
        'Up to 3 audio tracks',
        '1080p supported',
        'No 1:1',
      ]
    case 'autodl:minimax-h3-image-audio-15s':
      return [
        'Images/audio optional',
        '1-15s',
        'Up to 9 images',
        'Up to 3 audio tracks',
        'Up to 768p',
        'No 1080p',
      ]
    case 'autodl:minimax-h3-lipsync':
      return [
        'Auto lip sync',
        '1 image + 1 audio required',
        '1-15s via audio_duration',
        '1080p supported',
        'No prompt',
      ]
    // hk-wan3 是当前唯一不收参考视频时长的档位：上游只按输出秒数计费，
    // 参考视频不额外收钱（客美 tj 是「输出秒数 + 参考视频秒数」合并计费）。
    // 这条差异直接影响客户成本，排在高亮列表第一位。
    case 'hk-wan3':
      return [
        'Reference video is free',
        '4-30s',
        '1080p supported',
        '1:1 supported',
      ]
    // seedance-2.5-kivo：同 hk-wan3，参考视频不额外收费（上游 none/present 同价），
    // 但素材上限更宽（30 图 / 10 视频 / 10 音频）。
    case 'seedance-2.5-kivo':
      return [
        'Reference video is free',
        '4-30s',
        '1080p supported',
        '21:9 supported',
      ]
    default:
      return []
  }
}
