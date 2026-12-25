/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY, without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.
*/
import { ChevronRight, Copy, Gift } from 'lucide-react'
import { memo } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import type { TaskHealthModel } from '@/features/performance-metrics/types'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT, PROMO_HIGHLIGHT_KEYS } from '../constants'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPricingSummary,
  type DynamicPricingSummary,
} from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import {
  getModelDescriptionKey,
  getModelDisplayName,
  getModelHighlightKeys,
  isPerSecondModel,
  isTokenBasedModel,
} from '../lib/model-helpers'
import { formatPrice, formatRequestPrice } from '../lib/price'
import {
  SHOW_MODEL_CARD_TASK_HEALTH,
  shouldShowTaskHealth,
} from '../lib/task-health'
import type { PricingModel, TokenUnit } from '../types'
import { ModelHealthPanel } from './model-health-panel'
import type { ModelPerfBadgeData } from './model-perf-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  perf?: ModelPerfBadgeData
  /** 该模型的异步任务健康度；undefined = 近期没有任务记录。 */
  health?: TaskHealthModel
}

function ModelCardPrice(props: {
  model: PricingModel
  dynamicSummary: DynamicPricingSummary | null
  isTokenBased: boolean
  tokenUnit: TokenUnit
  showRechargePrice: boolean
  priceRate: number
  usdExchangeRate: number
}) {
  const { t } = useTranslation()
  const tokenUnitLabel = props.tokenUnit === 'K' ? '1K' : '1M'
  const dynamicSummary = props.dynamicSummary

  if (dynamicSummary) {
    if (dynamicSummary.isSpecialExpression) {
      return (
        <span className='inline-flex items-center rounded-full bg-amber-500/10 px-2 py-0.5 font-medium text-amber-700 dark:text-amber-300'>
          {t('Special billing expression')}
        </span>
      )
    }

    if (dynamicSummary.primaryEntries.length > 0) {
      return (
        <>
          {dynamicSummary.primaryEntries.map((entry) => (
            <span
              key={entry.key}
              className='bg-muted/60 inline-flex items-center gap-1 rounded-full px-2 py-0.5'
            >
              <span className='text-muted-foreground'>
                {t(entry.shortLabel)}
              </span>
              <span className='text-foreground font-mono font-semibold'>
                {entry.formatted}
              </span>
              <span className='text-muted-foreground/70'>
                /{tokenUnitLabel}
              </span>
            </span>
          ))}
        </>
      )
    }

    return (
      <span className='inline-flex items-center rounded-full bg-amber-500/10 px-2 py-0.5 font-medium text-amber-700 dark:text-amber-300'>
        {t('Dynamic Pricing')}
      </span>
    )
  }

  if (props.isTokenBased) {
    return (
      <>
        <span className='bg-muted/60 inline-flex items-center gap-1 rounded-full px-2 py-0.5'>
          <span className='text-muted-foreground'>{t('Input')}</span>
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              props.model,
              'input',
              props.tokenUnit,
              props.showRechargePrice,
              props.priceRate,
              props.usdExchangeRate
            )}
          </span>
          <span className='text-muted-foreground/70'>/{tokenUnitLabel}</span>
        </span>
        <span className='bg-muted/60 inline-flex items-center gap-1 rounded-full px-2 py-0.5'>
          <span className='text-muted-foreground'>{t('Output')}</span>
          <span className='text-foreground font-mono font-semibold'>
            {formatPrice(
              props.model,
              'output',
              props.tokenUnit,
              props.showRechargePrice,
              props.priceRate,
              props.usdExchangeRate
            )}
          </span>
          <span className='text-muted-foreground/70'>/{tokenUnitLabel}</span>
        </span>
        {props.model.cache_ratio != null && (
          <span className='bg-muted/40 inline-flex items-center gap-1 rounded-full px-2 py-0.5'>
            <span className='text-muted-foreground/70'>{t('Cached')}</span>
            <span className='text-muted-foreground font-mono'>
              {formatPrice(
                props.model,
                'cache',
                props.tokenUnit,
                props.showRechargePrice,
                props.priceRate,
                props.usdExchangeRate
              )}
            </span>
          </span>
        )}
      </>
    )
  }

  return (
    <span className='inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 font-semibold text-emerald-600 dark:text-emerald-400'>
      <span className='font-mono'>
        {formatRequestPrice(
          props.model,
          props.showRechargePrice,
          props.priceRate,
          props.usdExchangeRate
        )}
      </span>
      <span>/ {t(isPerSecondModel(props.model) ? 'second' : 'request')}</span>
    </span>
  )
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const isTokenBased = isTokenBasedModel(props.model)
  const tags = parseTags(props.model.tags)
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const displayName = getModelDisplayName(props.model)
  const descriptionKey = getModelDescriptionKey(props.model)
  const modelHighlightKeys = getModelHighlightKeys(props.model)
  const initial = displayName.charAt(0).toUpperCase() || '?'
  const isDynamicPricing =
    props.model.billing_mode === 'tiered_expr' &&
    Boolean(props.model.billing_expr)
  const dynamicSummary = isDynamicPricing
    ? getDynamicPricingSummary(props.model, {
        tokenUnit,
        showRechargePrice,
        priceRate,
        usdExchangeRate,
        groupRatioMultiplier: getDynamicDisplayGroupRatio(props.model),
      })
    : null

  const primaryGroup = groups[0]
  const bottomTags = [...endpoints.slice(0, 2), ...tags.slice(0, 2)]
  const hiddenCount =
    Math.max(groups.length - 1, 0) +
    Math.max(endpoints.length - 2, 0) +
    Math.max(tags.length - 2, 0)

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(props.model.model_name || '')
  }

  return (
    <div
      className={cn(
        'group relative flex flex-col overflow-hidden rounded-2xl border border-border/60 bg-card p-4',
        'transition-all duration-200 hover:-translate-y-0.5 hover:border-primary/30',
        'hover:shadow-lg hover:shadow-primary/5 sm:p-5'
      )}
    >
      {/* 顶部渐变高亮条 */}
      <div className='via-primary/50 pointer-events-none absolute inset-x-0 top-0 h-px bg-gradient-to-r from-transparent to-transparent opacity-70' />

      {/* Header: icon + name + price + actions */}
      <div className='flex items-start justify-between gap-3'>
        <div className='flex min-w-0 items-start gap-3'>
          <div className='from-primary/15 to-primary/5 ring-primary/10 relative flex size-11 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-gradient-to-br ring-1 ring-inset sm:size-12'>
            {modelIcon || (
              <span className='text-primary/80 text-base font-bold'>
                {initial}
              </span>
            )}
          </div>
          <div className='min-w-0'>
            <h3 className='text-foreground truncate font-mono text-[15px] leading-tight font-bold'>
              {displayName}
            </h3>
            <div className='mt-1.5 flex flex-wrap items-baseline gap-x-2 gap-y-1 text-xs'>
              <ModelCardPrice
                model={props.model}
                dynamicSummary={dynamicSummary}
                isTokenBased={isTokenBased}
                tokenUnit={tokenUnit}
                showRechargePrice={showRechargePrice}
                priceRate={priceRate}
                usdExchangeRate={usdExchangeRate}
              />
            </div>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-1.5'>
          <button
            type='button'
            onClick={props.onClick}
            className='text-muted-foreground hover:text-foreground hover:bg-muted inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors sm:px-2.5 sm:py-1.5'
          >
            {t('Details')}
            <ChevronRight className='size-3.5' />
          </button>
          <button
            type='button'
            onClick={handleCopy}
            className='text-muted-foreground hover:text-foreground hover:bg-muted rounded-md border p-1.5 transition-colors'
            title={t('Copy')}
          >
            <Copy className='size-3.5' />
          </button>
        </div>
      </div>

      {/* Description
          描述固定高度、超出可滚动查看，而不是把卡片撑高。
          不能用 line-clamp + flex-1：在 flex item 上 -webkit-line-clamp 会被
          blockify 失效，剩余空间全被 flex-grow 吃掉，长描述会把健康度面板
          挤出卡片（2026-11 线上实测）。固定高度 + overflow-y-auto 既保证
          卡片等高、健康度面板始终可见，又能滚动读完整描述。 */}
      <p className='text-muted-foreground hover-scrollbar mt-3 h-[1.7em] overflow-y-auto text-[13px] leading-relaxed sm:mt-4 sm:h-[3.25em]'>
        {props.model.description ||
          (descriptionKey ? t(descriptionKey) : null) ||
          t('No description available.')}
      </p>

      {modelHighlightKeys.length > 0 && (
        <div className='mt-3 flex flex-wrap gap-1.5 sm:mt-4'>
          {modelHighlightKeys.map((key) => {
            const isPromo = PROMO_HIGHLIGHT_KEYS.has(key)
            return (
              <span
                key={key}
                className={cn(
                  'inline-flex items-center rounded-full px-2 py-0.5 text-xs ring-1 ring-inset',
                  isPromo
                    ? 'gap-1 bg-emerald-600 font-semibold text-white shadow-sm ring-emerald-500/40'
                    : 'bg-primary/10 text-primary/80 ring-primary/10 font-medium'
                )}
              >
                {isPromo && <Gift aria-hidden className='size-3 shrink-0' />}
                {t(key)}
              </span>
            )
          })}
        </div>
      )}

      {/* Footer: metadata pills（mt-auto 贴底，行内空白留在描述与底部之间） */}
      <div className='mt-auto flex flex-wrap items-center gap-1.5 pt-3 sm:pt-4'>
        {primaryGroup && (
          <span className='bg-primary/10 text-primary inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium'>
            {primaryGroup} {t('Groups')}
          </span>
        )}
        <span className='bg-muted/60 text-muted-foreground inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium'>
          {isTokenBased
            ? t('Token-based')
            : t(isPerSecondModel(props.model) ? 'Per Second' : 'Per Request')}
        </span>
        {isDynamicPricing && (
          <StatusBadge
            label={t('Dynamic Pricing')}
            variant='warning'
            copyable={false}
            size='sm'
          />
        )}
        {bottomTags.map((item) => (
          <span
            key={item}
            className='bg-muted/40 text-muted-foreground/70 inline-flex items-center rounded-full px-2 py-0.5 text-xs'
          >
            {item}
          </span>
        ))}
        {hiddenCount > 0 && (
          <span className='bg-muted/40 text-muted-foreground/50 inline-flex items-center rounded-full px-2 py-0.5 text-xs'>
            +{hiddenCount}
          </span>
        )}
      </div>

      {/* 任务健康度：最近一段时间的请求成功率与完成耗时。
          没有已完成样本时整块不显示（含分隔线）—— 空的统计区只会让卡片
          多出一条没有内容的横线。2026-12-25 起默认隐藏（开关见
          SHOW_MODEL_CARD_TASK_HEALTH），改回 true 即恢复。 */}
      {SHOW_MODEL_CARD_TASK_HEALTH && shouldShowTaskHealth(props.health) && (
        <div className='border-border/60 mt-3 border-t pt-3 sm:mt-4'>
          <ModelHealthPanel health={props.health} compact />
        </div>
      )}
    </div>
  )
})
