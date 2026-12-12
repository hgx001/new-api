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
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { HuifuCashierPage } from '@/features/wallet/components/huifu-cashier-page'

const huifuCashierSearchSchema = z.object({
  trade_no: z.string().min(1),
  pre_order_id: z.string().min(1),
})

export const Route = createFileRoute('/pay/huifu')({
  component: RouteComponent,
  validateSearch: huifuCashierSearchSchema,
})

function RouteComponent() {
  const { trade_no, pre_order_id } = Route.useSearch()
  return (
    <HuifuCashierPage
      tradeNo={trade_no}
      preOrderId={pre_order_id}
      backUrl='/wallet'
    />
  )
}
