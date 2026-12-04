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

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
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

/**
 * 「seedance-2.5-kivo → seedance-2-5」手动改派开关（2026-12-04）。
 *
 * 一个开关 = kivo 这个商品由谁来跑：
 *
 *	打开：seedance-2.5-kivo 的请求内部改名为 seedance-2-5
 *	       （渠道 20 漫屋 ArcReel）执行；
 *	关闭（默认）：留在有赞渠道（ch17）。
 *
 * 2026-12-04 追加两个旋钮（用户需求：「限制一天只能路由 10 条，超过就走
 * 原路线；再加一个时长配置，比如只送大于 20 秒的」）：
 *
 *	每日条数：本周期送满就自动停（不再改派，请求落回有赞原链路）；
 *	时长窗口：只送 min ≤ 秒数 ≤ max 的请求，其余留在原链路。
 *
 * 三点必须写在卡片上，否则运营会误判：
 *  1. 计费不变 —— 客户买的还是 kivo 那个名字，就按那个按次价收；
 *  2. 与 T3/T5 那个开关**不互斥**（另一个商品，只是目标相同）；
 *  3. 三类请求自动留在有赞：目标模型没可用渠道、带参考视频/音频、
 *     参考图超过 10 张（目标只收 10 张，改派过去必 400）。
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

  const handleToggle = useCallback(
    async (nextOn: boolean) => {
      setBusy(true)
      try {
        const next = await setSeedance25KivoEnabled(nextOn)
        setPolicy(next)
        applyLimits(next)
        toast.success(
          t(
            nextOn
              ? 'Rerouted to seedance-2-5'
              : 'Staying on the Youzan channel'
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
    [applyLimits, t]
  )

  /**
   * 切换第二个目标（T3-seedance-2.5-flash）。
   *
   * 与豆包那一路互斥：后端会把另一个开关关掉，所以这里直接用返回的策略
   * **整体覆盖** —— 只改本地那一个布尔会让界面显示「两个都开着」。
   */
  const handleFlashToggle = useCallback(
    async (nextOn: boolean) => {
      setBusy(true)
      try {
        const next = await setSeedance25KivoFlash({ enabled: nextOn })
        setPolicy(next)
        applyLimits(next)
        toast.success(
          t(
            nextOn
              ? 'Rerouted to T3-seedance-2.5-flash'
              : 'Staying on the Youzan channel'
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
    [applyLimits, t]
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
   * 与开关分开提交：这个按钮表达「这天送多少条 / 哪几档时长」，
   * 开关表达「这条路通不通」。合成一个请求会让「改额度」顺带拨开关。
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

  const on = Boolean(policy.seedance25_kivo_enabled)
  const flashOn = Boolean(policy.seedance25_kivo_flash_enabled)
  const flashTarget = policy.seedance25_kivo_flash_target_model ?? ''
  const maxPerDayValue = policy.seedance25_kivo_max_per_day ?? 0
  const routedToday = policy.seedance25_kivo_routed_today ?? 0
  const quotaRemaining = policy.seedance25_kivo_quota_remaining ?? 0
  const quotaExhausted = Boolean(policy.seedance25_kivo_quota_exhausted)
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
        'Requests to {{source}} stay on the Youzan channel; turn on to run them on {{target}}',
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
              {t('seedance-2.5-kivo → seedance-2-5 reroute')}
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
              on ? 'Rerouted to seedance-2-5' : 'Staying on the Youzan channel'
            )}
          </span>
          <Switch
            checked={on}
            disabled={busy}
            onCheckedChange={handleToggle}
            className='h-6! w-11! data-checked:bg-emerald-600! data-[size=default]:h-6! data-[size=default]:w-11!'
            aria-label={t('seedance-2.5-kivo → seedance-2-5 reroute')}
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

      {/* 第二个目标（2026-12-04 用户需求）：「kivo 路由到 T3-seedance-2.5-flash
          这个开关也做一下手动控制和豆包互斥，开这个就关闭豆包，然后也可以配置
          多少秒时长才路由的选项。」

          与上面那颗豆包开关互斥：打开这里，后端会把豆包那一路关掉（返回的策略
          里两个字段都是最新值，前端整体覆盖）。 */}
      <div className='border-border/50 mt-3 border-t pt-3'>
        <div className='flex items-start justify-between gap-4'>
          <div className='min-w-0'>
            <h4 className='text-foreground text-sm font-semibold'>
              {t('Reroute to T3-seedance-2.5-flash')}
            </h4>
            <p className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
              {flashOn
                ? t(
                    'Requests to {{source}} run on {{target}}; customers are still billed for {{source}}',
                    { source: sourceLabel, target: flashTarget }
                  )
                : t(
                    'Requests to {{source}} stay on the Youzan channel; turn on to run them on {{target}}',
                    { source: sourceLabel, target: flashTarget }
                  )}
            </p>
          </div>
          <div className='flex shrink-0 items-center gap-2'>
            <span
              className={cn(
                'text-xs font-semibold whitespace-nowrap',
                flashOn ? 'text-emerald-600' : 'text-slate-600'
              )}
            >
              {t(
                flashOn
                  ? 'Rerouted to T3-seedance-2.5-flash'
                  : 'Staying on the Youzan channel'
              )}
            </span>
            <Switch
              checked={flashOn}
              disabled={busy}
              onCheckedChange={handleFlashToggle}
              className='h-6! w-11! data-checked:bg-emerald-600! data-[size=default]:h-6! data-[size=default]:w-11!'
              aria-label={t('Reroute to T3-seedance-2.5-flash')}
            />
            {busy ? (
              <Loader2 className='text-muted-foreground h-3.5 w-3.5 animate-spin' />
            ) : null}
          </div>
        </div>

        <p className='text-muted-foreground mt-2 text-[11px]'>
          {t(
            'Mutually exclusive with the Doubao reroute: turning this on switches the Doubao reroute off.'
          )}
        </p>

        <div className='mt-2 flex flex-wrap items-end gap-3'>
          <div>
            <Label
              htmlFor='seedance25-kivo-flash-min-seconds'
              className='text-foreground text-xs font-semibold'
            >
              {t('Only reroute videos of at least (seconds)')}
            </Label>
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

        <p className='text-muted-foreground mt-1 text-[11px]'>
          {t(
            'The flash target outputs 720p only: requests that explicitly ask for 1080P stay on the Youzan channel.'
          )}
        </p>
        <p className='text-muted-foreground mt-1 text-[11px]'>
          {t(
            'Requests carrying a reference video, or more than 10 reference images or 5 reference audios, stay on the Youzan channel.'
          )}
        </p>
      </div>

      {/* 每日条数与时长窗口（2026-12-04 用户需求）：
          「限制一天只能路由 10 条到豆包，超过就走原路线；再加一个时长配置，
           比如只送大于 20 秒的。」

          为什么单独一块：开关表达「这条路通不通」，这块表达「这天送多少条、
          哪几档时长」。两者混在一起，运营会以为关掉开关等于额度作废。 */}
      <div className='border-border/50 mt-3 border-t pt-3'>
        <div className='flex flex-wrap items-end gap-3'>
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
        <p className='text-muted-foreground mt-1 text-[11px]'>
          {t(
            'The daily counter resets at 02:00 Beijing time, the same moment Doubao restores its own quota.'
          )}
        </p>
        <p className='text-muted-foreground mt-1 text-[11px]'>
          {t(
            'Requests outside the duration window, or after the daily quota is used up, stay on the Youzan channel.'
          )}
        </p>
      </div>

      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t(
          'Pricing is unchanged: customers are still billed for the model they requested.'
        )}
      </p>
      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t(
          'Independent of other reroute switches: it applies only to seedance-2.5-kivo.'
        )}
      </p>
      <p className='text-muted-foreground mt-1 text-[11px]'>
        {t(
          'Requests carrying a reference video or audio, more than 10 reference images, or when the target has no available channel, stay on the Youzan channel.'
        )}
      </p>
    </div>
  )
}
