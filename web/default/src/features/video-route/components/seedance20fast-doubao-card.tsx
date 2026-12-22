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
  setSeedance20FastDoubaoEnabled,
  type VideoRoutePolicy,
} from '../api'

type Seedance20FastDoubaoCardProps = {
  /**
   * 当前渠道绑定的模型（逗号分隔）。
   *
   * 一个商品两条链路（豆包官网 ch20 / MegaAI m1），所以两个渠道的抽屉里
   * 都要显示这张卡：在豆包渠道里说「关掉豆包」，在 m1 渠道里说
   * 「豆包还开着、只是兜底」—— 开关本身是全局的，只控制哪条链路先跑。
   */
  channelModels: string
}

/**
 * 「豆包优先（seedance-2.0fast）」开关 —— 一个开关 = 这个商品先走哪条链路。
 *
 * 商品：seedance-2.0fast（2026-12-22 由 seedance-2-0-fast 改名）。
 * 两条链路规格与价格完全一致（4–15 秒、480p ¥0.11 / 720p ¥0.18 元每秒）：
 *
 *   打开（默认）：豆包官网 Fast 优先；提交失败（确定未被受理）自动再试一次 m1。
 *   关闭：直走 seedance-2.0-fast-m1，豆包一个请求都不发（成本/稳定性应急）。
 *
 * 与「豆包链路开关」不同：那个开关管促销族（seedance2.5）的成本调度，
 * 这个只管 seedance-2.0fast 这一个商品的供货方，不碰别的规则。
 */
export function Seedance20FastDoubaoCard({
  channelModels,
}: Seedance20FastDoubaoCardProps) {
  const { t } = useTranslation()
  const [policy, setPolicy] = useState<VideoRoutePolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    try {
      setPolicy(await getVideoRoutePolicy())
    } catch {
      // 拉不到就不显示这张卡：宁可没有按钮，也不显示状态不明的开关。
      setPolicy(null)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const doubaoModel = policy?.seedance_20_fast_model ?? 'seedance-2.0fast'
  const m1Model = policy?.seedance_20_fast_m1_model ?? 'seedance-2.0-fast-m1'
  const isRelevant = useMemo(() => {
    return channelModels
      .split(',')
      .map((model) => model.trim())
      .filter(Boolean)
      .some((model) => model === doubaoModel || model === m1Model)
  }, [channelModels, doubaoModel, m1Model])

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      setBusy(true)
      try {
        setPolicy(await setSeedance20FastDoubaoEnabled(nextOn))
        toast.success(
          t(nextOn ? 'Doubao-first switch is on' : 'Doubao-first switch is off')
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

  const on = policy.seedance_20_fast_doubao_enabled !== false
  const toneClasses = on
    ? 'border-emerald-500/40 bg-emerald-500/[0.05]'
    : 'border-amber-500/50 bg-amber-500/[0.07]'
  const toneText = on ? 'text-emerald-600' : 'text-amber-600'

  return (
    <div className={cn('rounded-lg border p-3 transition-colors', toneClasses)}>
      <div className='flex items-start justify-between gap-4'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className={cn('mt-0.5 shrink-0', toneText)}>
            <Repeat className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('Doubao first: {{model}}', { model: doubaoModel })}
            </h4>
            <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
              {on
                ? t(
                    'Doubao official runs {{model}} first; if submission fails it retries once on {{fallback}}',
                    { model: doubaoModel, fallback: m1Model }
                  )
                : t(
                    'Doubao is off: {{model}} goes straight to {{fallback}}; billing stays on {{model}}',
                    { model: doubaoModel, fallback: m1Model }
                  )}
            </p>
            <p className='text-muted-foreground/80 mt-1 text-[11px] leading-relaxed'>
              {t(
                'Both links sell the same spec (4–15s, 480p / 720p) at the same price, so switching never changes the bill'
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
            aria-label={t('Doubao first: {{model}}', { model: doubaoModel })}
          />
        </div>
      </div>
    </div>
  )
}
