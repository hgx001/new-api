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
import { CheckCircle2, Loader2 } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useTranslation } from 'react-i18next'

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'

import { formatLocalMoney } from '../../lib'
import type { WechatQrState } from '../../hooks/use-wechat-payment'

interface WechatQrDialogProps {
  open: boolean
  qr: WechatQrState | null
  paid: boolean
  polling: boolean
  onClose: () => void
}

/**
 * WeChat Pay Native checkout: the customer scans the QR code with the WeChat app.
 *
 * Deliberately shows the two-step instruction instead of a bare QR: scanning with
 * another app's scanner (Alipay, camera) does nothing, and PC users hit that often.
 */

interface RenderBodyArgs {
  t: (key: string) => string
  qr: WechatQrState | null
  paid: boolean
  polling: boolean
}

// 拆成独立函数是为了避开「三元嵌套」禁令，同时让三种状态一眼可读。
function renderBody({ t, qr, paid, polling }: RenderBodyArgs) {
  if (paid) {
    return (
      <div className='flex flex-col items-center gap-2 py-8'>
        <CheckCircle2 className='h-12 w-12 text-green-600' />
        <p className='text-sm font-medium'>{t('Payment successful')}</p>
      </div>
    )
  }
  if (!qr) {
    return <Loader2 className='h-6 w-6 animate-spin' />
  }
  return (
    <>
      <div className='rounded-lg bg-white p-3'>
        <QRCodeSVG value={qr.codeUrl} size={220} level='M' />
      </div>
      {qr.amount ? (
        <p className='text-muted-foreground text-sm'>
          {t('Amount to pay')}: {formatLocalMoney(Number(qr.amount))}
        </p>
      ) : null}
      <p className='text-muted-foreground flex items-center gap-2 text-xs'>
        {polling ? (
          <>
            <Loader2 className='h-3 w-3 animate-spin' />
            {t('Waiting for payment confirmation...')}
          </>
        ) : (
          t('Payment not confirmed yet. Please check your order history later.')
        )}
      </p>
    </>
  )
}

export function WechatQrDialog({
  open,
  qr,
  paid,
  polling,
  onClose,
}: WechatQrDialogProps) {
  const { t } = useTranslation()

  return (
    <Dialog open={open} onOpenChange={(next) => (!next ? onClose() : undefined)}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Scan with WeChat to pay')}</DialogTitle>
          <DialogDescription>
            {t('Open WeChat, tap + and choose Scan, then confirm the payment.')}
          </DialogDescription>
        </DialogHeader>

        <div className='flex flex-col items-center gap-4 py-2'>
          {renderBody({ t, qr, paid, polling })}
        </div>

        <DialogFooter>
          <Button variant='outline' onClick={onClose}>
            {paid ? t('Done') : t('Close')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
