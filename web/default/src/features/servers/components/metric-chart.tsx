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

import { cn } from '@/lib/utils'

import type { ServerMetricPoint } from '../types'

interface MetricChartProps {
  title: string
  points: ServerMetricPoint[]
  /** 数值上限，曲线按此归一化 */
  max?: number
  /** 单位，例如 % 或 Mbps */
  unit?: string
  /** 折线颜色 */
  color?: string
}

/**
 * 监控指标曲线（自绘 SVG，不用 recharts）。
 *
 * 为什么不用图表库：
 *   1. recharts 的 ResponsiveContainer 依赖 DOM 测量，SSR 渲染不出曲线，
 *      我们的组件测试是 node:test + renderToStaticMarkup，自绘 SVG 才能被断言；
 *   2. 面板里只有一条折线 + 一个面积填充，recharts 的体积与配置成本不划算；
 *   3. 用采样时间定位，采集中断时不连接曲线。
 */
export function MetricChart({
  title,
  points,
  max = 100,
  unit = '%',
  color = '#3a8f7a',
}: MetricChartProps) {
  const { t } = useTranslation()

  const width = 320
  const height = 96
  const padding = 6

  const values = points.map((point) => point.value)
  const peak = values.length ? Math.round(Math.max(...values) * 10) / 10 : 0
  const average = values.length
    ? Math.round(values.reduce((sum, value) => sum + value, 0) / values.length)
    : 0

  const isFlat = points.length === 0
  const step =
    points.length > 1 ? (width - padding * 2) / (points.length - 1) : 0
  const scale = (value: number) => {
    const ratio = max > 0 ? Math.min(1, value / max) : 0
    return height - padding - ratio * (height - padding * 2)
  }

  const firstTimestamp = points[0]?.timestamp
  const lastTimestamp = points.at(-1)?.timestamp
  const line = points
    .map((point, index) => {
      let x = padding + index * step
      if (
        firstTimestamp != null &&
        lastTimestamp != null &&
        point.timestamp != null &&
        lastTimestamp > firstTimestamp
      ) {
        x =
          padding +
          ((point.timestamp - firstTimestamp) /
            (lastTimestamp - firstTimestamp)) *
            (width - padding * 2)
      }
      const y = scale(point.value)
      const previous = points[index - 1]?.timestamp
      const disconnected =
        previous != null &&
        point.timestamp != null &&
        point.timestamp - previous > 120
      return `${index === 0 || disconnected ? 'M' : 'L'}${x.toFixed(1)} ${y.toFixed(1)}`
    })
    .join(' ')
  const timeLabel = (point: ServerMetricPoint | undefined) => {
    if (!point?.timestamp) return point?.label ?? ''
    return new Date(point.timestamp * 1000).toLocaleTimeString(undefined, {
      hour: '2-digit',
      minute: '2-digit',
    })
  }
  return (
    <div className='border-border/70 rounded-xl border p-4'>
      <div className='flex items-baseline justify-between gap-3'>
        <span className='text-muted-foreground text-xs font-medium'>
          {title}
        </span>
        <span className='text-foreground text-[11px] font-semibold'>
          {isFlat
            ? t('No data')
            : t('Peak {{value}}{{unit}} · Avg {{avg}}{{unit}}', {
                value: peak,
                unit,
                avg: average,
              })}
        </span>
      </div>

      <svg
        viewBox={`0 0 ${width} ${height}`}
        className='mt-3 h-24 w-full'
        role='img'
        aria-label={title}
        preserveAspectRatio='none'
      >
        {!isFlat && (
          <g>
            <path
              d={line}
              fill='none'
              stroke={color}
              strokeWidth='2'
              strokeLinecap='round'
              strokeLinejoin='round'
              vectorEffect='non-scaling-stroke'
            />
            {points.length === 1 && (
              <circle
                cx={padding}
                cy={scale(points[0].value)}
                r='2'
                fill={color}
              />
            )}
          </g>
        )}
        {isFlat && (
          <line
            x1={padding}
            y1={height - padding}
            x2={width - padding}
            y2={height - padding}
            stroke='currentColor'
            className='text-border'
            strokeWidth='1'
          />
        )}
      </svg>

      <div className='text-muted-foreground mt-1 flex justify-between text-[10px]'>
        <span>{timeLabel(points.at(0))}</span>
        <span>{timeLabel(points.at(-1))}</span>
      </div>
    </div>
  )
}

/** 指标条：一条水平进度条 + 数值 */
const TONE_CLASS = {
  default: 'bg-[#3a8f7a]',
  warning: 'bg-amber-500',
  danger: 'bg-red-500',
} as const

export function MetricBar({
  label,
  value,
  max = 100,
  unit = '%',
  tone,
}: {
  label: string
  value: number | null
  max?: number
  unit?: string
  tone?: 'default' | 'warning' | 'danger'
}) {
  const ratio =
    max > 0 && value != null ? Math.min(100, (value / max) * 100) : 0
  // 用查表而不是嵌套三元：三种色调的映射一眼能看完，
  // 嵌套三元在这个文件里已经触发过 lint 规则
  const toneClass = cn(
    'h-1.5 rounded-full transition-all',
    TONE_CLASS[tone ?? 'default']
  )
  return (
    <div>
      <div className='flex items-baseline justify-between gap-2'>
        <span className='text-muted-foreground text-xs'>{label}</span>
        <span className='text-foreground text-xs font-medium'>
          {value == null ? '—' : `${value.toFixed(1)}${unit}`}
        </span>
      </div>
      <div className='bg-muted mt-1.5 h-1.5 overflow-hidden rounded-full'>
        <div className={toneClass} style={{ width: `${ratio.toFixed(1)}%` }} />
      </div>
    </div>
  )
}
