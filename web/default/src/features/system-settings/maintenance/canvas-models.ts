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
 * 画布模型清单的读写。
 *
 * 存储形态是 `{"entries":[{"model":"...","capability":"image"}]}`，数组顺序就是
 * 画布弹窗里的显示顺序（第 1 个排最前）。空 capability 表示让后端按端点/名字自动识别。
 */
export type CanvasModelEntry = {
  model: string
  capability: CanvasCapability | ''
}

const CAPABILITIES = new Set<CanvasCapability>([
  'text',
  'image',
  'video',
  'audio',
])

function toCapability(raw: unknown): CanvasCapability | '' {
  return CAPABILITIES.has(raw as CanvasCapability)
    ? (raw as CanvasCapability)
    : ''
}

export function parseCanvasModelEntries(raw: unknown): CanvasModelEntry[] {
  let payload: unknown = raw
  if (typeof raw === 'string') {
    const text = raw.trim()
    if (!text) return []
    try {
      payload = JSON.parse(text)
    } catch {
      return []
    }
  }
  const entries = (payload as { entries?: unknown } | null)?.entries
  if (!Array.isArray(entries)) return []

  const parsed: CanvasModelEntry[] = []
  const seen = new Set<string>()
  for (const item of entries) {
    if (!item || typeof item !== 'object') continue
    const entry = item as { model?: unknown; capability?: unknown }
    const model = typeof entry.model === 'string' ? entry.model.trim() : ''
    if (!model || seen.has(model)) continue
    seen.add(model)
    parsed.push({ model, capability: toCapability(entry.capability) })
  }
  return parsed
}

export function serializeCanvasModelEntries(
  entries: CanvasModelEntry[]
): string {
  return JSON.stringify({
    entries: entries.map((entry) => ({
      model: entry.model,
      ...(entry.capability ? { capability: entry.capability } : {}),
    })),
  })
}

/** 上移/下移一位，用来直接调整显示顺序。 */
export function moveCanvasModelEntry(
  entries: CanvasModelEntry[],
  from: number,
  to: number
): CanvasModelEntry[] {
  if (from === to) return entries
  if (from < 0 || from >= entries.length) return entries
  if (to < 0 || to >= entries.length) return entries
  const next = [...entries]
  const [moved] = next.splice(from, 1)
  next.splice(to, 0, moved)
  return next
}

export function capabilityLabelKey(capability: CanvasCapability | ''): string {
  switch (capability) {
    case 'image':
      return 'Image model'
    case 'video':
      return 'Video model'
    case 'audio':
      return 'Audio model'
    case 'text':
      return 'Text model'
    default:
      return 'Auto detect'
  }
}
