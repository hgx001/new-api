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
*/

export type CanvasCapability = 'text' | 'image' | 'video' | 'audio'

/**
 * 画布的调用脚本按用途区分：视频与图片走 new-api 的任务协议，文本走 chat completions。
 *
 * 名字正则是**兜底**，首选 /v1/models 返回的 supported_endpoint_types ——
 * 名字会撞车：h3-image 同时命中 video 侧的 h3 和 image 侧的 image，
 * 纯正则按顺序判会把它绑到视频脚本，结果拿图片模型去 POST /v1/videos。
 */
const VIDEO_MODEL_PATTERN =
  /seedance|wan\d|wan3|video|magi|omni|kling|vidu|hailuo|h3/i
const IMAGE_MODEL_PATTERN =
  /seedream|banana|image|nano|flux|dall|midjourney|mj/i
const AUDIO_MODEL_PATTERN = /tts|speech|voice|audio|music|suno/i

/**
 * 按 /v1/models 声明的端点类型判定能力。
 *
 * 端点类型是服务端对客契约（见 constant/endpoint_type.go），比名字可靠；
 * 一个模型可能同时声明多个端点（如 h3-image = image-generation + openai），
 * 此时取最具体的那个：视频 → 图片 → 其余交给名字正则/文本。
 */
export function detectCapabilityFromEndpoints(
  endpoints: string[] | undefined
): CanvasCapability | undefined {
  if (!Array.isArray(endpoints) || endpoints.length === 0) return undefined
  const normalized = endpoints.map((item) => String(item).toLowerCase())
  if (normalized.includes('openai-video')) return 'video'
  if (normalized.includes('image-generation')) return 'image'
  return undefined
}

export function detectCapability(
  name: string,
  endpoints?: string[]
): CanvasCapability {
  const declared = detectCapabilityFromEndpoints(endpoints)
  if (declared) return declared
  // 兜底：名字正则。图片先判 —— 带 image 的模型不是视频模型，
  // 而 video 侧的正则（h3、wan）很容易误伤 h3-image 这类名字。
  if (IMAGE_MODEL_PATTERN.test(name)) return 'image'
  if (VIDEO_MODEL_PATTERN.test(name)) return 'video'
  if (AUDIO_MODEL_PATTERN.test(name)) return 'audio'
  return 'text'
}

/**
 * 画布用哪个调用脚本。
 *
 * 图片有两条互不兼容的协议，选错会 404 或拿到非图片语义的回执：
 *   - 同步图片：/v1/images/generations，模型声明 image-generation
 *     （h3-image、gpt-image-*）；
 *   - 任务图片：POST /v1/videos + 轮询，模型声明 openai-video
 *     （Nano Banana Pro、Seedream 4.5、Seedream 5.0 Flash）。
 */
export function detectScriptId(
  capability: CanvasCapability,
  endpoints?: string[]
): string {
  if (capability === 'video') return 'newapi-video'
  if (capability === 'image') {
    const declared = Array.isArray(endpoints)
      ? endpoints.map((item) => String(item).toLowerCase())
      : []
    return declared.includes('image-generation')
      ? 'newapi-image'
      : 'newapi-image-task'
  }
  if (capability === 'audio') return 'openai-chat-audio'
  return 'openai-chat-text'
}
