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
import { Activity, BarChart3, WalletCards } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Skeleton } from '@/components/ui/skeleton'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { UserWalletData } from '../types'

interface WalletStatsCardProps {
  user: UserWalletData | null
  loading?: boolean
}

interface StatTileProps {
  label: string
  value: string
  hint: string
  icon: typeof WalletCards
}

function StatTile(props: StatTileProps) {
  const Icon = props.icon
  return (
    <div className='border-border/60 bg-background/40 rounded-xl border p-3.5 backdrop-blur-sm sm:p-4'>
      <div className='flex items-center gap-2'>
        <span className='bg-primary/10 text-primary flex size-6 shrink-0 items-center justify-center rounded-md'>
          <Icon aria-hidden className='size-3.5' />
        </span>
        <span className='text-muted-foreground truncate text-[11px] font-medium tracking-wider uppercase'>
          {props.label}
        </span>
      </div>
      <div className='text-foreground mt-2 font-mono text-lg font-bold tracking-tight tabular-nums sm:text-xl'>
        {props.value}
      </div>
      <div className='text-muted-foreground/70 mt-1 truncate text-xs'>
        {props.hint}
      </div>
    </div>
  )
}

/**
 * 钱包顶部概览。
 *
 * 余额是这一页的主角，所以做成一块带渐变光晕的主视觉：左侧是大号等宽余额，
 * 右侧是两个次级指标卡。移动端竖排，桌面端左右分栏。
 */
export function WalletStatsCard(props: WalletStatsCardProps) {
  const { t } = useTranslation()
  if (props.loading) {
    return (
      <div className='border-border/60 bg-card relative overflow-hidden rounded-2xl border'>
        <div className='bg-primary/10 pointer-events-none absolute -top-24 -right-16 size-64 rounded-full blur-3xl' />
        <div className='relative grid gap-6 p-5 sm:p-7 lg:grid-cols-[1.1fr_0.9fr] lg:items-end'>
          <div>
            <Skeleton className='h-3.5 w-28' />
            <Skeleton className='mt-4 h-12 w-56' />
            <Skeleton className='mt-3 h-4 w-24' />
          </div>
          <div className='grid grid-cols-2 gap-3 sm:gap-4'>
            {['usage', 'requests'].map((slot) => (
              <div
                key={slot}
                className='border-border/60 bg-background/40 rounded-xl border p-3.5 sm:p-4'
              >
                <Skeleton className='h-3 w-20' />
                <Skeleton className='mt-3 h-6 w-24' />
                <Skeleton className='mt-2 h-3 w-16' />
              </div>
            ))}
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className='border-border/60 bg-card relative overflow-hidden rounded-2xl border shadow-sm'>
      {/* 环境光：左上主色渐晕 + 右上暖色渐晕，只做氛围，不承载信息 */}
      <div
        aria-hidden
        className='from-primary/12 pointer-events-none absolute inset-0 bg-linear-to-br to-transparent'
      />
      <div
        aria-hidden
        className='bg-primary/10 pointer-events-none absolute -top-28 -right-20 size-72 rounded-full blur-3xl'
      />
      <div
        aria-hidden
        className='bg-info/8 pointer-events-none absolute -bottom-32 left-1/3 size-72 rounded-full blur-3xl'
      />
      <div className='relative grid gap-6 p-5 sm:p-7 lg:grid-cols-[1.1fr_0.9fr] lg:items-end lg:gap-10'>
        <div className='min-w-0'>
          <div className='text-muted-foreground flex items-center gap-2 text-xs font-medium tracking-wider uppercase'>
            <span className='bg-primary/10 text-primary flex size-6 items-center justify-center rounded-md'>
              <WalletCards aria-hidden className='size-3.5' />
            </span>
            {t('Current Balance')}
          </div>
          <div
            className={cn(
              'text-foreground mt-3 font-mono text-4xl font-bold tracking-tight break-all tabular-nums sm:text-5xl'
            )}
          >
            {formatQuota(props.user?.quota ?? 0)}
          </div>
          <p className='text-muted-foreground mt-2 text-sm'>
            {t('Remaining quota')}
          </p>
        </div>
        <div className='grid grid-cols-2 gap-3 sm:gap-4'>
          <StatTile
            label={t('Total Usage')}
            value={formatQuota(props.user?.used_quota ?? 0)}
            hint={t('Total consumed quota')}
            icon={BarChart3}
          />
          <StatTile
            label={t('API Requests')}
            value={(props.user?.request_count ?? 0).toLocaleString()}
            hint={t('Total requests made')}
            icon={Activity}
          />
        </div>
      </div>
    </div>
  )
}
