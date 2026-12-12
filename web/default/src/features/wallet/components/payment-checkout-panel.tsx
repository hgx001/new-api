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
import { Loader2, ShieldCheck, Sparkles, History } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

import {
  formatLocalMoney,
  getPaymentIcon,
  getPaymentMethodSubtitleKey,
} from '../lib'
import type { PaymentMethod, TopupInfo } from '../types'

interface PaymentCheckoutPanelProps {
  topupInfo: TopupInfo | null
  topupAmount: number
  paymentAmount: number
  calculating: boolean
  paymentLoading: string | null
  onPaymentMethodSelect: (method: PaymentMethod) => void
  onOpenBilling?: () => void
}

/**
 * 结算面板：金额确认 + 支付方式选择。
 *
 * 放在右侧独立成一栏，是为了让「要付多少」和「怎么付」在同一个视野里，
 * 避免用户在金额卡片和支付按钮之间来回找。点支付方式仍然直接进入确认弹窗，
 * 入账口径与后端回调保持一致。
 */
export function PaymentCheckoutPanel(props: PaymentCheckoutPanelProps) {
  const { t } = useTranslation()
  const methods = props.topupInfo?.pay_methods ?? []
  const hasMethods = methods.length > 0

  return (
    <Card
      data-card-hover='false'
      className='border-border/60 bg-card relative overflow-hidden rounded-2xl border shadow-sm'
    >
      <div
        aria-hidden
        className='from-primary/12 pointer-events-none absolute inset-0 bg-linear-to-b to-transparent'
      />
      <div className='relative flex flex-row items-start justify-between gap-3 border-b p-4 sm:p-5'>
        <div className='min-w-0'>
          <h3 className='text-base font-semibold tracking-tight'>
            {t('Payment Summary')}
          </h3>
          <p className='text-muted-foreground mt-0.5 text-xs'>
            {t('Review the amount and pick a payment method')}
          </p>
        </div>
        {props.onOpenBilling ? (
          <Button
            variant='ghost'
            size='sm'
            onClick={props.onOpenBilling}
            className='text-muted-foreground hover:text-foreground shrink-0 gap-1.5'
          >
            <History className='size-3.5' />
            {t('Order History')}
          </Button>
        ) : null}
      </div>
      <CardContent className='relative space-y-5 p-4 sm:p-5'>
        {/* 实付金额：这一栏的主角 */}
        <div className='border-border/60 bg-background/50 rounded-2xl border p-4 backdrop-blur-sm'>
          <div className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
            {t('You Pay')}
          </div>
          <div className='mt-2 flex items-baseline gap-2'>
            {props.calculating ? (
              <Skeleton className='h-9 w-36' />
            ) : (
              <span className='text-foreground font-mono text-3xl font-bold tracking-tight tabular-nums'>
                {formatLocalMoney(props.paymentAmount)}
              </span>
            )}
          </div>
          <div className='text-muted-foreground mt-2 flex items-center gap-1.5 text-xs'>
            <Sparkles aria-hidden className='text-primary/70 size-3.5' />
            {t('Credited automatically after payment')}
          </div>
        </div>

        {/* 支付方式 */}
        <div className='space-y-2.5'>
          <div className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
            {t('Payment Method')}
          </div>
          {hasMethods ? (
            <div className='space-y-2'>
              {methods.map((method) => {
                const minTopup = method.min_topup || 0
                const disabled = minTopup > props.topupAmount
                const disabledReason = disabled
                  ? t('Minimum topup amount: {{amount}}', {
                      amount: minTopup,
                    })
                  : undefined
                const disabledLabel = disabled
                  ? `${t('Minimum:')} ${minTopup}`
                  : undefined
                const subtitleKey = getPaymentMethodSubtitleKey(method.type)
                const subtitle = subtitleKey ? t(subtitleKey) : undefined
                const button = (
                  <button
                    key={method.type}
                    type='button'
                    onClick={() => props.onPaymentMethodSelect(method)}
                    disabled={disabled || !!props.paymentLoading}
                    title={disabledReason}
                    aria-label={
                      disabledReason
                        ? `${method.name}. ${disabledReason}`
                        : method.name
                    }
                    className={cn(
                      'group border-border/60 bg-background/50 hover:border-primary/40 hover:bg-primary/[0.04] flex w-full items-center gap-3 rounded-xl border p-3 text-left transition-all duration-200',
                      'disabled:pointer-events-none disabled:opacity-50'
                    )}
                  >
                    <span className='bg-muted/60 group-hover:bg-primary/10 flex size-10 shrink-0 items-center justify-center rounded-xl transition-colors'>
                      {props.paymentLoading === method.type ? (
                        <Loader2 className='size-5 animate-spin' />
                      ) : (
                        getPaymentIcon(
                          method.type,
                          'size-5',
                          method.icon,
                          method.name
                        )
                      )}
                    </span>
                    <span className='flex min-w-0 flex-1 flex-col gap-0.5'>
                      <span className='truncate text-sm font-semibold'>
                        {method.name}
                      </span>
                      {subtitle ? (
                        <span className='text-muted-foreground truncate text-xs'>
                          {subtitle}
                        </span>
                      ) : null}
                      {disabledLabel ? (
                        <span className='text-muted-foreground truncate text-[11px] leading-4 font-normal'>
                          {disabledLabel}
                        </span>
                      ) : null}
                    </span>
                    <span className='text-muted-foreground/60 group-hover:text-primary shrink-0 text-xs'>
                      {t('Pay')}
                    </span>
                  </button>
                )
                return disabled ? (
                  <TooltipProvider key={method.type}>
                    <Tooltip>
                      <TooltipTrigger render={button} />
                      <TooltipContent>{disabledReason}</TooltipContent>
                    </Tooltip>
                  </TooltipProvider>
                ) : (
                  button
                )
              })}
            </div>
          ) : (
            <p className='text-muted-foreground text-xs'>
              {t('No payment methods available. Please contact administrator.')}
            </p>
          )}
        </div>

        {/* 信任说明 */}
        <ul className='border-border/60 space-y-2 border-t pt-4'>
          <li className='text-muted-foreground flex items-start gap-2 text-xs'>
            <ShieldCheck
              aria-hidden
              className='text-primary/70 mt-px size-3.5 shrink-0'
            />
            {t('Secure checkout, no extra fees')}
          </li>
          <li className='text-muted-foreground flex items-start gap-2 text-xs'>
            <History
              aria-hidden
              className='text-primary/70 mt-px size-3.5 shrink-0'
            />
            {t('Every order is traceable in billing history')}
          </li>
        </ul>
      </CardContent>
    </Card>
  )
}
