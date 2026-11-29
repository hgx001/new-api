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

import {
  detectCapability,
  detectScriptId,
} from '@/features/canvas/capability'

/**
 * 画布把模型绑到调用脚本，选错脚本的表现是「生图打到 /v1/videos」或
 * 「视频模型打到 /images/generations」。名字正则会撞车（h3-image 同时命中
 * video 侧的 h3 和 image 侧的 image），所以优先看 /v1/models 声明的端点类型。
 */
describe('canvas capability detection', () => {
  test('declared endpoint types win over name patterns', () => {
    // 生产实际声明：视频模型只有 openai-video。
    assert.equal(detectCapability('minimax_h3_omni', ['openai-video']), 'video')
    // 同步图片模型声明 image-generation + openai。
    assert.equal(detectCapability('h3-image', ['image-generation', 'openai']), 'image')
    assert.equal(
      detectCapability('gpt-image-2.6-flare', ['image-generation', 'openai']),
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

  test('sync image models are routed away from the task protocol', () => {
    assert.equal(detectScriptId('image', ['image-generation', 'openai']), 'newapi-image')
    // 任务协议的图片模型（Nano Banana Pro / Seedream）走 /v1/videos。
    assert.equal(detectScriptId('image', ['openai-video']), 'newapi-image-task')
    assert.equal(detectScriptId('image', undefined), 'newapi-image-task')

    assert.equal(detectScriptId('video', ['openai-video']), 'newapi-video')
    assert.equal(detectScriptId('text', ['openai']), 'openai-chat-text')
    assert.equal(detectScriptId('audio', ['openai']), 'openai-chat-audio')
  })
})
