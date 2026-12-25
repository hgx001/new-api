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
    const on20 = buildPromo25ManualView(
      policy({}),
      'seedance-2-5-flash,Nano Banana Pro'
    )
    assert.equal(on20.isRelevant, true)
    const unrelated = buildPromo25ManualView(policy({}), 'gpt-6.3-astra')
    assert.equal(unrelated.isRelevant, false)
  })

  test('开关状态与目标非空共同决定 on，并透传后台给的目标清单', () => {
    const customTargets = ['z-seedance-2.6', 'hk-wan3']
    const off = buildPromo25ManualView(
      policy({
        promo25_manual_enabled: false,
        promo25_manual_target: 'hk-wan3',
        promo25_manual_targets: customTargets,
      }),
      'hk-wan3'
    )
    assert.equal(off.on, false)
    assert.deepEqual(off.targets, customTargets)
    const on = buildPromo25ManualView(
      policy({
        promo25_manual_enabled: true,
        promo25_manual_target: 'hk-wan3',
        promo25_manual_targets: customTargets,
      }),
      'hk-wan3'
    )
    assert.equal(on.on, true)
  })
})
