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
  applyCanvasCatalog,
  canvasCatalogIndex,
  missingCanvasGroups,
  parseCanvasCatalog,
  resolveCatalogGroups,
} from '@/lib/canvas-catalog'

describe('canvas catalog', () => {
  test('parses the status payload and drops junk entries', () => {
    const catalog = parseCanvasCatalog([
      { model: 'Seedream 4.5', capability: 'image' },
      { model: '  kimi-k2.8  ', capability: 'nonsense' },
      { model: 'Seedream 4.5', capability: 'video' },
      { model: '' },
      null,
      'Seedream 4.5',
    ])
    assert.deepEqual(catalog, [
      { model: 'Seedream 4.5', capability: 'image' },
      // 未知能力退回 text，重复模型只留第一份（管理员的顺序与手工设置都不能被覆盖）。
      { model: 'kimi-k2.8', capability: 'text' },
    ])
    assert.deepEqual(parseCanvasCatalog(undefined), [])
    assert.deepEqual(parseCanvasCatalog('{"entries":[]}'), [])
  })

  test('admin order is the display order', () => {
    const catalog = parseCanvasCatalog([
      { model: 'b', capability: 'image' },
      { model: 'a', capability: 'image' },
    ])
    assert.deepEqual(
      [...canvasCatalogIndex(catalog).entries()],
      [
        ['b', 0],
        ['a', 1],
      ]
    )
  })

  test('curated capabilities are filtered, unmentioned ones stay whole', () => {
    const catalog = parseCanvasCatalog([
      { model: 'Seedream 4.5', capability: 'image' },
    ])
    const models = [
      { name: 'gpt-6-luna', capability: 'text' as const },
      { name: 'h3-image', capability: 'image' as const },
      { name: 'Seedream 4.5', capability: 'image' as const },
    ]
    const applied = applyCanvasCatalog(catalog, models)
    // 图片只留清单里的那个并排到前面；清单没提到的文本保持全量。
    assert.deepEqual(
      applied.map((model) => model.name),
      ['Seedream 4.5', 'gpt-6-luna']
    )
  })

  test('empty catalog keeps every model in server order', () => {
    const models = [{ name: 'a', capability: 'text' as const }]
    assert.equal(applyCanvasCatalog([], models), models)
  })

  test('resolves only the groups the user may use', () => {
    const catalog = parseCanvasCatalog([
      { model: 'Seedream 4.5', capability: 'image' },
      { model: 'gpt-image-2.6-flare', capability: 'image' },
      { model: 'wan-3.0-yz', capability: 'video' },
    ])
    const groups = resolveCatalogGroups({
      catalog,
      pricing: [
        { model_name: 'Seedream 4.5', enable_groups: ['vip', 'default'] },
        { model_name: 'gpt-image-2.6-flare', enable_groups: ['all'] },
        { model_name: 'wan-3.0-yz', enable_groups: ['internal'] },
      ],
      // 用户可用分组里没有 internal，所以视频那个分组不要求建密钥。
      usableGroups: { vip: {}, default: {}, svip: {} },
      ownGroup: 'default',
    })
    assert.deepEqual(groups, ['vip', 'default'])
  })

  test('missing groups keep catalog order and skip owned ones', () => {
    assert.deepEqual(
      missingCanvasGroups(['vip', 'default'], ['default', ' svip ']),
      ['vip']
    )
    assert.deepEqual(
      missingCanvasGroups(['vip', 'default'], ['default', ' vip ']),
      []
    )
    assert.deepEqual(missingCanvasGroups(['vip'], ['vip']), [])
    assert.deepEqual(missingCanvasGroups([], ['vip']), [])
  })
})
