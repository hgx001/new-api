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
import { ExternalLink, Gift, Loader2, WalletCards } from 'lucide-react'
import { useState, useEffect, useCallback, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { TitledCard } from '@/components/ui/titled-card'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { formatLocalMoney, getMinTopupAmount } from '../lib'
import type {
  PresetAmount,
  TopupInfo,
  CreemProduct,
  WaffoPayMethod,
} from '../types'
import { CreemProductsSection } from './creem-products-section'
import { RechargeAmountGrid } from './recharge-amount-grid'

interface RechargeFormCardProps {
  topupInfo: TopupInfo | null
  presetAmounts: PresetAmount[]
  selectedPreset: number | null
  onSelectPreset: (preset: PresetAmount) => void
  topupAmount: number
  onTopupAmountChange: (amount: number) => void
  redemptionCode: string
  onRedemptionCodeChange: (code: string) => void
  onRedeem: () => void
  redeeming: boolean
  paymentLoading: string | null
  topupLink?: string
  loading?: boolean
  priceRatio?: number
  usdExchangeRate?: number
  creemProducts?: CreemProduct[]
  enableCreemTopup?: boolean
  onCreemProductSelect?: (product: CreemProduct) => void
  enableWaffoTopup?: boolean
  waffoPayMethods?: WaffoPayMethod[]
  waffoMinTopup?: number
  onWaffoMethodSelect?: (method: WaffoPayMethod, index: number) => void
  enableWaffoPancakeTopup?: boolean
}

/**
 * 充值表单左栏：选面额 + 自定义金额 + 兑换码 + 其他可选商品。
 *
 * 支付方式与「实付金额」在右侧结算面板（PaymentCheckoutPanel），
 * 两边不重复显示同一个数字。
 */
export function RechargeFormCard(props: RechargeFormCardProps) {
  const { t } = useTranslation()
  // The whole topup surface is presented in renminbi so users never see a raw
  // USD figure. The API still takes whole USD units, so the value is snapped to
  // the nearest multiple of the exchange rate when the user finishes typing.
  // What they see is exactly what they pay and exactly what lands in the wallet
  // (1:1, no rounding surprise), and the snapped figure stays visible.
  const [localAmount, setLocalAmount] = useState('')
  // 用户正在输入的原始值：用来区分「用户刚输入的金额」与「外部（选面额）改的金额」，
  // 只有前者不能被回写覆盖。
  const typingAmountRef = useRef<string | null>(null)
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const priceRatio = props.priceRatio ?? 1
  const cnyToUsd = useCallback(
    (cny: number) =>
      usdExchangeRate > 0 ? Math.max(1, Math.round(cny / usdExchangeRate)) : 0,
    [usdExchangeRate]
  )
  const usdToCny = useCallback(
    (usd: number) => Number((usd * usdExchangeRate).toFixed(2)),
    [usdExchangeRate]
  )
  const handleAmountChange = (value: string) => {
    setLocalAmount(value)
    typingAmountRef.current = value
    const cnyValue = Number.parseFloat(value)
    if (Number.isFinite(cnyValue) && cnyValue > 0) {
      props.onTopupAmountChange(cnyToUsd(cnyValue))
    }
  }
  // Snap the displayed amount to the payable multiple once the user stops
  // typing, so the field never displays a figure the backend cannot honour.
  const handleAmountBlur = () => {
    const cnyValue = Number.parseFloat(localAmount)
    if (Number.isFinite(cnyValue) && cnyValue > 0) {
      typingAmountRef.current = null
      setLocalAmount(String(usdToCny(cnyToUsd(cnyValue))))
    }
  }
  const hasConfigurableTopup =
    props.topupInfo?.enable_online_topup ||
    props.topupInfo?.enable_stripe_topup ||
    props.enableWaffoTopup ||
    props.enableWaffoPancakeTopup
  const hasAnyTopup = hasConfigurableTopup || props.enableCreemTopup
  const minTopup = getMinTopupAmount(props.topupInfo)
  const minTopupCny = minTopup * usdExchangeRate
  const redemptionEnabled = props.topupInfo?.enable_redemption !== false
  // Keep the field in sync when a preset is picked (the parent owns topupAmount).
  // 用户正在输入时不覆盖（输入框是权威），其余情况按父组件的金额回写。
  useEffect(() => {
    if (props.topupAmount <= 0) {
      return
    }
    setLocalAmount((prev) => {
      if (
        typingAmountRef.current !== null &&
        prev === typingAmountRef.current
      ) {
        return prev
      }
      return String(usdToCny(props.topupAmount))
    })
  }, [props.topupAmount, usdExchangeRate, usdToCny])
  // Waffo 通道的方法没有稳定 id，用名称 + 序号生成一次性 key，
  // 避免 React 把两张不同的卡片当成同一张（index 作 key 会被 lint 判错）。
  const waffoEntries = useMemo(
    () =>
      (props.waffoPayMethods ?? []).map((method, position) => ({
        method,
        position,
        key: `${method.payMethodType ?? 'waffo'}-${method.payMethodName ?? method.name}-${position}`,
      })),
    [props.waffoPayMethods]
  )

  if (props.loading) {
    return (
      <Card data-card-hover='false' className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-3 !pb-3 sm:p-5 sm:!pb-5'>
          <Skeleton className='h-6 w-32' />
          <Skeleton className='mt-2 h-4 w-48' />
        </CardHeader>
        <CardContent className='space-y-4 p-3 sm:space-y-6 sm:p-5'>
          <div className='space-y-3'>
            <Skeleton className='h-3 w-16' />
            <div className='grid grid-cols-2 gap-3 sm:grid-cols-3'>
              {['a', 'b', 'c', 'd', 'e', 'f'].map((slot) => (
                <Skeleton key={slot} className='h-[76px] rounded-xl' />
              ))}
            </div>
          </div>
          <div className='space-y-3'>
            <Skeleton className='h-3 w-28' />
            <Skeleton className='h-12 w-full rounded-xl' />
          </div>
        </CardContent>
      </Card>
    )
  }

  return (
    <TitledCard
      title={t('Add Funds')}
      description={t('Choose an amount and payment method')}
      icon={<WalletCards className='h-4 w-4' />}
      disableHoverEffect
      contentClassName='space-y-5 sm:space-y-7'
    >
      {hasAnyTopup ? (
        <div className='space-y-5 sm:space-y-7'>
          {hasConfigurableTopup ? (
            <>
              <RechargeAmountGrid
                topupInfo={props.topupInfo}
                presetAmounts={props.presetAmounts}
                selectedPreset={props.selectedPreset}
                onSelectPreset={props.onSelectPreset}
                priceRatio={priceRatio}
                usdExchangeRate={usdExchangeRate}
              />
              <div className='space-y-2.5 sm:space-y-3'>
                <Label
                  htmlFor='topup-amount'
                  className='text-muted-foreground text-xs font-medium tracking-wider uppercase'
                >
                  {t('Custom Amount')}
                </Label>
                <div className='relative'>
                  <span className='text-muted-foreground pointer-events-none absolute top-1/2 left-4 -translate-y-1/2 text-base font-semibold'>
                    ¥
                  </span>
                  <Input
                    id='topup-amount'
                    type='number'
                    inputMode='decimal'
                    value={localAmount}
                    onChange={(e) => handleAmountChange(e.target.value)}
                    onBlur={handleAmountBlur}
                    min={minTopupCny}
                    step='any'
                    placeholder={`${formatLocalMoney(minTopupCny)} 起`}
                    className='h-12 pl-10 font-mono text-lg font-semibold tabular-nums sm:h-13 sm:text-xl'
                  />
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Enter the renminbi amount you want to recharge. The credited amount equals the amount paid, with no conversion or extra charge.'
                  )}
                </p>
              </div>
            </>
          ) : null}
          {props.enableWaffoTopup &&
          Array.isArray(props.waffoPayMethods) &&
          props.waffoPayMethods.length > 0 &&
          props.onWaffoMethodSelect ? (
            <div className='space-y-2.5 border-t pt-5 sm:space-y-3 sm:pt-6'>
              <Label className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
                {t('Waffo Payment')}
              </Label>
              <div className='grid grid-cols-2 gap-2 sm:gap-3 lg:grid-cols-3'>
                {waffoEntries.map((entry) => {
                  const { method } = entry
                  const loadingKey = `waffo-${entry.position}`
                  const waffoMin = props.waffoMinTopup || 0
                  const belowMin = waffoMin > props.topupAmount
                  const disabledReason = belowMin
                    ? t('Minimum topup amount: {{amount}}', {
                        amount: waffoMin,
                      })
                    : undefined
                  const disabledLabel = belowMin
                    ? `${t('Minimum:')} ${waffoMin}`
                    : undefined
                  const button = (
                    <button
                      key={entry.key}
                      type='button'
                      onClick={() => {
                        if (props.onWaffoMethodSelect) {
                          props.onWaffoMethodSelect(method, entry.position)
                        }
                      }}
                      disabled={belowMin || !!props.paymentLoading}
                      title={disabledReason}
                      aria-label={
                        disabledReason
                          ? `${method.name}. ${disabledReason}`
                          : method.name
                      }
                      className='border-border/60 bg-background/50 hover:border-primary/35 flex min-h-14 min-w-0 items-center justify-start gap-2 rounded-xl border px-3 py-2 text-left transition-all disabled:pointer-events-none disabled:opacity-50'
                    >
                      {props.paymentLoading === loadingKey ? (
                        <Loader2 className='size-4 animate-spin' />
                      ) : null}
                      {props.paymentLoading !== loadingKey && method.icon ? (
                        <img
                          src={method.icon}
                          alt={method.name}
                          className='size-4 object-contain'
                        />
                      ) : null}
                      <span className='flex min-w-0 flex-col items-start gap-0.5'>
                        <span className='max-w-full truncate text-sm'>
                          {method.name}
                        </span>
                        {disabledLabel ? (
                          <span className='text-muted-foreground max-w-full truncate text-[11px] leading-4 font-normal'>
                            {disabledLabel}
                          </span>
                        ) : null}
                      </span>
                    </button>
                  )
                  return belowMin ? (
                    <TooltipProvider key={entry.key}>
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
            </div>
          ) : null}
        </div>
      ) : (
        <Alert>
          <AlertDescription>
            {t(
              'Online topup is not enabled. Please use redemption code or contact administrator.'
            )}
          </AlertDescription>
        </Alert>
      )}
      {/* Creem Products Section */}
      {props.enableCreemTopup &&
      Array.isArray(props.creemProducts) &&
      props.creemProducts.length > 0 &&
      props.onCreemProductSelect ? (
        <div className='space-y-2.5 border-t pt-5 sm:space-y-3 sm:pt-6'>
          <Label className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
            {t('Creem Payment')}
          </Label>
          <CreemProductsSection
            products={props.creemProducts}
            onProductSelect={props.onCreemProductSelect}
          />
        </div>
      ) : null}
      {/* Redemption Code Section */}
      {redemptionEnabled ? (
        <div className='space-y-2.5 border-t pt-5 sm:space-y-3 sm:pt-6'>
          <div className='flex items-center gap-2'>
            <Gift className='text-muted-foreground h-4 w-4' />
            <Label
              htmlFor='redemption-code'
              className='text-muted-foreground text-xs font-medium tracking-wider uppercase'
            >
              {t('Have a Code?')}
            </Label>
          </div>
          <div className='grid grid-cols-[minmax(0,1fr)_auto] gap-2'>
            <Input
              id='redemption-code'
              value={props.redemptionCode}
              onChange={(e) => props.onRedemptionCodeChange(e.target.value)}
              placeholder={t('Enter your redemption code')}
              className='h-10 min-w-0'
            />
            <Button
              onClick={props.onRedeem}
              disabled={props.redeeming}
              variant='outline'
              className='h-10 px-4'
            >
              {props.redeeming ? (
                <Loader2 className='mr-2 h-4 w-4 animate-spin' />
              ) : null}
              {t('Redeem')}
            </Button>
          </div>
          {props.topupLink ? (
            <p className='text-muted-foreground text-xs'>
              {t('Need a redemption code?')}{' '}
              <a
                href={props.topupLink}
                target='_blank'
                rel='noopener noreferrer'
                className='inline-flex items-center gap-1 underline-offset-4 hover:underline'
              >
                {t('Get one here')}
                <ExternalLink className='h-3 w-3' />
              </a>
            </p>
          ) : null}
        </div>
      ) : (
        <Alert className='border-t'>
          <AlertDescription>
            {t(
              'Redemption codes are disabled until the administrator confirms compliance terms.'
            )}
          </AlertDescription>
        </Alert>
      )}
    </TitledCard>
  )
}
