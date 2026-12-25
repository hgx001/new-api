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

import type { VideoRoutePolicy } from '../api'
import {
  buildPromo25ManualView,
  PROMO25_TARGET_FALLBACK,
  PROMO25_TARGET_DETAIL_KEYS,
} from './promo25-manual-view'

function policy(overrides: Partial<VideoRoutePolicy> = {}): VideoRoutePolicy {
  return overrides as VideoRoutePolicy
}

describe('promo25 manual view', () => {
  test('每个兜底候选都有能力说明文案', () => {
    for (const model of PROMO25_TARGET_FALLBACK) {
      assert.ok(PROMO25_TARGET_DETAIL_KEYS[model], model)
    }
  })

  test('承载源模型或目标模型的渠道抽屉显示卡片，无关渠道不显示', () => {
    const on17 = buildPromo25ManualView(policy({}), 'z-seedance-2.6,hk-wan3')
    assert.equal(on17.isRelevant, true)
    const on33 = buildPromo25ManualView(
      policy({}),
      'seedance-2.6-flash-m1,seedance-2.6-m3'
    )
    assert.equal(on33.isRelevant, true)
    const on20 = buildPromo25ManualView(policy({}), 'seedance-2.0fast')
    assert.equal(on20.isRelevant, false)
    const unrelated = buildPromo25ManualView(policy({}), 'gpt-6.3-astra')
    assert.equal(unrelated.isRelevant, false)
  })

  test('开关状态与目标非空共同决定 on，并透传后台给的目标清单', () => {
    const customTargets = ['z-seedance-2.6', 'seedance2.5-特惠']
    const off = buildPromo25ManualView(
      policy({
        promo25_manual_enabled: false,
        promo25_manual_target: 'z-seedance-2.6',
        promo25_manual_targets: customTargets,
      }),
      'z-seedance-2.6'
    )
    assert.equal(off.on, false)
    assert.deepEqual(off.targets, customTargets)
    const on = buildPromo25ManualView(
      policy({
        promo25_manual_enabled: true,
        promo25_manual_target: 'z-seedance-2.6',
        promo25_manual_targets: customTargets,
      }),
      'z-seedance-2.6'
    )
    assert.equal(on.on, true)
    // 未配置目标时默认选中第一个候选（seedance-2.6-flash-m1）
    const defaulted = buildPromo25ManualView(policy({}), 'z-seedance-2.6')
    assert.equal(defaulted.target, 'seedance-2.6-flash-m1')
    assert.equal(defaulted.targets[0], 'seedance-2.6-flash-m1')
  })
})
