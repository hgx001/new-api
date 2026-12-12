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
import { api } from '@/lib/api'

import type {
  RedemptionRequest,
  PaymentRequest,
  AmountRequest,
  AffiliateTransferRequest,
  ApiResponse,
  TopupInfoResponse,
  RedemptionResponse,
  AmountResponse,
  PaymentResponse,
  StripePaymentResponse,
  WechatPaymentResponse,
  WechatPaymentStatusResponse,
  HuifuPaymentStatusResponse,
  HuifuCashierInfoResponse,
  AffiliateCodeResponse,
  AffiliateTransferResponse,
  BillingHistoryResponse,
  CompleteOrderRequest,
  CreemPaymentRequest,
  CreemPaymentResponse,
  WaffoPaymentRequest,
  WaffoPaymentResponse,
  WaffoPancakePaymentRequest,
  WaffoPancakePaymentResponse,
} from './types'

// ============================================================================
// Wallet API Functions
// ============================================================================

/**
 * Check if API response is successful
 */
export function isApiSuccess(response: ApiResponse): boolean {
  return response.success === true || response.message === 'success'
}

/**
 * Get topup configuration info
 */
export async function getTopupInfo(): Promise<TopupInfoResponse> {
  const res = await api.get('/api/user/topup/info')
  return res.data
}

/**
 * Redeem a topup code
 */
export async function redeemTopupCode(
  request: RedemptionRequest
): Promise<RedemptionResponse> {
  const res = await api.post('/api/user/topup', request)
  return res.data
}

/**
 * Calculate payment amount for regular payment
 */
export async function calculateAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for Stripe payment
 */
export async function calculateStripeAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/stripe/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request regular payment
 */
export async function requestPayment(
  request: PaymentRequest
): Promise<PaymentResponse> {
  const res = await api.post('/api/user/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  const paymentData: unknown = res.data.data
  const nestedUrl =
    typeof paymentData === 'object' &&
    paymentData !== null &&
    'url' in paymentData &&
    typeof paymentData.url === 'string'
      ? paymentData.url
      : undefined
  const responseUrl =
    typeof res.data.url === 'string'
      ? res.data.url
      : (res as unknown as { url?: string }).url

  return {
    ...res.data,
    url: responseUrl || nestedUrl,
  }
}

/**
 * Request WeChat Pay (official Native / QR) payment.
 *
 * Returns a `code_url` (weixin://wxpay/bizpayurl?...). The caller renders it as a
 * QR code and polls {@link queryWechatPayment} until the order is paid.
 */
export async function requestWechatPayment(
  request: PaymentRequest
): Promise<WechatPaymentResponse> {
  const res = await api.post('/api/user/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Poll one WeChat Pay order.
 *
 * The backend queries the payment gateway when the local order is still pending,
 * so a delayed or lost asynchronous notification does not leave the user paid
 * but uncredited. Crediting stays idempotent on the server side.
 */
export async function queryWechatPayment(
  tradeNo: string
): Promise<WechatPaymentStatusResponse> {
  const res = await api.post(
    '/api/user/wechat/query',
    { trade_no: tradeNo },
    { skipBusinessError: true } as Record<string, unknown>
  )
  return res.data
}

/**
 * 查询一笔汇付收银台订单。
 *
 * 汇付是整页跳转，回跳后本地订单可能仍是 pending（异步通知延迟/丢失）。
 * 后端在本地 pending 时主动向汇付查单，查单响应同样验签，入账走与回调相同的幂等函数。
 */
export async function queryHuifuPayment(
  tradeNo: string
): Promise<HuifuPaymentStatusResponse> {
  const res = await api.post(
    '/api/user/huifu/query',
    { trade_no: tradeNo },
    { skipBusinessError: true } as Record<string, unknown>
  )
  return res.data
}

/**
 * 取自有品牌收银台的展示信息。
 *
 * 只读接口：查一次汇付的预下单信息（金额/倒计时/商户名），并生成二维码内容。
 * 订单归属由后端校验，前端拿不到别人的订单。
 */
export async function fetchHuifuCashierInfo(params: {
  tradeNo: string
  preOrderId: string
}): Promise<HuifuCashierInfoResponse> {
  const res = await api.get('/api/user/huifu/cashier/info', {
    params: {
      trade_no: params.tradeNo,
      pre_order_id: params.preOrderId,
    },
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Stripe payment
 */
export async function requestStripePayment(
  request: PaymentRequest
): Promise<StripePaymentResponse> {
  const res = await api.post('/api/user/stripe/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Creem payment
 */
export async function requestCreemPayment(
  request: CreemPaymentRequest
): Promise<CreemPaymentResponse> {
  const res = await api.post('/api/user/creem/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Waffo payment
 */
export async function requestWaffoPayment(
  request: WaffoPaymentRequest
): Promise<WaffoPaymentResponse> {
  const res = await api.post('/api/user/waffo/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Calculate payment amount for Waffo Pancake payment
 */
export async function calculateWaffoPancakeAmount(
  request: AmountRequest
): Promise<AmountResponse> {
  const res = await api.post('/api/user/waffo-pancake/amount', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Request Waffo Pancake payment
 */
export async function requestWaffoPancakePayment(
  request: WaffoPancakePaymentRequest
): Promise<WaffoPancakePaymentResponse> {
  const res = await api.post('/api/user/waffo-pancake/pay', request, {
    skipBusinessError: true,
  } as Record<string, unknown>)
  return res.data
}

/**
 * Get affiliate code
 */
export async function getAffiliateCode(): Promise<AffiliateCodeResponse> {
  const res = await api.get('/api/user/aff')
  return res.data
}

/**
 * Transfer affiliate quota to balance
 */
export async function transferAffiliateQuota(
  request: AffiliateTransferRequest
): Promise<AffiliateTransferResponse> {
  const res = await api.post('/api/user/aff_transfer', request)
  return res.data
}

/**
 * Get billing history for current user
 */
export async function getUserBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup/self?${params.toString()}`)
  return res.data
}

/**
 * Get billing history for all users (admin only)
 */
export async function getAllBillingHistory(
  page: number,
  pageSize: number,
  keyword?: string
): Promise<ApiResponse<BillingHistoryResponse>> {
  const params = new URLSearchParams({
    p: page.toString(),
    page_size: pageSize.toString(),
  })
  if (keyword) {
    params.append('keyword', keyword)
  }
  const res = await api.get(`/api/user/topup?${params.toString()}`)
  return res.data
}

/**
 * Complete a pending order (admin only)
 */
export async function completeOrder(
  request: CompleteOrderRequest
): Promise<ApiResponse> {
  const res = await api.post('/api/user/topup/complete', request)
  return res.data
}
