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
import { ArrowUpRight, PackageX } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { SiWechat } from 'react-icons/si'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

interface PurchasePausedDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 打开管理员微信弹窗 —— 客户被拦下之后唯一的出路 */
  onContact: () => void
}

/**
 * 「暂无此型号服务器可以使用」的提示。
 *
 * 停售期间客户仍能挑配置、看价格，只有点「支付」时才会看到这一屏。
 * 之所以不在选配置那一步就拦住：客户要先知道「我要买的那台多少钱」，
 * 才好去跟管理员确认库存；把整页锁死反而问不清需求。
 *
 * 语气按「暂时没货」而不是「你不许买」—— 配一个联系管理员的出口，
 * 客户不会因为一句冷冰冰的报错就流失。
 */
export function PurchasePausedDialog({
  open,
  onOpenChange,
  onContact,
}: PurchasePausedDialogProps) {
  const { t } = useTranslation()

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='gap-0 overflow-hidden p-0 sm:max-w-md'>
        <DialogHeader className='space-y-1.5 border-b px-6 py-5 text-left'>
          <div className='flex items-start gap-3.5'>
            <span className='flex size-11 shrink-0 items-center justify-center rounded-full bg-[#fbe9c4] text-[#a86a12]'>
              <PackageX className='size-5' aria-hidden='true' />
            </span>
            <div className='min-w-0 flex-1'>
              <DialogTitle className='text-lg font-semibold'>
                {t('This server model is not available right now')}
              </DialogTitle>
              <DialogDescription className='mt-1'>
                {t('No server model can be ordered at the moment')}
              </DialogDescription>
            </div>
          </div>
        </DialogHeader>

        <div className='space-y-3.5 px-6 py-5'>
          <p className='text-muted-foreground text-sm leading-relaxed'>
            {t(
              'Machines are prepared by hand, so sales are paused until the next batch is ready. Please contact the admin to confirm when the model you want can be delivered.'
            )}
          </p>
          <p className='rounded-xl border border-[#f0d9a8] bg-[#fffaf0] px-3.5 py-3 text-xs leading-relaxed text-[#8a6a3a]'>
            {t(
              'Nothing has been charged. Your configuration is kept, and you can place the order once sales resume.'
            )}
          </p>
        </div>

        <DialogFooter className='bg-muted/30 gap-2 border-t px-6 py-4'>
          <Button variant='outline' onClick={() => onOpenChange(false)}>
            {t('Got it')}
          </Button>
          <Button
            className='bg-[#a86a12] text-white hover:bg-[#8d580b]'
            onClick={() => {
              onOpenChange(false)
              onContact()
            }}
          >
            <SiWechat className='mr-1.5 size-4' aria-hidden='true' />
            {t('Contact admin')}
            <ArrowUpRight className='ml-1 size-3.5' aria-hidden='true' />
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
