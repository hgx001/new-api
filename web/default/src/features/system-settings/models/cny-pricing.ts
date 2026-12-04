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

// 后台「模型定价」页的**按次 / 按秒固定价**用人民币输入。
//
// 为什么要这一层换算（2026-12-03 用户诉求）：
// ModelPrice 内部存的是**美元等值**（对外价 ÷ 充值单价），后台表格与编辑框
// 直接显示 0.0230137 这种数字，改一次价要先在心里除一遍 7.3 —— 运营很难改、
// 也容易改错（我们每次改价都得在 SQL 里写 `5.0 / Price`）。
//
// 这里只做**输入/显示口径**的换算，内部存储与计费链路一个字都不改：
//
//	显示：人民币 = 美元等值 × 充值单价（options.Price）
//	输入：美元等值 = 人民币 ÷ 充值单价
//
// 换算必须用 **options.Price**（充值单价），不能用展示用的 usd_exchange_rate：
// 客户实付 = 额度消耗 × Price，所以只有用同一个 Price 换算，
// 「后台填 ¥5.00 → 实付 ¥5.00」才严格成立（充值单价改了也不会漂移）。
//
// ⚠️ **只适用于按次 / 按秒固定价**（ModelPrice 里的价格型键）：
// token 类单价（model_ratio / input / output price per 1M tokens）是
// **美元语义**，后端计费公式直接按美元算，换成人民币会让计费整体错 7.3 倍，
// 所以那一类**保持美元不动**。
// 表达式动态定价（tiered_expr）里的数字同样是美元语义，也不动。

import { formatPricingNumber } from './pricing-format'

/** 充值单价兜底值：options.Price 没加载到时用它（生产值 7.3）。 */
export const DEFAULT_PRICE_RATE = 7.3

/**
 * normalizePriceRate 归一换算汇率。
 *
 * 非法值（0 / 负数 / NaN）一律回落到默认值：除以 0 会写出 Infinity，
 * 存进 ModelPrice 就是一条毒配置（计费直接 NaN）。
 */
export function normalizePriceRate(rate: unknown): number {
  const value = Number(rate)
  if (!Number.isFinite(value) || value <= 0) return DEFAULT_PRICE_RATE
  return value
}

/** 美元等值 → 人民币文本（后台显示 / 输入框初值）。 */
export function usdToCny(usd: string | number | undefined | null, rate: number): string {
  if (usd === undefined || usd === null || usd === '') return ''
  const value = Number(usd)
  if (!Number.isFinite(value)) return ''
  return formatPricingNumber(value * normalizePriceRate(rate))
}

/**
 * 人民币文本 → 美元等值（保存进 ModelPrice 的值）。
 *
 * ⚠️ 这里**不**用 formatPricingNumber：它按 12 位小数截断，会把
 * 0.023013698630136987 截成 0.023013698630 —— 后台每保存一次，
 * 存储精度就降一档（实付差 1e-12 元，可忽略但没有理由损失精度）。
 * 这里用 JS 的最短精确表示（String(double)），保证「除一次」的精确值原样存下。
 */
export function cnyToUsd(cny: string | number | undefined | null, rate: number): string {
  if (cny === undefined || cny === null || cny === '') return ''
  const value = Number(cny)
  if (!Number.isFinite(value)) return ''
  return String(value / normalizePriceRate(rate))
}

/**
 * formatCnyAmount 把人民币数字格式化成带 ¥ 的短文本（表格列用）。
 *
 * 保留最多 6 位小数并去掉尾零：0.168 而不是 0.168000000000。
 */
export function formatCnyAmount(cny: string | number | undefined | null): string {
  if (cny === undefined || cny === null || cny === '') return ''
  const value = Number(cny)
  if (!Number.isFinite(value)) return ''
  return `¥${formatPricingNumber(value)}`
}
