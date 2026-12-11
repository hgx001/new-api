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
import i18next from 'i18next'
import { useState, useCallback } from 'react'
import { toast } from 'sonner'

import {
  calculateAmount,
  calculateStripeAmount,
  calculateWaffoPancakeAmount,
  requestPayment,
  requestStripePayment,
  isApiSuccess,
} from '../api'
import { PAYMENT_TYPES } from '../constants'
import {
  isStripePayment,
  isWaffoPancakePayment,
  submitPaymentForm,
} from '../lib'

// ============================================================================
// Payment Hook
// ============================================================================

export function usePayment() {
  const [amount, setAmount] = useState<number>(0)
  const [calculating, setCalculating] = useState(false)
  const [processing, setProcessing] = useState(false)

  // Calculate payment amount
  const calculatePaymentAmount = useCallback(
    async (topupAmount: number, paymentType: string) => {
      try {
        setCalculating(true)

        const isStripe = isStripePayment(paymentType)
        const isPancake = isWaffoPancakePayment(paymentType)
        let response: Awaited<ReturnType<typeof calculateAmount>>
        if (isStripe) {
          response = await calculateStripeAmount({ amount: topupAmount })
        } else if (isPancake) {
          response = await calculateWaffoPancakeAmount({ amount: topupAmount })
        } else {
          response = await calculateAmount({ amount: topupAmount })
        }

        if (isApiSuccess(response) && response.data) {
          const calculatedAmount = Number.parseFloat(response.data)
          setAmount(calculatedAmount)
          return calculatedAmount
        }

        // Don't show error for calculation, just set to 0
        setAmount(0)
        return 0
      } catch {
        setAmount(0)
        return 0
      } finally {
        setCalculating(false)
      }
    },
    []
  )

  // Process payment
  const processPayment = useCallback(
    async (topupAmount: number, paymentType: string) => {
      try {
        setProcessing(true)

        const isStripe = isStripePayment(paymentType)
        const amount = Math.floor(topupAmount)

        const response = isStripe
          ? await requestStripePayment({
              amount,
              payment_method: 'stripe',
            })
          : await requestPayment({
              amount,
              payment_method: paymentType,
            })

        if (!isApiSuccess(response)) {
          toast.error(response.message || i18next.t('Payment request failed'))
          return false
        }

        // Handle Stripe payment
        if (isStripe && response.data?.pay_link) {
          window.open(response.data.pay_link as string, '_blank')
          toast.success(i18next.t('Redirecting to payment page...'))
          return true
        }

        // Handle non-Stripe payment
        if (!isStripe && response.data) {
          const url = 'url' in response ? response.url : undefined
          if (url) {
            if (paymentType === PAYMENT_TYPES.ALIPAY) {
              const checkoutUrl = new URL(url)
              if (
                checkoutUrl.protocol !== 'https:' ||
                !['openapi.alipay.com', 'openapi.alipaydev.com'].includes(
                  checkoutUrl.hostname
                )
              ) {
                toast.error(i18next.t('Invalid payment redirect URL'))
                return false
              }
              window.location.assign(checkoutUrl.href)
            } else if (paymentType === PAYMENT_TYPES.HUIFU) {
              // 汇付斗拱「统一收银台」：后端返回收银台跳转地址（jump_url），
              // 浏览器直接跳转过去付款，额度只由异步通知入账。
              const cashierUrl = new URL(url)
              if (
                cashierUrl.protocol !== 'https:' ||
                !(
                  cashierUrl.hostname === 'huifu.com' ||
                  cashierUrl.hostname.endsWith('.huifu.com')
                )
              ) {
                toast.error(i18next.t('Invalid payment redirect URL'))
                return false
              }
              // 记住这笔订单号：收银台是整页跳转，回跳后用它主动查单，
              // 避免异步通知延迟/丢失时用户已付款却一直显示未到账。
              window.sessionStorage.setItem(
                'huifu_pending_trade_no',
                String('trade_no' in response.data ? response.data.trade_no : '')
              )
              window.location.assign(cashierUrl.href)
            } else {
              submitPaymentForm(url, response.data)
            }
            toast.success(i18next.t('Redirecting to payment page...'))
            return true
          }
        }

        return false
      } catch {
        toast.error(i18next.t('Payment request failed'))
        return false
      } finally {
        setProcessing(false)
      }
    },
    []
  )

  return {
    amount,
    calculating,
    processing,
    calculatePaymentAmount,
    processPayment,
    setAmount,
  }
}
