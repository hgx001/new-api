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
import type { VideoRoutePolicy } from '../api'

/** 后端未下发目标白名单时的兜底（与后端 Promo25ManualTargets 同序）。 */
export const PROMO25_TARGET_FALLBACK = [
  'z-seedance-2.6',
  'seedance2.5-特惠',
  'seedance-2-5-flash',
  'seedance-2.0fast',
  'seedance-2-0',
  'wan3.0-video-px',
  'hk-wan3',
] as const

/** 每个候选目标的「渠道与物理能力」说明键（i18n key，不写死在组件里）。 */
export const PROMO25_TARGET_DETAIL_KEYS: Record<string, string> = {
  'z-seedance-2.6':
    'Youzan · SD 2.6 Flash · 5–30s · fixed 720p (current resident)',
  'seedance2.5-特惠': 'Youzan native mw-sd2.5-flash · bypass resident reroute',
  'seedance-2-5-flash': 'Manwu · Doubao 2.5 Flash · 4–30s · image refs only',
  'seedance-2.0fast': 'Manwu · Doubao 2.0 Fast · 4–15s · up to 9 images',
  'seedance-2-0': 'Manwu · Doubao 2.0 Standard · 4–15s · fixed 720p',
  'wan3.0-video-px': 'Youzan · Wan3.0 PX · per-clip cost · first frame only',
  'hk-wan3': 'Youzan · hk-wan3 · supports reference video and frames',
}

export type Promo25ManualView = {
  source: string
  target: string
  targets: string[]
  residentModel: string
  requestField: string
  /** 当前渠道抽屉是否承载本商品或任一候选目标。 */
  isRelevant: boolean
  /** 开关打开且目标非空。 */
  on: boolean
}

/**
 * 汇总 2.5 特惠手动优先卡片的展示状态。
 * 文案/开关真值都来自后端策略快照，前端不另维护一套目标枚举。
 */
export function buildPromo25ManualView(
  policy: VideoRoutePolicy | null,
  channelModels: string
): Promo25ManualView {
  const source = policy?.promo25_manual_source || 'seedance2.5-特惠'
  const targets =
    policy?.promo25_manual_targets && policy.promo25_manual_targets.length > 0
      ? policy.promo25_manual_targets
      : [...PROMO25_TARGET_FALLBACK]
  const target = policy?.promo25_manual_target ?? ''
  const owned = new Set(
    channelModels
      .split(',')
      .map((model) => model.trim())
      .filter(Boolean)
  )
  const isRelevant = [source, ...targets].some((model) => owned.has(model))
  return {
    source,
    target,
    targets,
    residentModel: policy?.promo25_manual_resident_model || 'z-seedance-2.6',
    requestField: policy?.promo25_manual_request_field || 'route_target',
    isRelevant,
    on: Boolean(policy?.promo25_manual_enabled) && target !== '',
  }
}
