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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import {
  buildCanvasKeyPayload,
  markProvisioned,
  recentlyProvisioned,
} from '@/features/canvas/provision'

describe('canvas key provisioning', () => {
  test('auto-created key only binds the group', () => {
    const payload = buildCanvasKeyPayload('vip', 'Canvas · vip')
    assert.equal(payload.group, 'vip')
    assert.equal(payload.name, 'Canvas · vip')
    // 密钥本身不设额度上限：额度由用户余额决定，画布不该再套一层。
    assert.equal(payload.unlimited_quota, true)
    // 模型范围由后台「画布模型」清单决定，不在密钥上写白名单。
    assert.equal(payload.model_limits_enabled, false)
    assert.equal(payload.model_limits, '')
    assert.equal(payload.expired_time, -1)
  })

  test('cooldown keeps reloads from creating more keys', () => {
    const store = new Map<string, string>()
    const storage = {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => void store.set(key, value),
    }
    const now = 1_700_000_000_000
    markProvisioned('vip', now, storage)
    assert.equal(recentlyProvisioned('vip', now + 60_000, storage), true)
    // 10 分钟窗口过后允许再补一次（密钥可能已被用户删掉）。
    assert.equal(
      recentlyProvisioned('vip', now + 10 * 60 * 1000 + 1, storage),
      false
    )
    // 没打过标记的分组不受影响。
    assert.equal(recentlyProvisioned('default', now, storage), false)
  })
})
