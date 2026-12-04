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
  cnyToUsd,
  DEFAULT_PRICE_RATE,
  formatCnyAmount,
  normalizePriceRate,
  usdToCny,
} from './cny-pricing'

describe('后台定价页的人民币换算', () => {
  test('美元等值 → 人民币：hk-wan3 480P 的 0.0230137 显示 ¥0.168', () => {
    assert.equal(usdToCny('0.023013698630136987', 7.3), '0.168')
    assert.equal(usdToCny('0.684931506849315', 7.3), '5')
  })

  test('人民币 → 美元等值：填 5 元存 0.6849315…', () => {
    const usd = cnyToUsd('5', 7.3)
    assert.equal(Number(usd).toFixed(6), '0.684932')
  })

  test('往返一致：显示什么，存回去换算回来还是同一个价', () => {
    for (const cny of ['0.168', '5', '0.025', '12.5']) {
      const usd = cnyToUsd(cny, 7.3)
      const back = Number(usdToCny(usd, 7.3))
      // 十进制小数在二进制里不是精确值，往返必然有 1e-16 级误差；
      // 真正的要求是「显示出来与填进去一致」。
      assert.ok(Math.abs(back - Number(cny)) < 1e-9, `¥${cny} 往返后应相等（实际 ${back}）`)
    }
  })

  test('存储不降精度：0.168 元应存成完整的美元等值', () => {
    assert.equal(cnyToUsd('0.168', 7.3), '0.023013698630136987')
  })

  test('汇率非法时回落到默认值，不写出 Infinity / NaN', () => {
    assert.equal(normalizePriceRate(0), DEFAULT_PRICE_RATE)
    assert.equal(normalizePriceRate(-1), DEFAULT_PRICE_RATE)
    assert.equal(normalizePriceRate(Number.NaN), DEFAULT_PRICE_RATE)
    assert.equal(normalizePriceRate(undefined), DEFAULT_PRICE_RATE)
    assert.equal(normalizePriceRate('7.3'), 7.3)
    assert.equal(cnyToUsd('5', 0), cnyToUsd('5', DEFAULT_PRICE_RATE))
  })

  test('空值与非法值不产生 "undefined" / "NaN" 文本', () => {
    assert.equal(usdToCny('', 7.3), '')
    assert.equal(usdToCny(undefined, 7.3), '')
    assert.equal(cnyToUsd('', 7.3), '')
    assert.equal(cnyToUsd('abc', 7.3), '')
    assert.equal(formatCnyAmount(''), '')
    assert.equal(formatCnyAmount('abc'), '')
  })

  test('表格展示带 ¥ 前缀', () => {
    assert.equal(formatCnyAmount('0.168'), '¥0.168')
    assert.equal(formatCnyAmount('5'), '¥5')
  })
})
