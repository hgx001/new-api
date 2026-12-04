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
import { Loader2, Repeat } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

import {
  getVideoRoutePolicy,
  setT3T5Seedance25Enabled,
  type VideoRoutePolicy,
} from '../api'

type T3T5Seedance25CardProps = {
  /**
   * 当前渠道绑定的模型（逗号分隔）。
   *
   * 只在承载源模型（T3-seedance-2.5 / T5-seedance-2.5，ch33 MegaAI）的渠道
   * 抽屉里渲染 —— 与其它路由卡同口径：在无关渠道（含目标模型所在的 ch20）
   * 里显示这个开关，会让人以为按了会动整条渠道。
   */
  channelModels: string
}

/**
 * 「MegaAI T3/T5 → seedance-2-5」手动改派开关（2026-12-04）。
 *
 * 一个开关 = T3/T5 这两个商品由谁来跑：
 *
 *	打开：T3-seedance-2.5 / T5-seedance-2.5 的请求内部改名为
 *	       seedance-2-5（渠道 20 漫屋 ArcReel）执行；
 *	关闭（默认）：留在 MegaAI 渠道（ch33）。
 *
 * 三点必须写在卡片上，否则运营会误判：
 *  1. 计费不变 —— 客户买的还是 T3/T5 那个名字，就按那个按次价收；
 *  2. 与其它换货开关**不互斥**（另一个商品），不是二选一；
 *  3. 两类请求自动留在 MegaAI：目标模型没可用渠道、带参考视频/音频。
 */
export function T3T5Seedance25Card(props: T3T5Seedance25CardProps) {
  const { t } = useTranslation()
  const [policy, setPolicy] = useState<VideoRoutePolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setPolicy(await getVideoRoutePolicy())
    } catch {
      // 拉不到就不显示这张卡：与其显示一个不知道状态的开关，不如不显示。
      setPolicy(null)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const sourceModels = useMemo(
    () => policy?.t3t5_seedance25_source_models ?? [],
    [policy]
  )
  const targetModel = policy?.t3t5_seedance25_target_model ?? ''
  // 只按**源模型**判断是否渲染，不看目标模型：目标 seedance-2-5 所在的
  // 渠道（ch20）上还挂着 7 个与这个开关无关的模型，在它们的抽屉里显示
  // 这张卡会让人以为按了会动整条渠道。
  const isRelevant = useMemo(() => {
    if (sourceModels.length === 0) return false
    const models = props.channelModels
      .split(',')
      .map((model) => model.trim())
      .filter(Boolean)
    return sourceModels.some((model) => models.includes(model))
  }, [props.channelModels, sourceModels])

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      setBusy(true)
      try {
        setPolicy(await setT3T5Seedance25Enabled(nextOn))
        toast.success(
          t(
            nextOn
              ? 'Rerouted to seedance-2-5'
              : 'Staying on the MegaAI channel'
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
    [t]
  )

  if (loading || !policy || !isRelevant) {
    return null
  }

  const on = Boolean(policy.t3t5_seedance25_enabled)
  const sourceLabel = sourceModels.join(' / ')
  const toneClasses = on
    ? 'border-emerald-500/40 bg-emerald-500/[0.05]'
    : 'border-slate-500/40 bg-slate-500/[0.05]'
  const toneText = on ? 'text-emerald-600' : 'text-slate-600'
  const detail = on
    ? t(
        'Requests to {{source}} run on {{target}}; customers are still billed for {{source}}',
        { source: sourceLabel, target: targetModel }
      )
    : t(
        'Requests to {{source}} stay on the MegaAI channel; turn on to run them on {{target}}',
        { source: sourceLabel, target: targetModel }
      )

  return (
    <div className={cn('rounded-lg border p-3 transition-colors', toneClasses)}>
      <div className='flex items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className={cn('mt-0.5 shrink-0', toneText)}>
            <Repeat className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('MegaAI T3/T5 → seedance-2-5 reroute')}
            </h4>
            <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
              {detail}
            </p>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-2'>
          <span
            className={cn('text-xs font-semibold whitespace-nowrap', toneText)}
          >
            {t(
              on ? 'Rerouted to seedance-2-5' : 'Staying on the MegaAI channel'
            )}
          </span>
          <Switch
            checked={on}
            disabled={busy}
            onCheckedChange={handleToggle}
            className='h-6! w-11! data-checked:bg-emerald-600! data-[size=default]:h-6! data-[size=default]:w-11!'
            aria-label={t('MegaAI T3/T5 → seedance-2-5 reroute')}
          />
          {busy ? (
            <Loader2 className='text-muted-foreground h-3.5 w-3.5 animate-spin' />
          ) : null}
        </div>
      </div>

      {/* 抽屉是表单，保存才生效；这个开关是即时 POST。不写清楚，
          运营按完开关会再去找保存按钮。 */}
      <p className='text-muted-foreground mt-2 text-[11px]'>
        {t('Takes effect immediately. No need to save.')}
      </p>
      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t(
          'Pricing is unchanged: customers are still billed for the model they requested.'
        )}
      </p>
      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t('Independent of other reroute switches: it applies only to T3/T5.')}
      </p>
      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t(
          'Requests carrying a reference video or audio, or when the target has no available channel, stay on the MegaAI channel.'
        )}
      </p>
    </div>
  )
}
