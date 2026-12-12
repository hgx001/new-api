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
import { useTranslation } from 'react-i18next'

import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'

import {
  calculatePresetPricing,
  formatLocalMoney,
  getDiscountLabel,
} from '../lib'
import type { PresetAmount, TopupInfo } from '../types'

interface RechargeAmountGridProps {
  topupInfo: TopupInfo | null
  presetAmounts: PresetAmount[]
  selectedPreset: number | null
  onSelectPreset: (preset: PresetAmount) => void
  priceRatio: number
  usdExchangeRate: number
}

/**
 * 预设金额网格。
 *
 * 卡片本体是「面额」，副标题是「到账额度」——两个数字必须同时可见，
 * 用户才能确认充多少、到账多少。选中态用主色描边 + 淡色底，而不是反色，
 * 避免深色模式下选中卡片变成一块死白。
 */
export function RechargeAmountGrid(props: RechargeAmountGridProps) {
  const { t } = useTranslation()
  if (props.presetAmounts.length === 0) {
    return null
  }
  return (
    <div className='space-y-2.5 sm:space-y-3'>
      <Label className='text-muted-foreground text-xs font-medium tracking-wider uppercase'>
        {t('Amount')}
      </Label>
      <div className='grid grid-cols-2 gap-2 sm:gap-3 md:grid-cols-3'>
        {props.presetAmounts.map((preset) => {
          const discount =
            preset.discount || props.topupInfo?.discount?.[preset.value] || 1.0
          const { displayValue, actualPrice, savedAmount, hasDiscount } =
            calculatePresetPricing(
              preset.value,
              props.priceRatio,
              discount,
              props.usdExchangeRate
            )
          const selected = props.selectedPreset === preset.value
          return (
            <button
              key={preset.value}
              type='button'
              onClick={() => props.onSelectPreset(preset)}
              aria-pressed={selected}
              className={cn(
                'group relative flex min-h-[76px] flex-col items-start overflow-hidden rounded-xl border p-3.5 text-left transition-all duration-200 sm:min-h-[84px] sm:p-4',
                selected
                  ? 'border-primary/60 bg-primary/[0.07] shadow-primary/10 shadow-lg ring-primary/20 ring-1'
                  : 'border-border/60 bg-background/50 hover:border-primary/35 hover:bg-primary/[0.04]'
              )}
            >
              <span
                aria-hidden
                className={cn(
                  'pointer-events-none absolute inset-x-0 top-0 h-px bg-linear-to-r from-transparent to-transparent opacity-0 transition-opacity',
                  selected
                    ? 'via-primary/60 opacity-100'
                    : 'group-hover:via-primary/40 group-hover:opacity-100'
                )}
              />
              <div className='flex w-full items-baseline justify-between gap-2'>
                <span className='text-foreground font-mono text-lg font-bold tracking-tight tabular-nums sm:text-xl'>
                  {formatLocalMoney(displayValue)}
                </span>
                {hasDiscount ? (
                  <span className='shrink-0 rounded-full bg-emerald-500/12 px-1.5 py-0.5 text-[10px] font-semibold text-emerald-600 dark:text-emerald-400'>
                    {getDiscountLabel(discount)}
                  </span>
                ) : null}
              </div>
              <div className='text-muted-foreground mt-1.5 w-full truncate text-xs'>
                {hasDiscount ? (
                  <>
                    {t('Actual Amount')}{' '}
                    <span className='font-medium text-emerald-600 dark:text-emerald-400'>
                      {formatLocalMoney(actualPrice)}
                    </span>
                    {savedAmount > 0 ? (
                      <span className='text-emerald-600 dark:text-emerald-400'>
                        {' '}
                        • {t('You save')} {formatLocalMoney(savedAmount)}
                      </span>
                    ) : null}
                  </>
                ) : (
                  t('Credited as {{amount}}', {
                    amount: formatLocalMoney(displayValue),
                  })
                )}
              </div>
            </button>
          )
        })}
      </div>
    </div>
  )
}
