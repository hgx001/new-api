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
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { QRCodeSVG } from 'qrcode.react'
import {
  AlertCircle,
  ArrowLeft,
  CheckCircle2,
  Clock,
  Loader2,
  Lock,
  QrCode,
  ShieldCheck,
  Smartphone,
} from 'lucide-react'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { fetchHuifuCashierInfo, queryHuifuPayment } from '../api'
import { clearPendingHuifuOrder } from '../lib/huifu-pending'
import type { HuifuCashierInfo } from '../types'
/**
 * 自有品牌收银台。
 *
 * 汇付的官方收银台页面由汇付托管，商户无法改它的样式，所以本站自己渲染这一页：
 * 金额、倒计时、订单信息、二维码全部由本站画出来，汇付只负责收款。
 *
 * 关键边界：**这一页不参与入账**。钱到账只认汇付的异步通知与主动查单（两者都验签），
 * 本页只负责「展示」和「轮询状态」。
 */

interface HuifuCashierPageProps {
  tradeNo: string
  preOrderId: string
  /** 支付成功后回到的地址（通常是钱包页） */
  backUrl: string
}

type CashierPhase = 'loading' | 'ready' | 'paid' | 'expired' | 'failed'

const POLL_INTERVAL_MS = 3000

/**
 * 把剩余秒数格式化成 mm:ss。
 *
 * 超过一小时用 h:mm:ss —— 汇付的收银台窗口一般是 10 分钟，但别写死假设。
 */
function formatCountdown(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds))
  const hours = Math.floor(safe / 3600)
  const minutes = Math.floor((safe % 3600) / 60)
  const seconds = safe % 60
  const pad = (value: number) => value.toString().padStart(2, '0')
  if (hours > 0) return `${hours}:${pad(minutes)}:${pad(seconds)}`
  return `${pad(minutes)}:${pad(seconds)}`
}

export function HuifuCashierPage({
  tradeNo,
  preOrderId,
  backUrl,
}: HuifuCashierPageProps) {
  const { t } = useTranslation()

  const [info, setInfo] = useState<HuifuCashierInfo | null>(null)
  const [phase, setPhase] = useState<CashierPhase>('loading')
  const [errorMessage, setErrorMessage] = useState<string>('')
  const [remaining, setRemaining] = useState(0)

  // 轮询定时器：用 ref 存，避免闭包捕获旧 state。
  const pollRef = useRef<ReturnType<typeof setInterval> | null>(null)
  const paidRef = useRef(false)

  const stopPolling = useCallback(() => {
    if (pollRef.current) {
      clearInterval(pollRef.current)
      pollRef.current = null
    }
  }, [])

  // 拉一次收银台信息（金额、倒计时、二维码内容）。
  useEffect(() => {
    let cancelled = false

    const load = async () => {
      const response = await fetchHuifuCashierInfo({
        tradeNo,
        preOrderId,
      })
      if (cancelled) return

      if (response.success !== true && response.message !== 'success') {
        setPhase('failed')
        setErrorMessage(
          typeof response.data === 'string' ? response.data : t('Failed to load checkout')
        )
        return
      }
      const payload = response.data
      if (!payload) {
        setPhase('failed')
        setErrorMessage(t('Failed to load checkout'))
        return
      }
      // 已支付的订单直接进成功态，不必再等轮询。
      if (payload.status === 'success') {
        paidRef.current = true
        // 已支付时后端只回状态与金额（不再去汇付拉展示信息），
        // 把它填进去，支付成功的页面上金额不该是「--」。
        if (payload.amount) {
          setInfo(payload)
        }
        setPhase('paid')
        return
      }
      setInfo(payload)
      const seconds = payload.remaining_seconds ?? 0
      setRemaining(seconds)
      // 页面在预下单过期后才打开：剩余时间为 0，直接进过期态，
      // 别让用户对着一个扫不动的二维码干等。
      if (seconds <= 0) {
        clearPendingHuifuOrder()
        setPhase('expired')
        return
      }
      setPhase('ready')
    }

    void load()
    return () => {
      cancelled = true
    }
  }, [preOrderId, t, tradeNo])

  // 倒计时。
  //
  // 归零 = 汇付侧预下单已过期（默认 10 分钟窗口），此时二维码不再能付，
  // 停止轮询并转「已过期」态。
  useEffect(() => {
    if (phase !== 'ready') return
    const timer = setInterval(() => {
      setRemaining((previous) => {
        if (previous <= 1) {
          stopPolling()
          // 这笔订单不可能再付款了，清掉待确认记录：
          // 回钱包页时不用再白问汇付一次。
          clearPendingHuifuOrder()
          setPhase('expired')
          return 0
        }
        return previous - 1
      })
    }, 1000)
    return () => clearInterval(timer)
  }, [phase, stopPolling])

  // 轮询支付状态。
  //
  // 入账只由汇付侧完成（异步通知或后端主动查单），前端轮询只是**读**状态，
  // 用来把「已支付」及时反馈给用户，不会自己加额度。
  useEffect(() => {
    if (phase !== 'ready') return

    const poll = async () => {
      try {
        const response = await queryHuifuPayment(tradeNo)
        const status = response.data?.status
        if (status === 'paid' && !paidRef.current) {
          paidRef.current = true
          stopPolling()
          setPhase('paid')
        }
      } catch {
        // 轮询失败不打扰用户：下一次再试，页面还有倒计时兜底。
      }
    }

    void poll()
    pollRef.current = setInterval(() => {
      void poll()
    }, POLL_INTERVAL_MS)

    return stopPolling
  }, [phase, stopPolling, tradeNo])

  const amountLabel = info?.amount ? `¥${info.amount}` : '--'

  return (
    <div className='bg-background relative min-h-screen overflow-hidden'>
      {/* 环境光：两团低透明度主色渐晕，只做氛围，不承载信息 */}
      <div
        aria-hidden
        className='from-primary/12 pointer-events-none absolute inset-0 bg-linear-to-br to-transparent'
      />
      <div
        aria-hidden
        className='bg-primary/12 pointer-events-none absolute -top-40 -right-32 size-[34rem] rounded-full blur-3xl'
      />
      <div
        aria-hidden
        className='bg-info/8 pointer-events-none absolute -bottom-48 -left-32 size-[30rem] rounded-full blur-3xl'
      />

      <div className='relative mx-auto flex min-h-screen w-full max-w-6xl flex-col px-4 py-8 sm:px-6 sm:py-12'>
        <header className='flex items-center justify-between gap-4'>
          <Button
            variant='ghost'
            size='sm'
            className='text-muted-foreground hover:text-foreground gap-2'
            onClick={() => {
              window.location.href = backUrl
            }}
          >
            <ArrowLeft aria-hidden className='size-4' />
            {t('Back to Wallet')}
          </Button>
          <span className='text-muted-foreground flex items-center gap-1.5 text-xs'>
            <Lock aria-hidden className='size-3.5' />
            {t('Secure Checkout')}
          </span>
        </header>

        <main className='flex flex-1 items-center justify-center py-8'>
          <div className='grid w-full gap-6 lg:grid-cols-[minmax(0,1fr)_400px] lg:items-start'>
            {/* 左侧：金额主视觉 + 订单票券 */}
            <section className='space-y-6'>
              <div className='border-border/60 bg-card/70 relative overflow-hidden rounded-2xl border shadow-sm backdrop-blur-sm'>
                <div
                  aria-hidden
                  className='from-primary/12 pointer-events-none absolute inset-0 bg-linear-to-br to-transparent'
                />
                <div
                  aria-hidden
                  className='bg-primary/12 pointer-events-none absolute -top-28 -right-16 size-72 rounded-full blur-3xl'
                />
                <div className='relative p-6 sm:p-9'>
                  <div className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wider uppercase'>
                    <span className='bg-primary/10 text-primary flex size-6 items-center justify-center rounded-md'>
                      <QrCode aria-hidden className='size-3.5' />
                    </span>
                    {t('Checkout')}
                  </div>

                  {phase === 'loading' ? (
                    <div className='mt-6 flex items-center gap-3'>
                      <Loader2 className='text-primary size-5 animate-spin' />
                      <span className='text-muted-foreground text-sm'>
                        {t('Loading checkout...')}
                      </span>
                    </div>
                  ) : (
                    <>
                      <div className='text-foreground mt-4 font-mono text-5xl font-bold tracking-tight tabular-nums sm:text-6xl'>
                        {amountLabel}
                      </div>
                      <p className='text-muted-foreground mt-2 text-sm'>
                        {t('Amount to pay')}
                      </p>
                    </>
                  )}

                  <div className='mt-8 grid gap-3 sm:grid-cols-2'>
                    <OrderField
                      label={t('Order Number')}
                      value={info?.trade_no ?? tradeNo}
                      mono
                    />
                    {/* 倒计时只在还能付的时候有意义：已支付/已过期/出错时都不展示，
                        免得「支付剩余时间 00:00」这种无意义字段占位置。 */}
                    {phase === 'ready' && (
                      <OrderField
                        label={t('Payment Countdown')}
                        value={formatCountdown(remaining)}
                        mono
                        icon={
                          <Clock
                            aria-hidden
                            className={cn(
                              'size-3.5',
                              remaining > 0 && remaining <= 60
                                ? 'text-destructive'
                                : 'text-muted-foreground'
                            )}
                          />
                        }
                      />
                    )}
                    <OrderField
                      label={t('Item')}
                      value={info?.goods_desc ?? t('Account top-up')}
                    />
                    <OrderField
                      label={t('Payee')}
                      value={info?.merchant_name ?? '--'}
                    />
                  </div>
                </div>
              </div>

              <div className='border-border/60 bg-background/40 flex items-start gap-3 rounded-xl border p-4 text-sm'>
                <ShieldCheck
                  aria-hidden
                  className='text-primary mt-0.5 size-4 shrink-0'
                />
                <p className='text-muted-foreground'>
                  {t(
                    'Payment is confirmed by the payment provider. Your balance is credited automatically once the payment succeeds.'
                  )}
                </p>
              </div>
            </section>

            {/* 右侧：二维码主视觉 */}
            <section className='lg:sticky lg:top-8'>
              <div className='border-border/60 bg-card/70 rounded-2xl border p-6 shadow-sm backdrop-blur-sm sm:p-7'>
                <CashierPanel
                  phase={phase}
                  info={info}
                  errorMessage={errorMessage}
                  backUrl={backUrl}
                />
              </div>
            </section>
          </div>
        </main>
      </div>
    </div>
  )
}

interface OrderFieldProps {
  label: string
  value: string
  mono?: boolean
  icon?: React.ReactNode
}

function OrderField({ label, value, mono, icon }: OrderFieldProps) {
  return (
    <div className='border-border/60 bg-background/40 rounded-xl border p-3.5'>
      <div className='text-muted-foreground flex items-center gap-1.5 text-[11px] font-medium tracking-wider uppercase'>
        {icon}
        {label}
      </div>
      <div
        className={cn(
          'text-foreground mt-1.5 text-sm font-medium break-all',
          mono && 'font-mono tabular-nums'
        )}
      >
        {value}
      </div>
    </div>
  )
}

interface QrPanelProps {
  info: HuifuCashierInfo | null
  phase: CashierPhase
}

/**
 * 右侧面板按支付阶段分派。
 *
 * 拆成独立函数是为了避开「三元嵌套」禁令，同时让三种状态一眼可读。
 */
interface CashierPanelProps {
  phase: CashierPhase
  info: HuifuCashierInfo | null
  errorMessage: string
  backUrl: string
}

function CashierPanel({
  phase,
  info,
  errorMessage,
  backUrl,
}: CashierPanelProps) {
  if (phase === 'paid') {
    return <PaidState backUrl={backUrl} />
  }
  if (phase === 'expired') {
    return <ExpiredState backUrl={backUrl} />
  }
  if (phase === 'failed') {
    return <FailedState message={errorMessage} backUrl={backUrl} />
  }
  return <QrPanel info={info} phase={phase} />
}

function QrPanel({ info, phase }: QrPanelProps) {
  const { t } = useTranslation()

  if (phase === 'loading' || !info?.qr_content) {
    return (
      <div className='flex flex-col items-center gap-3 py-10'>
        <Loader2 className='text-primary size-6 animate-spin' />
        <p className='text-muted-foreground text-sm'>
          {t('Loading checkout...')}
        </p>
      </div>
    )
  }

  const qrContent = info.qr_content

  return (
    <div className='flex flex-col items-center'>
      <p className='text-foreground text-center text-sm font-medium'>
        {t('Scan to pay')}
      </p>
      <p className='text-muted-foreground mt-1 text-center text-xs'>
        {t(
          'Scan the code with WeChat, Alipay or any scanner, then choose your payment method.'
        )}
      </p>

      <div className='border-border/60 bg-background mt-5 rounded-2xl border p-3 shadow-inner'>
        <QRCodeSVG
          value={qrContent}
          size={216}
          level='M'
          marginSize={0}
          bgColor='#ffffff'
          fgColor='#0b1220'
        />
      </div>

      {/* 支持的支付方式。
          本站只画**一个**二维码（内容是汇付收银台地址），微信/支付宝/云闪付都能扫，
          具体选哪个支付方式在扫码后的收银台里选 —— 所以这里只能列“支持哪些”，
          不能做成可切换的标签：服务端无法预知用户用哪个 App 扫码，
          把同一笔预下单绑死到某个渠道反而会让另一个渠道付不了。 */}
      <div className='mt-4 flex flex-wrap items-center justify-center gap-2'>
        <PaymentMethodBadge label={t('WeChat Pay')} />
        <PaymentMethodBadge label={t('Alipay')} />
        <PaymentMethodBadge label={t('UnionPay')} />
      </div>

      <div className='text-muted-foreground mt-5 flex items-center gap-2 text-xs'>
        <Smartphone aria-hidden className='size-3.5' />
        {t('Waiting for payment confirmation...')}
      </div>
    </div>
  )
}

function PaymentMethodBadge({ label }: { label: string }) {
  return (
    <span className='border-border/60 bg-background/60 text-muted-foreground rounded-full border px-3 py-1 text-xs'>
      {label}
    </span>
  )
}

interface PaidStateProps {
  backUrl: string
}

function PaidState({ backUrl }: PaidStateProps) {
  const { t } = useTranslation()
  return (
    <div className='flex flex-col items-center gap-4 py-8 text-center'>
      <span className='flex size-14 items-center justify-center rounded-full bg-green-500/12'>
        <CheckCircle2 aria-hidden className='size-8 text-green-600' />
      </span>
      <div>
        <p className='text-foreground text-base font-semibold'>
          {t('Payment successful')}
        </p>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t('Your balance has been credited.')}
        </p>
      </div>
      <Button
        className='mt-2'
        onClick={() => {
          window.location.href = backUrl
        }}
      >
        {t('Back to Wallet')}
      </Button>
    </div>
  )
}

interface ExpiredStateProps {
  backUrl: string
}

/**
 * 预下单已过期。
 *
 * 汇付的预下单窗口默认 10 分钟，过了就付不了；这时不该让用户对着一个扫不动的
 * 二维码干等，直接给回钱包重新下单的入口。
 */
function ExpiredState({ backUrl }: ExpiredStateProps) {
  const { t } = useTranslation()
  return (
    <div className='flex flex-col items-center gap-4 py-8 text-center'>
      <span className='flex size-14 items-center justify-center rounded-full bg-muted/20'>
        <Clock aria-hidden className='text-muted-foreground size-7' />
      </span>
      <div>
        <p className='text-foreground text-base font-semibold'>
          {t('Payment session expired')}
        </p>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t('Please start a new payment.')}
        </p>
      </div>
      <Button
        variant='outline'
        className='mt-2'
        onClick={() => {
          window.location.href = backUrl
        }}
      >
        {t('Back to Wallet')}
      </Button>
    </div>
  )
}

interface FailedStateProps {
  message: string
  backUrl: string
}

function FailedState({ message, backUrl }: FailedStateProps) {
  const { t } = useTranslation()
  return (
    <div className='flex flex-col items-center gap-4 py-8 text-center'>
      <span className='flex size-14 items-center justify-center rounded-full bg-destructive/12'>
        <AlertCircle aria-hidden className='size-8 text-destructive' />
      </span>
      <div>
        <p className='text-foreground text-base font-semibold'>
          {t('Checkout unavailable')}
        </p>
        <p className='text-muted-foreground mt-1 text-sm break-all'>
          {message || t('Please try again later.')}
        </p>
      </div>
      <Button
        variant='outline'
        className='mt-2'
        onClick={() => {
          window.location.href = backUrl
        }}
      >
        {t('Back to Wallet')}
      </Button>
    </div>
  )
}
