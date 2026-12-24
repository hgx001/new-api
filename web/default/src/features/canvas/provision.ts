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
import type { ApiKeyFormData } from '@/features/keys/types'

/**
 * 画布自动补的密钥。
 *
 * 只绑清单要求的那一个分组，好让用户不用先去「API 密钥」页建密钥就能用画布；
 * 额度仍然是用户自己的余额在扣，这里不限额度只是说这条密钥本身不额外设上限。
 * 哪些模型能用由后台的「画布模型」清单决定，不在这条密钥上写模型白名单。
 */
export function buildCanvasKeyPayload(
  group: string,
  name: string
): ApiKeyFormData {
  return {
    name,
    remain_quota: 0,
    expired_time: -1,
    unlimited_quota: true,
    model_limits_enabled: false,
    model_limits: '',
    allow_ips: '',
    group,
    cross_group_retry: false,
  }
}

/** 自动补建的冷却窗口：同一个分组这段时间内不再补建，避免刷新页面刷出一堆密钥。 */
const PROVISION_COOLDOWN_MS = 10 * 60 * 1000

/** 冷却标记只需要读写的存储；取不到时（隐私模式、非浏览器环境）当作没标记。 */
type ProvisionStorage = Pick<Storage, 'getItem' | 'setItem'>

function provisionStorage(): ProvisionStorage | undefined {
  try {
    return window.sessionStorage
  } catch {
    return undefined
  }
}

function provisionMarkKey(group: string) {
  return `canvas:provisioned:${group}`
}

export function recentlyProvisioned(
  group: string,
  now: number = Date.now(),
  storage: ProvisionStorage | undefined = provisionStorage()
): boolean {
  if (!storage) return false
  try {
    const raw = storage.getItem(provisionMarkKey(group))
    const at = raw ? Number(raw) : Number.NaN
    return Number.isFinite(at) && now - at < PROVISION_COOLDOWN_MS
  } catch {
    return false
  }
}

export function markProvisioned(
  group: string,
  now: number = Date.now(),
  storage: ProvisionStorage | undefined = provisionStorage()
): void {
  if (!storage) return
  try {
    storage.setItem(provisionMarkKey(group), String(now))
  } catch {
    // 存不了就退化成每次进页面各试一次，不影响功能。
  }
}
