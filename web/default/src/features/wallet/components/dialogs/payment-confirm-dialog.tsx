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
import { Loader2, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Skeleton } from '@/components/ui/skeleton'

import { DEFAULT_DISCOUNT_RATE } from '../../constants'
import { formatLocalMoney, getPaymentIcon } from '../../lib'
import type { PaymentMethod } from '../../types'

interface PaymentConfirmDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
  topupAmount: number
  paymentAmount: number
  paymentMethod: PaymentMethod | undefined
  calculating: boolean
  processing: boolean
  discountRate?: number
  usdExchangeRate?: number
}

/**
 * 付款确认弹窗：做成「票据」样式。
 *
 * 大号金额是唯一的主角，其余信息（充值金额、优惠、支付方式）退成次级行，
 * 用户一眼能确认「我要付多少、怎么付」。
 */
export function PaymentConfirmDialog(props: PaymentConfirmDialogProps) {
  const { t } = useTranslation()
  const discountRate = props.discountRate ?? DEFAULT_DISCOUNT_RATE
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const hasDiscount =
    discountRate > 0 && discountRate < 1 && props.paymentAmount > 0
  const originalAmount = hasDiscount ? props.paymentAmount / discountRate : 0
  const discountAmount = hasDiscount ? originalAmount - props.paymentAmount : 0
  return (
    <AlertDialog open={props.open} onOpenChange={props.onOpenChange}>
      <AlertDialogContent className='max-sm:w-[calc(100vw-1.5rem)] sm:max-w-md'>
        <AlertDialogHeader>
          <AlertDialogTitle className='text-xl font-semibold'>
            {t('Confirm Payment')}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t('Review your payment details')}
          </AlertDialogDescription>
        </AlertDialogHeader>

        {/* 金额票据 */}
        <div className='border-border/60 bg-background/50 relative overflow-hidden rounded-2xl border p-5'>
          <div
            aria-hidden
            className='from-primary/12 pointer-events-none absolute inset-0 bg-linear-to-b to-transparent'
          />
          <div className='relative text-center'>
            <div className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
              {t('You Pay')}
            </div>
            <div className='mt-2 flex items-baseline justify-center gap-2'>
              {props.calculating ? (
                <Skeleton className='h-10 w-40' />
              ) : (
                <span className='text-foreground font-mono text-4xl font-bold tracking-tight tabular-nums'>
                  {formatLocalMoney(props.paymentAmount)}
                </span>
              )}
              {hasDiscount && !props.calculating ? (
                <span className='text-muted-foreground text-sm line-through'>
                  {formatLocalMoney(originalAmount)}
                </span>
              ) : null}
            </div>
            {hasDiscount && !props.calculating ? (
              <div className='mt-2 text-sm'>
                <span className='text-muted-foreground'>{t('You save')}</span>{' '}
                <span className='font-semibold text-emerald-600 dark:text-emerald-400'>
                  {formatLocalMoney(discountAmount)}
                </span>
              </div>
            ) : null}
          </div>
          {/* 票据齿孔 */}
          <div
            aria-hidden
            className='border-border/60 absolute inset-x-4 bottom-0 border-t border-dashed'
          />
        </div>

        {/* 明细 */}
        <div className='space-y-2.5'>
          <div className='flex items-center justify-between gap-3'>
            <span className='text-muted-foreground text-sm'>
              {t('Recharge Amount')}
            </span>
            <span className='font-medium tabular-nums'>
              {formatLocalMoney(props.topupAmount * usdExchangeRate)}
            </span>
          </div>
          <div className='flex items-center justify-between gap-3'>
            <span className='text-muted-foreground text-sm'>
              {t('Payment Method')}
            </span>
            <span className='flex min-w-0 items-center gap-2'>
              <span className='bg-muted/60 flex size-7 shrink-0 items-center justify-center rounded-lg'>
                {getPaymentIcon(
                  props.paymentMethod?.type,
                  'size-4',
                  props.paymentMethod?.icon,
                  props.paymentMethod?.name
                )}
              </span>
              <span className='truncate font-medium'>
                {props.paymentMethod?.name}
              </span>
            </span>
          </div>
          <div className='text-muted-foreground flex items-center gap-2 pt-1 text-xs'>
            <ShieldCheck aria-hidden className='text-primary/70 size-3.5' />
            {t('Secure checkout, no extra fees')}
          </div>
        </div>

        <AlertDialogFooter className='grid grid-cols-2 gap-2 sm:flex'>
          <AlertDialogCancel disabled={props.processing}>
            {t('Cancel')}
          </AlertDialogCancel>
          <AlertDialogAction
            onClick={props.onConfirm}
            disabled={props.processing}
          >
            {props.processing ? (
              <Loader2 className='mr-2 h-4 w-4 animate-spin' />
            ) : null}
            {t('Confirm Payment')}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
