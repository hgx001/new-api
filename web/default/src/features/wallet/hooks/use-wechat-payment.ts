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
import { useState, useCallback, useRef, useEffect } from 'react'
import { toast } from 'sonner'

import { isApiSuccess, queryWechatPayment, requestWechatPayment } from '../api'

/** Poll interval while the QR code is on screen. */
const POLL_INTERVAL_MS = 2000
/** Give up after 5 minutes; WeChat Native orders are valid for 2 hours but users rarely wait. */
const POLL_TIMEOUT_MS = 5 * 60 * 1000

export interface WechatQrState {
  codeUrl: string
  tradeNo: string
  amount: string
}

/**
 * WeChat Pay (official Native channel) checkout for the PC web.
 *
 * Flow: create the order on the server -> the server returns `code_url` ->
 * render it as a QR code -> poll until paid. Only the server credits quota:
 * this hook never adds balance locally, it just refreshes user data.
 */
export function useWechatPayment() {
  const [processing, setProcessing] = useState(false)
  const [qr, setQr] = useState<WechatQrState | null>(null)
  const [paid, setPaid] = useState(false)
  const [polling, setPolling] = useState(false)
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const deadlineRef = useRef<number>(0)

  const stopPolling = useCallback(() => {
    if (timerRef.current) {
      clearTimeout(timerRef.current)
      timerRef.current = null
    }
    setPolling(false)
  }, [])

  useEffect(() => () => stopPolling(), [stopPolling])

  const poll = useCallback(
    async (tradeNo: string, onPaid?: () => void) => {
      if (Date.now() > deadlineRef.current) {
        stopPolling()
        toast.error(i18next.t('Payment not confirmed yet. Please check your order history later.'))
        return
      }
      try {
        const response = await queryWechatPayment(tradeNo)
        if (isApiSuccess(response) && response.data?.status === 'paid') {
          stopPolling()
          setPaid(true)
          toast.success(i18next.t('Payment successful'))
          onPaid?.()
          return
        }
      } catch {
        // Transient network/gateway errors: keep polling until the deadline.
      }
      timerRef.current = setTimeout(() => {
        void poll(tradeNo, onPaid)
      }, POLL_INTERVAL_MS)
    },
    [stopPolling]
  )

  const startWechatPayment = useCallback(
    async (amount: number, onPaid?: () => void) => {
      try {
        setProcessing(true)
        setPaid(false)
        const response = await requestWechatPayment({
          amount: Math.floor(amount),
          payment_method: 'wechat',
        })
        if (!isApiSuccess(response) || !response.data?.code_url) {
          toast.error(response.message || i18next.t('Payment request failed'))
          return false
        }
        const state: WechatQrState = {
          codeUrl: response.data.code_url,
          tradeNo: response.data.trade_no,
          amount: response.data.amount,
        }
        setQr(state)
        deadlineRef.current = Date.now() + POLL_TIMEOUT_MS
        setPolling(true)
        timerRef.current = setTimeout(() => {
          void poll(state.tradeNo, onPaid)
        }, POLL_INTERVAL_MS)
        return true
      } catch {
        toast.error(i18next.t('Payment request failed'))
        return false
      } finally {
        setProcessing(false)
      }
    },
    [poll]
  )

  const closeQr = useCallback(() => {
    stopPolling()
    setQr(null)
    setPaid(false)
  }, [stopPolling])

  return {
    processing,
    qr,
    paid,
    polling,
    startWechatPayment,
    closeQr,
  }
}
