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

/**
 * 待确认的汇付订单记录。
 *
 * 汇付是整页跳转（下单页 → 收银台 → 回跳钱包页），异步通知可能延迟或丢失，
 * 所以跳转前把订单号记下来，回跳时主动查一次单（后端验签后走与回调相同的幂等入账）。
 *
 * 记录带**时间戳**是为了别无限期地查死单：汇付预下单窗口默认 10 分钟，
 * 过期后这笔订单不可能再付款，每次进钱包页都去问一遍汇付纯属浪费上游额度。
 */

const STORAGE_KEY = 'huifu_pending_trade_no'

/** 超过这个时间就不再主动查单（毫秒）。汇付预下单窗口默认 10 分钟，留足余量。 */
const PENDING_MAX_AGE_MS = 30 * 60 * 1000

interface PendingRecord {
  trade_no: string
  created_at: number
}

/**
 * 记下这笔待确认的订单。
 *
 * 存 JSON 而不是裸字符串，是为了带上时间戳；
 * 读的时候兼容旧的裸字符串格式（升级过程中的浏览器里可能还留着）。
 */
export function rememberPendingHuifuOrder(tradeNo: string): void {
  if (!tradeNo) return
  const record: PendingRecord = { trade_no: tradeNo, created_at: Date.now() }
  try {
    window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(record))
  } catch {
    // sessionStorage 不可用（隐私模式/配额满）：放弃主动查单，走异步通知兜底。
  }
}

/**
 * 取回待确认的订单号。
 *
 * 超过有效期、格式非法、或查过仍无结论 —— 一律返回空，让调用方不再查。
 * 读一次就清掉：查单本身是幂等的，但没必要在每次进钱包页都重复问汇付。
 */
export function takePendingHuifuOrder(): string {
  let raw: string | null = null
  try {
    raw = window.sessionStorage.getItem(STORAGE_KEY)
  } catch {
    return ''
  }
  if (!raw) return ''

  try {
    window.sessionStorage.removeItem(STORAGE_KEY)
  } catch {
    // 忽略
  }

  // 兼容旧格式：裸 trade_no 字符串。
  if (!raw.startsWith('{')) {
    return raw
  }

  try {
    const record = JSON.parse(raw) as PendingRecord
    if (!record?.trade_no) return ''
    if (Date.now() - (record.created_at ?? 0) > PENDING_MAX_AGE_MS) {
      return ''
    }
    return record.trade_no
  } catch {
    return ''
  }
}

/**
 * 清掉待确认订单记录。
 *
 * 收银台页发现预下单已过期时调用：这笔订单不可能再付款，
 * 没必要回钱包页时还去问一遍汇付。
 */
export function clearPendingHuifuOrder(): void {
  try {
    window.sessionStorage.removeItem(STORAGE_KEY)
  } catch {
    // 忽略
  }
}
