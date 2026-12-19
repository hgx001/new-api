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
  setTiktokFastReroute,
  type VideoRoutePolicy,
} from '../api'

/** 两个可选目标的展示信息（与后端 tiktok_fast_reroute_targets 同源，只做文案）。 */
const TARGET_COPY: Record<string, { labelKey: string; detailKey: string }> = {
  'sd-seedance-2.0': {
    labelKey: 'Standard tier',
    detailKey: 'Same platform, better quality (4–15s, 9:16)',
  },
  'sd-seedance-2.0mini': {
    labelKey: 'Mini tier',
    detailKey: 'Doubao Mini, cheaper and quicker (4–15s, 480P/720P)',
  },
}

/** 后端没给目标集合时的兜底（与 TARGET_COPY 的键同源）。 */
const TARGET_FALLBACK = ['sd-seedance-2.0', 'sd-seedance-2.0mini']

type TiktokFastRerouteCardProps = {
  /** 当前渠道绑定的模型（逗号分隔）。 */
  channelModels: string
}

/**
 * `sd-seedance-2.0fast` 的**手动**改派开关（2026-12-19）。
 *
 * fast 档实测排队慢：打开后它的请求默认改派到标准档或 Mini 档，
 * 计费仍按 fast 档（客户买哪档付哪档）。客户端还可以在请求体里带
 * `metadata.route_target` 逐单覆盖（总开关关掉时任何参数都不生效）。
 *
 * 只在承载 fast 档（或两个目标档）的渠道抽屉里渲染 —— 别的渠道里按这个开关
 * 会改到整条商品的路由，与那个渠道无关。
 */
export function TiktokFastRerouteCard({
  channelModels,
}: TiktokFastRerouteCardProps) {
  const { t } = useTranslation()
  const [policy, setPolicy] = useState<VideoRoutePolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setPolicy(await getVideoRoutePolicy())
    } catch {
      // 拉不到就不显示：与其显示一个不知道状态的开关，不如不显示。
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

  const source = policy?.tiktok_fast_reroute_source ?? 'sd-seedance-2.0fast'
  const target = policy?.tiktok_fast_reroute_target ?? ''
  const targets = useMemo(
    () => policy?.tiktok_fast_reroute_targets ?? TARGET_FALLBACK,
    [policy]
  )
  const requestField =
    policy?.tiktok_fast_reroute_request_field ?? 'route_target'

  const isRelevant = useMemo(() => {
    const owned = new Set(
      channelModels
        .split(',')
        .map((model) => model.trim())
        .filter(Boolean)
    )
    return [source, ...targets].some((model) => owned.has(model))
  }, [channelModels, source, targets])

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      // 首次打开必须带默认目标，否则「开着但没目标」什么都不改派。
      const fallback = target || targets[0]
      setBusy(true)
      try {
        setPolicy(
          await setTiktokFastReroute({ enabled: nextOn, target: fallback })
        )
        window.dispatchEvent(new Event('video-route-policy-changed'))
        toast.success(
          t(nextOn ? 'Fast tier reroute is on' : 'Fast tier reroute is off')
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
    [t, target, targets]
  )

  const handleSelectTarget = useCallback(
    async (nextTarget: string) => {
      if (nextTarget === target || busy) return
      setBusy(true)
      try {
        setPolicy(await setTiktokFastReroute({ target: nextTarget }))
        window.dispatchEvent(new Event('video-route-policy-changed'))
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
    [busy, t, target]
  )

  if (loading || !policy || !isRelevant) {
    return null
  }

  const on = Boolean(policy.tiktok_fast_reroute_enabled) && target !== ''
  const toneClasses = on
    ? 'border-sky-500/40 bg-sky-500/[0.05]'
    : 'border-slate-500/40 bg-slate-500/[0.05]'
  const toneText = on ? 'text-sky-600' : 'text-slate-600'

  let detail = t(
    'Requests to {{source}} stay on the original link. Turn on to reroute them to {{target}} (billing stays on {{source}})',
    { source, target: target || targets[0] }
  )
  if (on) {
    detail = t(
      'Requests to {{source}} (4–15s, at most 9 images, no reference video/audio or first/last frame) route to {{target}}; billing stays on {{source}}',
      { source, target }
    )
  }

  return (
    <div className={cn('rounded-lg border p-3 transition-colors', toneClasses)}>
      <div className='flex items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className={cn('mt-0.5 shrink-0', toneText)}>
            <Route className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('Fast tier manual reroute')}
            </h4>
            <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
              {detail}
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
            {t(on ? 'Fast tier reroute is on' : 'Fast tier reroute is off')}
          </span>
          <Switch
            checked={on}
            disabled={busy}
            onCheckedChange={handleToggle}
            className='h-6! w-11! data-checked:bg-sky-600! data-[size=default]:h-6! data-[size=default]:w-11!'
            aria-label={t('Fast tier manual reroute')}
          />
          {busy ? (
            <Loader2 className='text-muted-foreground h-3.5 w-3.5 animate-spin' />
          ) : null}
        </div>
      </div>

      {/* 目标二选一：标准档（同平台、画质优先）/ Mini 档（豆包、便宜更快）。
          只改档、不动开关，所以开关关着也允许预选。 */}
      <div className='mt-3'>
        <span className='text-muted-foreground text-[11px] font-medium'>
          {t('Reroute target')}
        </span>
        <div
          role='radiogroup'
          aria-label={t('Reroute target')}
          className='mt-1.5 grid grid-cols-2 gap-2'
        >
          {targets.map((option) => {
            const copy = TARGET_COPY[option]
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
                    ? 'border-sky-500/50 bg-sky-500/[0.08]'
                    : 'border-border/60 hover:border-border hover:bg-muted/40',
                  busy ? 'cursor-not-allowed opacity-70' : 'cursor-pointer'
                )}
              >
                <div className='flex items-start gap-1.5'>
                  <span
                    className={cn(
                      'mt-0.5 flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded-full border',
                      selected
                        ? 'border-sky-600 bg-sky-600 text-white'
                        : 'border-muted-foreground/40'
                    )}
                  >
                    {selected ? <Check className='h-2.5 w-2.5' /> : null}
                  </span>
                  <div className='min-w-0'>
                    <div
                      className={cn(
                        'text-xs leading-tight font-semibold',
                        selected ? 'text-sky-700' : 'text-foreground'
                      )}
                    >
                      {copy ? t(copy.labelKey) : option}
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[10px] leading-snug'>
                      {copy ? t(copy.detailKey) : option}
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
