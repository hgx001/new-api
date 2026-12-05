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
import { Check, Loader2, Repeat } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'

import {
  getVideoRoutePolicy,
  setSeedance25KivoEnabled,
  setSeedance25KivoFlash,
  setSeedance25KivoLimits,
  type VideoRoutePolicy,
} from '../api'

type Seedance25KivoCardProps = {
  /**
   * 当前渠道绑定的模型（逗号分隔）。
   *
   * 只在承载源模型（seedance-2.5-kivo，ch17 有赞 Wan3）的渠道抽屉里渲染 ——
   * 与其它路由卡同口径：在目标模型所在的 ch20 里显示这个开关，
   * 会让人以为按了会动整条渠道。
   */
  channelModels: string
}

/** kivo 这个商品可以走的三种去向，同时只有一种生效。 */
type KivoTarget = 'source' | 'doubao' | 'flash'

/** 切到某个去向后的 toast 文案键。用映射表而不是嵌套三元，免得读起来费劲。 */
const TARGET_SUCCESS_KEYS: Record<KivoTarget, string> = {
  source: 'Staying on the Youzan channel',
  doubao: 'Rerouted to seedance-2-5',
  flash: 'Rerouted to T3-seedance-2.5-flash',
}

/**
 * 「seedance-2.5-kivo」改派卡（2026-12-04 起，2026-12-05 重排版）。
 *
 * 一个商品名（seedance-2.5-kivo）只有一条链路在跑，可选三种去向：
 *
 *	source：留在有赞渠道（ch17）执行，默认；
 *	doubao：改派到 seedance-2-5（ch20 漫屋 ArcReel）；
 *	flash ：改派到 T3-seedance-2.5-flash（MegaAI）。
 *
 * 后两者后端互斥（打开一个自动关另一个），所以界面上做成**三选一**，
 * 而不是并排两颗开关 —— 两颗开关会让人以为能同时开、或分不清
 * 「下面那组时长/每日条数」到底约束的是哪一个目标（2026-12-05 用户反馈）。
 *
 * 条件区只显示**当前生效去向**的输入框，标题里直接写目标模型名；
 * 未生效那一路的已配置值缩成一行摘要挂在选项上，不会丢信息。
 *
 * 三点必须留在卡片上，否则运营会误判：
 *  1. 计费不变 —— 客户买的还是 kivo 那个名字，就按那个按次价收；
 *  2. 与 T3/T5 那些开关互不影响（别的商品，只是目标相同）；
 *  3. 三类请求自动留在有赞：目标模型没可用渠道、带参考视频/音频、
 *     素材数超过目标上限。
 */
export function Seedance25KivoCard(props: Seedance25KivoCardProps) {
  const { t } = useTranslation()
  const [policy, setPolicy] = useState<VideoRoutePolicy | null>(null)
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState(false)
  // 三个输入框的草稿值：与「已保存值」分开存 ——
  // 改到一半还没点保存时，卡片不能显示成「已改」。
  const [maxPerDayInput, setMaxPerDayInput] = useState('')
  const [minSecondsInput, setMinSecondsInput] = useState('')
  const [maxSecondsInput, setMaxSecondsInput] = useState('')
  // flash 那一路的窗口草稿值（与豆包那一路分开存）
  const [flashMinInput, setFlashMinInput] = useState('')
  const [flashMaxInput, setFlashMaxInput] = useState('')

  const applyLimits = useCallback((next: VideoRoutePolicy) => {
    setMaxPerDayInput(
      (next.seedance25_kivo_max_per_day ?? 0) > 0
        ? String(next.seedance25_kivo_max_per_day)
        : ''
    )
    setMinSecondsInput(
      (next.seedance25_kivo_min_seconds ?? 0) > 0
        ? String(next.seedance25_kivo_min_seconds)
        : ''
    )
    setMaxSecondsInput(
      (next.seedance25_kivo_max_seconds ?? 0) > 0
        ? String(next.seedance25_kivo_max_seconds)
        : ''
    )
    setFlashMinInput(
      (next.seedance25_kivo_flash_min_seconds ?? 0) > 0
        ? String(next.seedance25_kivo_flash_min_seconds)
        : ''
    )
    setFlashMaxInput(
      (next.seedance25_kivo_flash_max_seconds ?? 0) > 0
        ? String(next.seedance25_kivo_flash_max_seconds)
        : ''
    )
  }, [])

  const load = useCallback(async () => {
    try {
      const next = await getVideoRoutePolicy()
      setPolicy(next)
      applyLimits(next)
    } catch {
      // 拉不到就不显示这张卡：与其显示一个不知道状态的开关，不如不显示。
      setPolicy(null)
    } finally {
      setLoading(false)
    }
  }, [applyLimits])

  useEffect(() => {
    void load()
  }, [load])

  const sourceModels = useMemo(
    () => policy?.seedance25_kivo_source_models ?? [],
    [policy]
  )
  const targetModel = policy?.seedance25_kivo_target_model ?? ''
  const flashTarget = policy?.seedance25_kivo_flash_target_model ?? ''
  // 只按**源模型**判断是否渲染，不看目标模型：目标 seedance-2-5 所在的
  // 渠道（ch20）上还挂着别的与这个开关无关的模型，在它们的抽屉里显示
  // 这张卡会让人以为按了会动整条渠道。
  const isRelevant = useMemo(() => {
    if (sourceModels.length === 0) return false
    const models = props.channelModels
      .split(',')
      .map((model) => model.trim())
      .filter(Boolean)
    return sourceModels.some((model) => models.includes(model))
  }, [props.channelModels, sourceModels])

  /**
   * 切换去向。
   *
   * 三选一 → 一次请求：后端两个开关互斥，开一个就自动关另一个，
   * 所以「豆包 → flash」只需要打开 flash，不需要先关豆包（多一次请求
   * 反而会多一份审计噪声）。返回的策略整体覆盖本地状态。
   */
  const handleSelect = useCallback(
    async (next: KivoTarget, current: KivoTarget) => {
      if (busy || next === current) return
      setBusy(true)
      try {
        let updated: VideoRoutePolicy
        if (next === 'doubao') {
          updated = await setSeedance25KivoEnabled(true)
        } else if (next === 'flash') {
          updated = await setSeedance25KivoFlash({ enabled: true })
        } else if (current === 'doubao') {
          updated = await setSeedance25KivoEnabled(false)
        } else {
          updated = await setSeedance25KivoFlash({ enabled: false })
        }
        setPolicy(updated)
        // 刻意**不**调 applyLimits：切换去向只表达「这条路通不通」，
        // 不该动输入框里的草稿。调了的话，运营先填好 15 条 / 25 秒、
        // 再去切去向，数字会被后端当前值（0 = 不限）覆盖成空 ——
        // 接着点保存提交的就是 0（2026-12-05 线上实测踩到，审计里可查）。
        toast.success(t(TARGET_SUCCESS_KEYS[next]))
      } catch (error) {
        toast.error(
          (error as { response?: { data?: { message?: string } } })?.response
            ?.data?.message ?? t('Failed to update routing policy')
        )
      } finally {
        setBusy(false)
      }
    },
    [busy, t]
  )

  /** 保存 flash 那一路的时长窗口（与豆包那一路的窗口各自独立）。 */
  const handleFlashWindowSave = useCallback(async () => {
    const parse = (raw: string): number | null => {
      const trimmed = raw.trim()
      if (trimmed === '') return 0
      const value = Number(trimmed)
      if (!Number.isInteger(value) || value < 0) return null
      return value
    }
    const minSeconds = parse(flashMinInput)
    const maxSeconds = parse(flashMaxInput)
    if (minSeconds === null || maxSeconds === null) {
      toast.error(
        t('Enter a non-negative integer, or leave it empty for no limit')
      )
      return
    }
    if (minSeconds > 0 && maxSeconds > 0 && minSeconds > maxSeconds) {
      toast.error(t('Minimum seconds must not exceed maximum seconds'))
      return
    }
    setBusy(true)
    try {
      const next = await setSeedance25KivoFlash({ minSeconds, maxSeconds })
      setPolicy(next)
      applyLimits(next)
      toast.success(t('Flash reroute limits saved'))
    } catch (error) {
      toast.error(
        (error as { response?: { data?: { message?: string } } })?.response
          ?.data?.message ?? t('Failed to update routing policy')
      )
    } finally {
      setBusy(false)
    }
  }, [applyLimits, flashMaxInput, flashMinInput, t])

  /**
   * 保存每日条数与时长窗口（2026-12-04）。
   *
   * 与去向开关分开提交：这个按钮表达「这天送多少条 / 哪几档时长」，
   * 去向表达「这条路通不通」。合成一个请求会让「改额度」顺带拨开关。
   *
   * 空值 = 不限（0）。清空输入框再保存即取消该侧限制。
   */
  const handleLimitsSave = useCallback(async () => {
    const parse = (raw: string): number | null => {
      const trimmed = raw.trim()
      if (trimmed === '') return 0
      const value = Number(trimmed)
      if (!Number.isInteger(value) || value < 0) return null
      return value
    }
    const maxPerDay = parse(maxPerDayInput)
    const minSeconds = parse(minSecondsInput)
    const maxSeconds = parse(maxSecondsInput)
    if (maxPerDay === null || minSeconds === null || maxSeconds === null) {
      toast.error(
        t('Enter a non-negative integer, or leave it empty for no limit')
      )
      return
    }
    if (minSeconds > 0 && maxSeconds > 0 && minSeconds > maxSeconds) {
      toast.error(t('Minimum seconds must not exceed maximum seconds'))
      return
    }

    setBusy(true)
    try {
      const next = await setSeedance25KivoLimits({
        maxPerDay,
        minSeconds,
        maxSeconds,
      })
      setPolicy(next)
      applyLimits(next)
      toast.success(t('Reroute limits saved'))
    } catch (error) {
      toast.error(
        (error as { response?: { data?: { message?: string } } })?.response
          ?.data?.message ?? t('Failed to update routing policy')
      )
    } finally {
      setBusy(false)
    }
  }, [applyLimits, maxPerDayInput, maxSecondsInput, minSecondsInput, t])

  if (loading || !policy || !isRelevant) {
    return null
  }

  const doubaoOn = Boolean(policy.seedance25_kivo_enabled)
  const flashOn = Boolean(policy.seedance25_kivo_flash_enabled)
  // 后端先判 flash，再判豆包（两个理论上不会同时为 true，写入口已互斥）；
  // 这里跟后端同序，避免极端脏数据下界面显示与真实执行不一致。
  let active: KivoTarget = 'source'
  if (flashOn) {
    active = 'flash'
  } else if (doubaoOn) {
    active = 'doubao'
  }

  const maxPerDayValue = policy.seedance25_kivo_max_per_day ?? 0
  const routedToday = policy.seedance25_kivo_routed_today ?? 0
  const quotaRemaining = policy.seedance25_kivo_quota_remaining ?? 0
  const quotaExhausted = Boolean(policy.seedance25_kivo_quota_exhausted)

  const doubaoWindowMin = policy.seedance25_kivo_min_seconds ?? 0
  const doubaoWindowMax = policy.seedance25_kivo_max_seconds ?? 0
  const flashWindowMin = policy.seedance25_kivo_flash_min_seconds ?? 0
  const flashWindowMax = policy.seedance25_kivo_flash_max_seconds ?? 0

  /** 时长窗口的一句话摘要：两边界都没配就说「不限」。 */
  const windowSummary = (minSeconds: number, maxSeconds: number): string => {
    if (minSeconds > 0 && maxSeconds > 0) {
      return t('{{min}}–{{max}} seconds', { min: minSeconds, max: maxSeconds })
    }
    if (minSeconds > 0) {
      return t('At least {{min}} seconds', { min: minSeconds })
    }
    if (maxSeconds > 0) {
      return t('At most {{max}} seconds', { max: maxSeconds })
    }
    return t('No duration limit')
  }

  const doubaoSummary = [
    windowSummary(doubaoWindowMin, doubaoWindowMax),
    maxPerDayValue > 0
      ? t('Max {{max}} per day', { max: maxPerDayValue })
      : null,
  ]
    .filter(Boolean)
    .join(' · ')

  const flashSummary = windowSummary(flashWindowMin, flashWindowMax)

  let activeTargetName = t('the Youzan channel')
  if (active === 'flash') {
    activeTargetName = flashTarget
  } else if (active === 'doubao') {
    activeTargetName = targetModel
  }

  const options: Array<{
    key: KivoTarget
    title: string
    subtitle: string
    summary: string
  }> = [
    {
      key: 'source',
      title: t('Stay on the Youzan channel'),
      subtitle: t('Youzan Wan3, the default link'),
      summary: t('No extra limits'),
    },
    {
      key: 'doubao',
      title: t('Reroute to {{target}}', { target: targetModel }),
      subtitle: t('Doubao / ArcReel'),
      summary: doubaoSummary,
    },
    {
      key: 'flash',
      title: t('Reroute to {{target}}', { target: flashTarget }),
      subtitle: t('MegaAI'),
      summary: flashSummary,
    },
  ]

  return (
    <div className='border-border/60 bg-card/40 rounded-lg border p-3'>
      {/* 头部：这个卡管的是谁、现在走到哪 */}
      <div className='flex items-start justify-between gap-3'>
        <div className='flex min-w-0 items-start gap-2'>
          <span className='text-muted-foreground mt-0.5 shrink-0'>
            <Repeat className='h-4 w-4' />
          </span>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('seedance-2.5-kivo reroute target')}
            </h4>
            <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
              {t(
                'Source model {{source}}; customers are still billed for it',
                { source: sourceModels.join(' / ') }
              )}
            </p>
          </div>
        </div>
        <span
          className={cn(
            'shrink-0 rounded-full px-2 py-0.5 text-[11px] font-semibold whitespace-nowrap',
            active === 'source'
              ? 'bg-slate-500/15 text-slate-600'
              : 'bg-emerald-500/15 text-emerald-600'
          )}
        >
          {active === 'source'
            ? t('Effective now: Youzan channel')
            : t('Effective now: {{target}}', { target: activeTargetName })}
        </span>
      </div>

      {/* 去向三选一：后端互斥，界面上也必须只有一个「已选中」 */}
      <div className='mt-3'>
        <div className='flex items-baseline justify-between gap-2'>
          <span className='text-foreground flex items-center gap-1.5 text-xs font-semibold'>
            <span className='bg-muted text-muted-foreground flex h-4 w-4 items-center justify-center rounded-full text-[10px]'>
              1
            </span>
            {t('Where should these requests run?')}
          </span>
          <span className='text-muted-foreground text-[11px]'>
            {t('One target at a time; switching takes effect immediately.')}
          </span>
        </div>
        <div
          role='radiogroup'
          aria-label={t('Where should these requests run?')}
          className='mt-2 grid gap-2 sm:grid-cols-3'
        >
          {options.map((option) => {
            const selected = option.key === active
            return (
              <button
                key={option.key}
                type='button'
                role='radio'
                aria-checked={selected}
                disabled={busy}
                onClick={() => void handleSelect(option.key, active)}
                className={cn(
                  'rounded-md border p-2.5 text-left transition-colors',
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
                        'text-xs leading-tight font-semibold',
                        selected ? 'text-emerald-700' : 'text-foreground'
                      )}
                    >
                      {option.title}
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[11px] leading-tight'>
                      {option.subtitle}
                    </div>
                  </div>
                </div>
                {/* 未生效那一路的已配置条件也露出来一行，避免「看不见就等于没了」 */}
                <div className='text-muted-foreground mt-1.5 text-[11px] leading-tight'>
                  {option.summary}
                </div>
              </button>
            )
          })}
        </div>
      </div>

      {/* 条件区：只显示当前去向的条件，标题写清对谁生效 */}
      <div className='border-border/50 bg-muted/20 mt-3 rounded-md border p-2.5'>
        <div className='flex items-center gap-1.5'>
          <span className='bg-muted text-muted-foreground flex h-4 w-4 shrink-0 items-center justify-center rounded-full text-[10px]'>
            2
          </span>
          <span className='text-foreground text-xs font-semibold'>
            {active === 'source'
              ? t('Conditions by target (not active while rerouting is off)')
              : t('Conditions that apply only to {{target}}', {
                  target: activeTargetName,
                })}
          </span>
        </div>

        {active === 'source' ? (
          <div className='text-muted-foreground mt-1.5 space-y-0.5 text-[11px] leading-relaxed'>
            <div>
              {targetModel}: {doubaoSummary}
            </div>
            <div>
              {flashTarget}: {flashSummary}
            </div>
          </div>
        ) : null}
        {active === 'doubao' ? (
          <>
            <div className='mt-2 flex flex-wrap items-end gap-x-6 gap-y-3'>
              <div>
                <Label
                  htmlFor='seedance25-kivo-max-per-day'
                  className='text-foreground text-xs font-semibold'
                >
                  {t('Max reroutes per day')}
                </Label>
                <p className='text-muted-foreground mt-0.5 text-[11px]'>
                  {t('Leave empty for no limit')}
                </p>
                <Input
                  id='seedance25-kivo-max-per-day'
                  type='number'
                  min={0}
                  step={1}
                  inputMode='numeric'
                  value={maxPerDayInput}
                  disabled={busy}
                  onChange={(event) => setMaxPerDayInput(event.target.value)}
                  placeholder={t('No limit')}
                  className='mt-1 h-8 w-24'
                />
              </div>

              <div>
                <Label
                  htmlFor='seedance25-kivo-min-seconds'
                  className='text-foreground text-xs font-semibold'
                >
                  {t('Only reroute videos of at least (seconds)')}
                </Label>
                <p className='text-muted-foreground mt-0.5 text-[11px]'>
                  {t('Empty means no lower bound')}
                </p>
                <Input
                  id='seedance25-kivo-min-seconds'
                  type='number'
                  min={0}
                  step={1}
                  inputMode='numeric'
                  value={minSecondsInput}
                  disabled={busy}
                  onChange={(event) => setMinSecondsInput(event.target.value)}
                  placeholder={t('No limit')}
                  className='mt-1 h-8 w-24'
                />
              </div>

              <div>
                <Label
                  htmlFor='seedance25-kivo-max-seconds'
                  className='text-foreground text-xs font-semibold'
                >
                  {t('Only reroute videos of at most (seconds)')}
                </Label>
                <p className='text-muted-foreground mt-0.5 text-[11px]'>
                  {t('Empty means no upper bound')}
                </p>
                <Input
                  id='seedance25-kivo-max-seconds'
                  type='number'
                  min={0}
                  step={1}
                  inputMode='numeric'
                  value={maxSecondsInput}
                  disabled={busy}
                  onChange={(event) => setMaxSecondsInput(event.target.value)}
                  placeholder={t('No limit')}
                  className='mt-1 h-8 w-24'
                />
              </div>

              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={busy}
                onClick={() => void handleLimitsSave()}
              >
                {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : null}
                {t('Save')}
              </Button>
            </div>

            {/* 已送/剩余：运营判断「今天还能不能再送」的唯一依据。
                计数周期是北京时间凌晨 2 点（与豆包额度重置同点），
                不写清楚会让运营在 0-2 点之间误判。 */}
            {maxPerDayValue > 0 ? (
              <p
                className={cn(
                  'mt-2 text-[11px]',
                  quotaExhausted ? 'text-amber-600' : 'text-muted-foreground'
                )}
              >
                {quotaExhausted
                  ? t(
                      'Daily quota used up ({{routed}}/{{max}}); requests stay on the Youzan channel until 02:00 Beijing time',
                      { routed: routedToday, max: maxPerDayValue }
                    )
                  : t('Rerouted {{routed}}/{{max}} today, {{remaining}} left', {
                      routed: routedToday,
                      max: maxPerDayValue,
                      remaining: quotaRemaining,
                    })}
              </p>
            ) : null}
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.'
              )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.'
              )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'Requests carrying a reference video or audio, more than 10 reference images, or when the target has no available channel, stay on the Youzan channel.'
              )}
            </p>
          </>
        ) : null}
        {active === 'flash' ? (
          <>
            <div className='mt-2 flex flex-wrap items-end gap-x-6 gap-y-3'>
              <div>
                <Label
                  htmlFor='seedance25-kivo-flash-min-seconds'
                  className='text-foreground text-xs font-semibold'
                >
                  {t('Only reroute videos of at least (seconds)')}
                </Label>
                <p className='text-muted-foreground mt-0.5 text-[11px]'>
                  {t('Empty means no lower bound')}
                </p>
                <Input
                  id='seedance25-kivo-flash-min-seconds'
                  type='number'
                  min={0}
                  step={1}
                  inputMode='numeric'
                  value={flashMinInput}
                  disabled={busy}
                  onChange={(event) => setFlashMinInput(event.target.value)}
                  placeholder={t('No limit')}
                  className='mt-1 h-8 w-24'
                />
              </div>
              <div>
                <Label
                  htmlFor='seedance25-kivo-flash-max-seconds'
                  className='text-foreground text-xs font-semibold'
                >
                  {t('Only reroute videos of at most (seconds)')}
                </Label>
                <p className='text-muted-foreground mt-0.5 text-[11px]'>
                  {t('Empty means no upper bound')}
                </p>
                <Input
                  id='seedance25-kivo-flash-max-seconds'
                  type='number'
                  min={0}
                  step={1}
                  inputMode='numeric'
                  value={flashMaxInput}
                  disabled={busy}
                  onChange={(event) => setFlashMaxInput(event.target.value)}
                  placeholder={t('No limit')}
                  className='mt-1 h-8 w-24'
                />
              </div>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={busy}
                onClick={() => void handleFlashWindowSave()}
              >
                {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : null}
                {t('Save')}
              </Button>
            </div>

            <p className='text-muted-foreground mt-2 text-[11px] leading-relaxed'>
              {t(
                'Requests outside the duration window stay on the Youzan channel.'
              )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'This target has no daily quota: every request within the window is rerouted.'
              )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.'
              )}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-relaxed'>
              {t(
                'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.'
              )}
            </p>
          </>
        ) : null}
      </div>

      {/* 底部固定说明：三件运营最容易误判的事，与去向无关 */}
      <ul className='text-muted-foreground mt-2 space-y-0.5 text-[11px] leading-relaxed'>
        <li>
          {t(
            'Pricing is unchanged: customers are still billed for the model they requested.'
          )}
        </li>
        <li>
          {t(
            'Independent of other reroute switches: it applies only to seedance-2.5-kivo.'
          )}
        </li>
        <li>
          {t(
            'Routing changes take effect immediately; the limits above take effect after you press Save.'
          )}
        </li>
      </ul>
    </div>
  )
}
