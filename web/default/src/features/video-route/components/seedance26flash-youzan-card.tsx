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
import { Check, Loader2, Route } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

import {
  getVideoRoutePolicy,
  setSeedance26FlashYouzanRoute,
  type VideoRoutePolicy,
} from '../api'

type Seedance26FlashYouzanCardProps = {
  /** 当前渠道绑定的模型（逗号分隔）。 */
  channelModels: string
}

/**
 * `seedance-2.6-flash` 的供货方切换卡（2026-12-29）：
 *   - 开关打开（默认）：720P/1080P 走选定的有赞链路；
 *   - 有赞主力 z-seedance-2.6 明确提交失败时，720P 先兜底有赞特惠档
 *     z-seedance-2.6-flash-720p-promo，再兜底 MegaAI m1（1080P 直接落 m1）；
 *   - 开关关闭 / 目标选 MegaAI m1：720P/1080P 也直走 m1，有赞一个请求都不发。
 * 计费与展示恒按源模型 seedance-2.6-flash。
 */
export function Seedance26FlashYouzanCard({
  channelModels,
}: Seedance26FlashYouzanCardProps) {
  const { t } = useTranslation()
  const [policy, setPolicy] = useState<VideoRoutePolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setPolicy(await getVideoRoutePolicy())
    } catch {
      setPolicy(null)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    const refresh = () => {
      void load()
    }
    window.addEventListener('video-route-policy-changed', refresh)
    return () =>
      window.removeEventListener('video-route-policy-changed', refresh)
  }, [load])

  const model = policy?.seedance_26_flash_model ?? 'seedance-2.6-flash'
  const youzanModel =
    policy?.seedance_26_flash_youzan_model ?? 'z-seedance-2.6'
  const m1Model =
    policy?.seedance_26_flash_m1_model ?? 'seedance-2.6-flash-m1'
  const targets =
    policy?.seedance_26_flash_youzan_targets?.length
      ? policy.seedance_26_flash_youzan_targets
      : [youzanModel, 'z-seedance-2.6-flash-720p-promo', m1Model]
  const target = policy?.seedance_26_flash_youzan_target || targets[0] || ''
  const on = policy?.seedance_26_flash_youzan_enabled !== false && target !== m1Model

  const isRelevant = useMemo(() => {
    const owned = new Set(
      channelModels
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean)
    )
    return [model, ...targets].some((item) => owned.has(item))
  }, [channelModels, model, targets])

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      setBusy(true)
      try {
        const patch = await setSeedance26FlashYouzanRoute(nextOn, target)
        setPolicy(patch)
        toast.success(
          t(
            nextOn
              ? 'Youzan-first switch is on'
              : 'Youzan-first switch is off'
          )
        )
      } catch (error) {
        toast.error(
          (error as { response?: { data?: { message?: string } } })?.response
            ?.data?.message ?? t('Failed to update routing policy')
        )
      } finally {
        setBusy(false)
      }
    },
    [t, target]
  )

  const handleSelectTarget = useCallback(
    async (nextTarget: string) => {
      if (nextTarget === target || busy) return
      setBusy(true)
      try {
        const patch = await setSeedance26FlashYouzanRoute(
          nextTarget !== m1Model,
          nextTarget
        )
        setPolicy(patch)
        toast.success(t('Reroute target switched'))
      } catch (error) {
        toast.error(
          (error as { response?: { data?: { message?: string } } })?.response
            ?.data?.message ?? t('Failed to update routing policy')
        )
      } finally {
        setBusy(false)
      }
    },
    [busy, m1Model, t, target]
  )

  if (loading || !policy || !isRelevant) {
    return null
  }

  const toneClasses = on
    ? 'border-emerald-500/40 bg-emerald-500/[0.05]'
    : 'border-amber-500/50 bg-amber-500/[0.07]'
  const toneText = on ? 'text-emerald-600' : 'text-amber-600'

  return (
    <div className={cn('rounded-lg border p-3 transition-colors', toneClasses)}>
      <div className='flex items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className={cn('mt-0.5 shrink-0', toneText)}>
            <Route className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('Youzan first: {{model}}', { model })}
            </h4>
            <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
              {on
                ? t(
                    '720P/1080P runs {{target}} first; 720P falls back to {{promo}} then {{m1}} on definite submission failure. Billing stays on {{model}}.',
                    {
                      target,
                      promo: 'z-seedance-2.6-flash-720p-promo',
                      m1: m1Model,
                      model,
                    }
                  )
                : t(
                    'Youzan is off: {{model}} goes straight to {{m1}}; billing stays on {{model}}',
                    { model, m1: m1Model }
                  )}
            </p>
          </div>
        </div>
        <div className='flex shrink-0 items-center gap-2'>
          {busy && (
            <Loader2 className='text-muted-foreground h-3.5 w-3.5 animate-spin' />
          )}
          <Switch
            checked={on}
            disabled={busy}
            onCheckedChange={(next) => void handleToggle(next)}
            aria-label={t('Youzan first: {{model}}', { model })}
          />
        </div>
      </div>

      <div className='mt-3'>
        <span className='text-muted-foreground text-[11px] font-medium'>
          {t('Reroute target')}
        </span>
        <div
          role='radiogroup'
          aria-label={t('Reroute target')}
          className='mt-1.5 grid grid-cols-1 gap-2 sm:grid-cols-2'
        >
          {targets.map((option) => {
            const selected = target === option
            return (
              <button
                key={option}
                type='button'
                role='radio'
                aria-checked={selected}
                disabled={busy}
                onClick={() => void handleSelectTarget(option)}
                className={cn(
                  'rounded-md border p-2 text-left transition-colors',
                  'focus-visible:ring-ring focus-visible:ring-2 focus-visible:outline-none',
                  selected
                    ? 'border-emerald-500/50 bg-emerald-500/[0.08]'
                    : 'border-border/60 hover:border-border hover:bg-muted/40',
                  busy ? 'cursor-not-allowed opacity-70' : 'cursor-pointer'
                )}
              >
                <div className='flex items-start gap-1.5'>
                  <span
                    className={cn(
                      'mt-0.5 flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border',
                      selected
                        ? 'border-emerald-600 bg-emerald-600 text-white'
                        : 'border-muted-foreground/40'
                    )}
                  >
                    {selected ? <Check className='h-2.5 w-2.5' /> : null}
                  </span>
                  <span className='text-foreground break-all text-xs font-medium'>
                    {option}
                  </span>
                </div>
              </button>
            )
          })}
        </div>
      </div>
    </div>
  )
}
