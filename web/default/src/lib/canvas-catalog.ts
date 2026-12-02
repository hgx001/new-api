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
import type { CanvasCapability } from '@/features/canvas/capability'

/**
 * 后台在「画布模型」里挑出来的模型清单，顺序即展示顺序。
 *
 * `/api/status` 返回的就是这一份（已按模型广场在售过滤），画布只认它：
 * 模型广场里没有的模型不出现在清单里，也就不能选。
 *
 * 清单里不带给模型所在分组：分组是「按用户」的信息（令牌只能用自己账号的分组），
 * 公开的 status 不该带管理员的全量分组表。分组由画布自己用 `/api/pricing`
 * 取到当前用户可用的那几条，见 `resolveCatalogGroups`。
 */
export type CanvasCatalogModel = {
  model: string
  capability: CanvasCapability
}

const CAPABILITIES = new Set<CanvasCapability>([
  'text',
  'image',
  'video',
  'audio',
])

function toCapability(raw: unknown): CanvasCapability {
  return CAPABILITIES.has(raw as CanvasCapability)
    ? (raw as CanvasCapability)
    : 'text'
}

/** 解析 status 里的 CanvasModels；格式不对就当作没配置。 */
export function parseCanvasCatalog(raw: unknown): CanvasCatalogModel[] {
  if (!Array.isArray(raw)) return []
  const catalog: CanvasCatalogModel[] = []
  const seen = new Set<string>()
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const entry = item as { model?: unknown; capability?: unknown }
    const model = typeof entry.model === 'string' ? entry.model.trim() : ''
    if (!model || seen.has(model)) continue
    seen.add(model)
    catalog.push({ model, capability: toCapability(entry.capability) })
  }
  return catalog
}

export function canvasCatalogIndex(
  catalog: CanvasCatalogModel[]
): Map<string, number> {
  return new Map(catalog.map((entry, index) => [entry.model, index]))
}

export function canvasCatalogCapability(
  catalog: CanvasCatalogModel[]
): Map<string, CanvasCapability> {
  return new Map(catalog.map((entry) => [entry.model, entry.capability]))
}

/**
 * 按后台清单过滤并排序一个分组里的模型。
 *
 * 清单管的是「它提到的创作类型」：
 *   - 清单里出现过的能力（比如图片），只留清单里的模型，顺序照清单；
 *   - 清单没提到的能力（比如文本、视频），保持全量，免得管理员只想管图片时
 *     把画布的 Agent 模式一起弄空。
 *
 * 清单里的模型排在前面，其余模型保持服务端顺序跟在后面。
 */
export function applyCanvasCatalog<
  T extends { name: string; capability: CanvasCapability },
>(catalog: CanvasCatalogModel[], models: T[]): T[] {
  if (catalog.length === 0) return models
  const order = canvasCatalogIndex(catalog)
  const covered = new Set(catalog.map((entry) => entry.capability))
  const kept = models.filter((model) => {
    if (!covered.has(model.capability)) return true
    return order.has(model.name)
  })
  if (!kept.some((model) => order.has(model.name))) return kept
  return [...kept].sort((left, right) => {
    const leftIndex = order.get(left.name)
    const rightIndex = order.get(right.name)
    if (leftIndex === undefined && rightIndex === undefined) return 0
    if (leftIndex === undefined) return 1
    if (rightIndex === undefined) return -1
    return leftIndex - rightIndex
  })
}

export type CanvasPricingModel = {
  model_name: string
  enable_groups: string[]
}

/**
 * 清单里的模型落在哪些分组 —— 只保留当前用户能用的那些。
 *
 * 画布只能用用户自己的令牌调模型，而令牌只代表它所在的分组；分组没覆盖到，
 * 那个分组的模型就调不通。`/api/pricing` 已经把 `enable_groups` 过滤成用户可用分组，
 * 这里只需要再用 `usable_group` 兜一次底（`all` 例外：它表示所有分组，对具体用户
 * 就是他自己的分组）。
 */
export function resolveCatalogGroups(params: {
  catalog: CanvasCatalogModel[]
  pricing: CanvasPricingModel[]
  usableGroups: Record<string, unknown>
  ownGroup: string
}): string[] {
  const { catalog, pricing, usableGroups, ownGroup } = params
  if (catalog.length === 0) return []
  const groupsByModel = new Map(
    pricing.map((item) => [item.model_name, item.enable_groups ?? []])
  )
  const own = ownGroup.trim()
  const resolved: string[] = []
  const seen = new Set<string>()
  for (const entry of catalog) {
    for (const group of groupsByModel.get(entry.model) ?? []) {
      const name = group.trim()
      if (!name) continue
      const usable =
        name === 'all' ? Boolean(own) : Object.hasOwn(usableGroups, name)
      if (!usable) continue
      const target = name === 'all' ? own : name
      if (!target || seen.has(target)) continue
      seen.add(target)
      resolved.push(target)
    }
  }
  return resolved
}

/** 这些分组里，当前用户一条令牌都没有的那几个。 */
export function missingCanvasGroups(
  groups: string[],
  ownedGroups: string[]
): string[] {
  const owned = new Set(ownedGroups.map((group) => group.trim()))
  return groups.filter((group) => group && !owned.has(group))
}
