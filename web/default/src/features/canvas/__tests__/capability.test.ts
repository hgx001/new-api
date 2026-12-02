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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { detectCapability, detectScriptId } from '@/features/canvas/capability'

/**
 * 画布把模型绑到调用脚本，选错脚本的表现是「生图打到 /v1/videos」或
 * 「同步图片模型打到任务接口」。
 *
 * 两条已经踩过的坑（2026-11-29 生产实测）：
 *   1. 纯名字正则会撞车：h3-image 命中 video 侧的 h3 → 被绑到视频脚本。
 *   2. 纯端点判定会撞车：Nano Banana Pro / Seedream 4.5 声明的是
 *      openai-video（它们走任务协议），但产物是图片 → 被判成视频模型。
 *
 * 所以规则是：端点只决定协议，模态看名字（image-generation 端点例外，
 * 它本身就等价于同步图片，没有歧义）。
 */
describe('canvas capability detection', () => {
  test('image-generation endpoint always means sync image', () => {
    assert.equal(
      detectCapability('h3-image', ['image-generation', 'openai']),
      'image'
    )
    assert.equal(
      detectCapability('gpt-image-2.6-flare', ['image-generation', 'openai']),
      'image'
    )
    // 即使名字像视频也要听端点的。
    assert.equal(
      detectCapability('h3-omni-image', ['image-generation']),
      'image'
    )
  })

  test('task-protocol image models stay images, not videos', () => {
    // 生产实际声明：这两个只有 openai-video，但产物是图片。
    assert.equal(detectCapability('Nano Banana Pro', ['openai-video']), 'image')
    assert.equal(detectCapability('Seedream 4.5', ['openai-video']), 'image')
    assert.equal(
      detectCapability('Seedream 5.0 Flash', ['openai-video']),
      'image'
    )
  })

  test('name fallback does not turn h3-image into a video model', () => {
    assert.equal(detectCapability('h3-image'), 'image')
    assert.equal(detectCapability('minimax_h3_omni'), 'video')
    assert.equal(detectCapability('seedance-2-5'), 'video')
    assert.equal(detectCapability('speech-2.8-hd'), 'audio')
    assert.equal(detectCapability('gpt-6-luna'), 'text')
  })

  test('unknown names fall back to the declared task protocol', () => {
    // wan-3.0-yz 名字不带 video 也不带 wan\d，只能靠端点认出是视频任务。
    assert.equal(detectCapability('wan-3.0-yz', ['openai-video']), 'video')
    assert.equal(detectCapability('wan-3.0-yz'), 'text')
    assert.equal(detectCapability('some-chat-model', ['openai']), 'text')
  })

  test('image capability picks the matching protocol script', () => {
    // 同步图片 → /v1/images/generations
    assert.equal(
      detectScriptId('image', ['image-generation', 'openai']),
      'newapi-image'
    )
    // 任务图片 → POST /v1/videos + 轮询
    assert.equal(detectScriptId('image', ['openai-video']), 'newapi-image-task')
    // 名字像图片、端点只有 openai 的模型（gemini-3.1-flash-image-preview）走同步图片，
    // 送进 /v1/videos 只会 404；端点完全未知时也按同步图片处理。
    assert.equal(detectScriptId('image', ['openai']), 'newapi-image')
    assert.equal(detectScriptId('image', undefined), 'newapi-image')

    assert.equal(detectScriptId('video', ['openai-video']), 'newapi-video')
    assert.equal(detectScriptId('text', ['openai']), 'openai-chat-text')
    assert.equal(detectScriptId('audio', ['openai']), 'openai-chat-audio')
  })
})
