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

/** 后端未下发目标白名单时的兜底（与后端 Promo25ManualTargets 同序，首个为默认目标）。 */
export const PROMO25_TARGET_FALLBACK = [
  'seedance-2.6-flash-m1',
  'z-seedance-2.6',
  'seedance2.5-特惠',
] as const

/** 每个候选目标的「渠道与物理能力」说明键（i18n key，不写死在组件里）。 */
export const PROMO25_TARGET_DETAIL_KEYS: Record<string, string> = {
  'seedance-2.6-flash-m1': 'MegaAI · SD 2.6 Flash m1 · 4–30s · 720p delivery',
  'z-seedance-2.6':
    'Youzan · SD 2.6 Flash · 5–30s · fixed 720p (current resident)',
  'seedance2.5-特惠': 'Youzan native mw-sd2.5-flash · bypass resident reroute',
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
  // 后台未配目标时默认选中第一个候选（seedance-2.6-flash-m1）
  const target = policy?.promo25_manual_target || targets[0] || ''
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
