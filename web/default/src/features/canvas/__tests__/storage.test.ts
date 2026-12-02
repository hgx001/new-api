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
  canvasFrameSrc,
  canvasStorageNamespace,
} from '@/features/canvas/storage'

describe('canvas storage namespace', () => {
  test('storage is namespaced per account', () => {
    // 画布的 IndexedDB/localStorage 按源隔离、不按账号隔离：不带 ns 就会串号、
    // 还能读到上一个账号渠道里的 API Key。
    assert.equal(canvasStorageNamespace(28), '28')
    assert.equal(canvasStorageNamespace(undefined), '')
    assert.equal(canvasStorageNamespace(0), '')
    assert.equal(canvasStorageNamespace(Number.NaN), '')
  })

  test('frame url carries ns and a cache buster', () => {
    const src = canvasFrameSrc(28, 1_700_000_000_000)
    const params = new URL(src, 'https://api2.heibaidao.cn').searchParams
    assert.equal(params.get('ns'), '28')
    assert.equal(params.get('v'), '1700000000000')
    assert.ok(src.startsWith('/canvas-app/?'))

    // 未登录时至少不要带上空的 ns，画布会退回不带后缀的原名。
    const anonymous = canvasFrameSrc(undefined, 1)
    assert.equal(
      new URL(anonymous, 'https://api2.heibaidao.cn').searchParams.get('ns'),
      null
    )
  })
})
