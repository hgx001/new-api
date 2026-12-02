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
  /seedance|wan\d|wan3|wanx|sora|veo|kling|vidu|hailuo|hunyuan-?video|magi|omni|h3|video/i
const IMAGE_MODEL_PATTERN =
  /seedream|banana|image|imagen|nano|flux|dall|midjourney|mj\d|mj2|muse|z-image|qwen-image|t2i/i
const AUDIO_MODEL_PATTERN = /tts|speech|voice|audio|music|suno/i

/**
 * 按 /v1/models 声明的端点类型判定能力。
 *
 * 端点只决定**协议**，不决定模态：平台把任务协议的图片模型（Nano Banana Pro、
 * Seedream 4.5/5.0 Flash）也声明成 openai-video —— 它们走的是
 * POST /v1/videos + 轮询，但产物是图片。所以 openai-video 不能直接当成「视频」，
 * 只能当成「非同步」，模态还得看名字。
 *
 * 唯一能直接决定模态的端点是 image-generation（同步图片），它没有歧义。
 */
export function detectCapabilityFromEndpoints(
  endpoints: string[] | undefined
): CanvasCapability | undefined {
  if (!Array.isArray(endpoints) || endpoints.length === 0) return undefined
  const normalized = endpoints.map((item) => String(item).toLowerCase())
  if (normalized.includes('image-generation')) return 'image'
  return undefined
}

/** 端点是否为任务协议（openai-video = POST /v1/videos + 轮询）。 */
export function usesTaskProtocol(endpoints: string[] | undefined): boolean {
  if (!Array.isArray(endpoints) || endpoints.length === 0) return false
  return endpoints.some((item) => String(item).toLowerCase() === 'openai-video')
}

export function detectCapability(
  name: string,
  endpoints?: string[]
): CanvasCapability {
  const declared = detectCapabilityFromEndpoints(endpoints)
  if (declared) return declared
  // 名字正则负责模态。图片先判 —— 带 image 的模型不是视频模型，
  // 而 video 侧的正则（h3、wan）很容易误伤 h3-image 这类名字。
  if (IMAGE_MODEL_PATTERN.test(name)) return 'image'
  if (VIDEO_MODEL_PATTERN.test(name)) return 'video'
  if (AUDIO_MODEL_PATTERN.test(name)) return 'audio'
  // 名字认不出来、但端点走任务协议的，按视频处理（wan-3.0-yz 就是这种：
  // 名字不带 video/wan\d，端点只有 openai-video）。
  if (usesTaskProtocol(endpoints)) return 'video'
  return 'text'
}

/**
 * 画布用哪个调用脚本。
 *
 * 图片有两条互不兼容的协议，选错会 404 或拿到非图片语义的回执：
 *   - 同步图片：/v1/images/generations（模型声明 image-generation，或者根本没有声明任务端点）；
 *   - 任务图片：POST /v1/videos + 轮询（模型声明 openai-video）。
 *
 * 只有「声明了 openai-video」才走任务协议。名字叫 image、但端点只有 openai 的模型
 * （gemini-3.1-flash-image-preview、mu1-muse-image）在本站走的是 /v1/images/generations，
 * 把它们送进 /v1/videos 只会 404。
 */
export function detectScriptId(
  capability: CanvasCapability,
  endpoints?: string[]
): string {
  if (capability === 'video') return 'newapi-video'
  if (capability === 'image') {
    return usesTaskProtocol(endpoints) ? 'newapi-image-task' : 'newapi-image'
  }
  if (capability === 'audio') return 'openai-chat-audio'
  return 'openai-chat-text'
}
