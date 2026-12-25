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
  setPromo25ManualRoute,
  type VideoRoutePolicy,
} from '../api'
import {
  buildPromo25ManualView,
  PROMO25_TARGET_DETAIL_KEYS,
} from '../lib/promo25-manual-view'

type Promo25ManualRouteCardProps = {
  /** 当前渠道绑定的模型（逗号分隔）。 */
  channelModels: string
}

/**
 * `seedance2.5-特惠` 的手动优先路由卡（2026-12-25）。
 *
 * 交互对齐漫屋抽屉里已有的 `TiktokFastRerouteCard`：右上角总开关 + 下方目标按钮组。
 * 切目标只改预选目标、不动开关（预选后开开关立即生效；已开着时切目标立即切换链路）。
 *
 * 计费恒定按源模型 `seedance2.5-特惠`（¥0.20/秒 720P 口径），目标物理接不住时
 * 自动落回原有路由，不硬塞、不静默改参数。
 */
export function Promo25ManualRouteCard({
  channelModels,
}: Promo25ManualRouteCardProps) {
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

  const view = useMemo(
    () => buildPromo25ManualView(policy, channelModels),
    [policy, channelModels]
  )

  const applyPatch = useCallback((patch: Partial<VideoRoutePolicy>) => {
    setPolicy((prev) =>
      prev ? { ...prev, ...patch } : ({ ...patch } as VideoRoutePolicy)
    )
    window.dispatchEvent(new Event('video-route-policy-changed'))
  }, [])

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      const fallback = view.target || view.targets[0]
      setBusy(true)
      try {
        const patch = await setPromo25ManualRoute({
          enabled: nextOn,
          target: fallback,
        })
        applyPatch(patch)
        toast.success(
          t(
            nextOn
              ? '2.5 manual priority turned on'
              : '2.5 manual priority turned off'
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
    [applyPatch, t, view.target, view.targets]
  )

  const handleSelectTarget = useCallback(
    async (nextTarget: string) => {
      if (nextTarget === view.target || busy) return
      setBusy(true)
      try {
        const patch = await setPromo25ManualRoute({ target: nextTarget })
        applyPatch(patch)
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
    [applyPatch, busy, t, view.target]
  )

  if (loading || !policy || !view.isRelevant) {
    return null
  }

  const { on, source, target, targets, residentModel, requestField } = view
  const toneClasses = on
    ? 'border-emerald-500/40 bg-emerald-500/[0.05]'
    : 'border-slate-500/40 bg-slate-500/[0.05]'
  const toneText = on ? 'text-emerald-600' : 'text-slate-600'

  return (
    <div className={cn('rounded-lg border p-3 transition-colors', toneClasses)}>
      <div className='flex items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className={cn('mt-0.5 shrink-0', toneText)}>
            <Route className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('2.5 Special tier manual priority')}
            </h4>
            <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
              {on
                ? t(
                    'Requests to {{source}} prioritize {{target}} first. Requests the target cannot physically serve fall back to normal routing. Billing stays on {{source}}.',
                    { source, target }
                  )
                : t(
                    'Requests to {{source}} currently follow auto rules and resident model ({{resident}}). Turn on to prioritize the selected model; billing stays on {{source}}.',
                    { source, resident: residentModel }
                  )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'Clients may override per request with metadata.{{field}} ({{values}})',
                { field: requestField, values: targets.join(' / ') }
              )}
            </p>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-2'>
          <span
            className={cn('text-xs font-semibold whitespace-nowrap', toneText)}
          >
            {t(on ? 'Manual priority is on' : 'Manual priority is off')}
          </span>
          <Switch
            checked={on}
            disabled={busy}
            onCheckedChange={handleToggle}
            className='h-6! w-11! data-checked:bg-emerald-600! data-[size=default]:h-6! data-[size=default]:w-11!'
            aria-label={t('2.5 Special tier manual priority')}
          />
          {busy ? (
            <Loader2 className='text-muted-foreground h-3.5 w-3.5 animate-spin' />
          ) : null}
        </div>
      </div>

      <div className='mt-3'>
        <div className='flex items-center justify-between gap-2'>
          <span className='text-muted-foreground text-[11px] font-medium'>
            {t('Reroute target')}
          </span>
          {!on ? (
            <span className='text-[11px] text-amber-600'>
              {t(
                'Target preselected. Turn on the switch to apply immediately.'
              )}
            </span>
          ) : null}
        </div>
        <div
          role='radiogroup'
          aria-label={t('Reroute target')}
          className='mt-1.5 grid grid-cols-1 gap-2 sm:grid-cols-2'
        >
          {targets.map((option) => {
            const selected = target === option
            const detailKey = PROMO25_TARGET_DETAIL_KEYS[option]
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
                  <div className='min-w-0'>
                    <div
                      className={cn(
                        'text-xs leading-tight font-semibold break-all',
                        selected ? 'text-emerald-700' : 'text-foreground'
                      )}
                    >
                      {option}
                      {option === source ? (
                        <span className='ml-1.5 rounded bg-emerald-500/10 px-1 py-0.5 text-[10px] font-medium text-emerald-700'>
                          {t('Original link')}
                        </span>
                      ) : null}
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[10px] leading-snug'>
                      {detailKey ? t(detailKey) : option}
                    </div>
                  </div>
                </div>
              </button>
            )
          })}
        </div>
      </div>
    </div>
  )
}
