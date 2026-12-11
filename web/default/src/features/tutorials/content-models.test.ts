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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import { getDocIndex, getTutorials } from './content'

const platformUrl = 'https://api.example.com'
const sections = getTutorials(platformUrl)
const sectionsJson = JSON.stringify(sections)

/** 收集 sections 里全部锚点 id（含 level 3 标题）。 */
function collectAnchorIds(): Set<string> {
  const ids = new Set<string>()
  for (const section of sections) {
    ids.add(section.id)
    for (const node of section.content ?? []) {
      if (node.type === 'heading') ids.add(node.id)
    }
  }
  return ids
}

/**
 * 取出某个 level 3 小节的正文（该 heading 起，到下一个 heading 之前）。
 * 用于「只针对某一个模型」的断言 —— 在整份 sectionsJson 上做 includes 会被
 * 别的模型同名价格串扰（例如别名与 prime 同价）。
 */
function getModelSectionText(anchorId: string): string {
  for (const section of sections) {
    const nodes = section.content ?? []
    const start = nodes.findIndex(
      (node) => node.type === 'heading' && node.id === anchorId
    )
    if (start === -1) continue
    const rest = nodes.slice(start + 1)
    const end = rest.findIndex((node) => node.type === 'heading')
    const body = end === -1 ? rest : rest.slice(0, end)
    return JSON.stringify([nodes[start], ...body])
  }
  throw new Error(`missing model section ${anchorId}`)
}

describe('tutorials model guide content', () => {
  test('exposes the downstream model guide sections', () => {
    const ids = new Set(sections.map((section) => section.id))
    for (const expected of [
      'models-overview',
      'text-api',
      'image-api',
      'video-api',
      'video-model-params',
      'video-media-rules',
      'billing-refund',
      'quota-query',
      'api-errors',
      'integration-faq',
    ]) {
      assert.equal(ids.has(expected), true, `missing section ${expected}`)
    }
  })

  test('documents every model currently sold with its price', () => {
    for (const expected of [
      'MiniMax-M3',
      'gpt-6-luna',
      'gpt-6-sol',
      'gpt-6.1-sol',
      'gpt-image-2.5-官方',
      'wan3.0-video',
      'wan3.0-video-prime',
      'wan3.0-video-官网',
      'wan3.0-720p-特惠',
      'minimax_h3_omni',
      'seedance-2.0',
      'seedance-2-0-fast',
      'seedance-2-5',
      'MiniMax-M3.1-Flash',
      '¥0.15 / 张',
      '¥0.23/秒',
      '¥0.06/s',
      '¥1.00 / 次',
      '¥3.50 / 次',
    ]) {
      assert.equal(sectionsJson.includes(expected), true, `missing ${expected}`)
    }
  })

  // 价格守卫：上面的用例只检查「某个价格字符串存在」，不检查「价格对不对」，
  // 所以 2026-10-13 之前 wan3.0-smart 与 wan3.0-video-官网 的错价（分别写成
  // ¥0.32/¥0.40 与 ¥0.53/¥0.85）一直没被拦住，官网 1080P 比实际低 27%。
  // 这里把每个分辨率档的实际单价钉死，依据：
  //   - youzanwan3/constants.go videoResolutionSizeRatio{480P:1.0,720P:1.0,1080P:1.0}
  //     基准 ¥0.23/秒（上游 0.18 + ¥0.05）→ 0.23 / 0.23 / 0.23
  //   - youzanwan3/constants.go primeResolutionSizeRatio{720P:1.0,1080P:1.2}
  //     每档加价 ¥0.10 → 0.25 / 0.30（2026-10-29 第二轮：720P 由 ¥0.20 上调）
  //   - seedance2.5-特惠 独立定价（720P ¥0.20 / 1080P ¥0.30，不跟 prime 联动），
  //     且**文案里不许出现 prime / wan3**（见「对外文案不暴露真实货源」用例）
  //   - wan3/constants.go resolutionSizeRatio{480P:1.0,720P:2.0,1080P:4.0}
  //     基准 ¥0.27/秒 → 0.27 / 0.54 / 1.08
  //   - seeta/constants.go omniResolutionRatios{480p:1.0,768p:2.0,1080p:3.0}
  //     基准 ¥0.02/秒 → 0.02 / 0.04 / 0.06（2026-11-08 调价：480P/768P 下调、
  //     1080P 保持 ¥0.06 不变，所以倍率从 1.667/2.0 抬到 2.0/3.0）
  // 调价时必须同步改这里，否则测试会红。
  test('prices match the resolution tiers the adaptors actually charge', () => {
    const expected = [
      // 索引区与详情区都要写对，且两处必须一致
      '480P / 720P / 1080P 同价 ¥0.23/秒', // wan3.0-video 索引
      '按秒 ¥0.23（480P / 720P / 1080P 三档同价）', // wan3.0-video 详情
      '720P ¥0.25/s、1080P ¥0.30/s', // wan3.0-video-prime 索引
      '按秒 ¥0.25（720P）/ ¥0.30（1080P）', // wan3.0-video-prime 详情（别名同价，见下方专属用例）
      '480P ¥0.20/s、720P ¥0.45/s、1080P ¥0.80/s', // wan3.0-video-官网 索引
      '¥0.20 / ¥0.45 / ¥0.80（480P / 720P / 1080P）', // wan3.0-video-官网 详情
      '720P ¥0.20/s', // wan3.0-720p-特惠 索引（单一价位）
      '按秒 ¥0.20，单一价位，不乘分辨率倍率', // wan3.0-720p-特惠 详情
      '480P ¥0.02/s、768P ¥0.04/s、1080P ¥0.06/s', // minimax_h3_omni 索引
      '按秒 480p ¥0.02、768p ¥0.04、1080p ¥0.06', // minimax_h3_omni 详情
    ]
    for (const price of expected) {
      assert.equal(
        sectionsJson.includes(price),
        true,
        `missing or stale price line: ${price}`
      )
    }

    // 已下线的旧价格必须不再出现，避免同时展示两套价。
    for (const stale of [
      '¥0.32 / ¥0.40',
      '¥0.53 / ¥0.85',
      '¥0.85/s',
      '¥0.28 / ¥0.28 / ¥0.30',
      // 2026-11-08 调价前 Omni 的价目（480P ¥0.03 / 768P ¥0.05）。留着会让
      // 客户按旧价预算，而结算已按新价扣 —— 属于对客可见的错价。
      '480P ¥0.03/s、768P ¥0.05/s、1080P ¥0.06/s',
      '按秒 480p ¥0.03、768p ¥0.05、1080p ¥0.06',
    ]) {
      assert.equal(
        sectionsJson.includes(stale),
        false,
        `stale price still documented: ${stale}`
      )
    }

    // 2026-10-26：wan-3.0 / wan-3.0-特惠 两个模型已下架
    // （渠道删除 + 卡片/定价清理），文档里不得再出现这两个名字。
    // ⚠️ seedance2.5-特惠 曾同在本次下架清单里，但 2026-10-29 它作为
    // wan3.0-video-prime 的对外别名重新上架（改路由到有赞 prime + 按秒计价），
    // 故从本守卫移除、重新计入下面的「广场在售模型」清单。
    //
    // ⚠️ 2026-11-18：「wan-3.0」这个名字先是归有赞的新独立模型，
    // 同日又改名为「wan-3.0-yz」（对外公开名带渠道后缀）。
    // （上游新上架，与 wan3.0-video 是并列模型）。所以现在不能再用
    // 「wan-3.0」做「已下架」判定 —— 必须用带中文/英文后缀的精确串，
    // 且 MegaAI 时代的整行格式是「wan-3.0｜视频（按次）…」。
    // 「wan-3.0-特惠」是漫屋 Picsart 的按次档，仍然在售，不能误伤。
    for (const gone of ['wan-3.0-特惠', 'model-wan-3-0']) {
      assert.equal(
        sectionsJson.includes(gone),
        false,
        `still documented: ${gone}`
      )
    }

    const omniSection = getModelSectionText('model-minimax-h3-omni')
    assert.equal(
      omniSection.includes('1080p ¥0.06'),
      true,
      'minimax_h3_omni must document the 1080p tier price'
    )
    // 2026-11-08：Omni 的卖点之一是出片快，768P 的交付窗口要写在详情里
    // （索引行同时带一句），否则「快」只存在于销售口中。
    assert.equal(
      omniSection.includes('3 分钟内'),
      true,
      'minimax_h3_omni must document the 768p delivery window'
    )
  })

  // 回归守卫：seedance2.5-特惠 对外是**独立商品**，文案里不得出现真实货源。
  // 2026-10-29 首次上架时曾把它写成「wan3.0-video-prime 的对外别名，同一模型」，
  // 等于把上游直接告诉客户 —— 前面日志脱敏（删 upstream_model_name、抹错误文案、
  // 成片走本站代理）全部白做，客户拿文案一对就知道该盯哪个模型。
  // 价格仍必须与 prime 一致（同货不同名不能不同价），由本用例单独钉死。
  test('seedance2.5-特惠 的对外文案不暴露真实货源', () => {
    const section = getModelSectionText('model-seedance25-tehui')
    const indexEntry =
      sectionsJson.match(/"seedance2\.5-特惠｜[^"]*"/)?.[0] ?? ''
    assert.notEqual(indexEntry, '', '模型总览里缺少 seedance2.5-特惠 一行')

    for (const [label, text] of [
      ['模型总览', indexEntry],
      ['教程小节', section],
    ] as const) {
      for (const leaked of [
        'wan3',
        'wan-3',
        'prime',
        '有赞',
        'youzan',
        'aliyun',
        '万相',
      ]) {
        assert.equal(
          text.toLowerCase().includes(leaked),
          false,
          `${label} 暴露了真实上游关键词「${leaked}」：${text}`
        )
      }
    }

    // 价格：按秒分档，**独立定价**（2026-10-29 老板明确：不跟 prime 联动）。
    // 720P ¥0.20 / 1080P ¥0.30，与 prime 现在的 ¥0.25 / ¥0.30 只差 720P 一档。
    assert.equal(section.includes('按秒 ¥0.20（720P）/ ¥0.30（1080P）'), true)
    assert.equal(indexEntry.includes('720P ¥0.20/s、1080P ¥0.30/s'), true)

    // 参考视频加价（2026-10-29 老板要求，口径同 wan3.0-video-官网）：
    // 生成秒数 + 参考视频总秒数 × 所选分辨率单价。文案必须写清「加秒」而不是
    // 「加一个固定倍率」，否则客户按 2 秒算钱、实际扣 5 秒，会认为被多收。
    assert.equal(
      section.includes(
        '参考视频计费：带 reference_video 时按「生成秒数 + 参考视频总秒数（四舍五入）」'
      ),
      true,
      'seedance2.5-特惠 缺参考视频加秒计费说明'
    )
  })

  // 回归守卫：seedance2.5-特惠 的参考视频时长约束（2026-10-31 老板定）。
  //
  // 上游网关会拒超限素材（错误码 MEDIA_DURATION_INVALID，原文
  //「参考素材时长过长：当前为 31.609 秒，最长允许 15 秒」）。本地已改成
  // validate 阶段直接 400（不建单不扣费），所以文档必须写明这三个上限，
  // 否则客户按「时长 2–30 秒」理解、带个 30 秒参考视频就撞墙。
  //
  // 口径（relay/channel/task/youzanwan3/constants.go）：
  //	· 单条参考视频 ≤15 秒
  //	· 多条合计 ≤15 秒
  //	· 有参考视频时生成时长 ≤15 秒
  test('documents tehui reference-video duration limits', () => {
    const section = getModelSectionText('model-seedance25-tehui')
    assert.equal(
      section.includes('单条 ≤15 秒、多条合计 ≤15 秒'),
      true,
      'seedance2.5-特惠 缺参考视频时长上限说明'
    )
    assert.equal(
      section.includes('有参考视频时生成时长也须 ≤15 秒'),
      true,
      'seedance2.5-特惠 缺「带参考视频时生成时长上限」说明'
    )
    assert.equal(
      section.includes('超限直接拒绝（不建单不扣费）'),
      true,
      'seedance2.5-特惠 必须写明超限不建单不扣费'
    )
  })

  // 回归守卫：wan3.0-720p-特惠 的成片要经过一道**内部**加工（云端 2 倍提升），
  // 但对外只能让客户知道「这个模型出 720P、¥0.20/秒」。
  // 2026-10-29 老板明确要求：卡片与文档描述里**不写超分相关的字样** ——
  // 一旦露出「超分 / 增强 / 腾讯云 / MPS」，等于把内部实现和真实货源写在脸上，
  // 客户会自己反推成本结构，也会拿「这是超分不是原生 720P」来质疑定价。
  test('wan3.0-720p-特惠 的对外文案不暴露内部实现', () => {
    const section = getModelSectionText('model-wan30-720p-tehui')
    const indexEntry =
      sectionsJson.match(/"wan3\.0-720p-特惠｜[^"]*"/)?.[0] ?? ''
    assert.notEqual(indexEntry, '', '模型总览里缺少 wan3.0-720p-特惠 一行')

    for (const [label, text] of [
      ['模型总览', indexEntry],
      ['教程小节', section],
    ] as const) {
      for (const leaked of [
        '超分',
        '增强',
        '超清',
        '放大',
        '转码',
        '腾讯',
        'tencent',
        'mps',
        'cos',
        '阿里',
        '有赞',
        'dashscope',
      ]) {
        assert.equal(
          text.toLowerCase().includes(leaked),
          false,
          `${label} 暴露了内部实现关键词「${leaked}」：${text}`
        )
      }
    }

    // 对外只需说清：720P + 按秒 ¥0.20 + 时长范围。
    // ⚠️ 2026-10-30 由 ¥0.25/秒下调到 ¥0.20/秒，改价时这行要一起改。
    assert.equal(indexEntry.includes('720P ¥0.20/s'), true)
    assert.equal(section.includes('输出分辨率：固定 720P'), true)
    assert.equal(
      section.includes('计费：按秒 ¥0.20，单一价位，不乘分辨率倍率'),
      true
    )
    assert.equal(section.includes('seconds：2–30，默认 5'), true)
  })

  test('documents the quota query endpoint, fields, limits, and HTTP semantics', () => {
    const quotaSection = sections.find(
      (section) => section.id === 'quota-query'
    )
    assert.ok(quotaSection, 'missing quota-query section')
    for (const expected of [
      'GET /v1/dashboard/billing/quota',
      'Authorization: Bearer <API_KEY>',
      'effective_remain',
      'remain_token',
      'Cache-Control: no-store',
      '每用户 6 次 / 60 秒',
      '429 不带 Retry-After',
      '不扣费、不记模型调用日志',
    ]) {
      assert.equal(sectionsJson.includes(expected), true, `missing ${expected}`)
    }
    assert.equal(collectAnchorIds().has('quota-query'), true)
    assert.equal(
      getDocIndex().some((entry) => entry.href === '#quota-query'),
      true,
      'quota query section must appear in the tutorial index'
    )
    assert.equal(
      sectionsJson.includes(`${platformUrl}/v1/dashboard/billing/quota`),
      true,
      'quota curl example must use the configured platform URL'
    )
  })

  test('documents the three relay endpoints used by downstream clients', () => {
    for (const endpoint of [
      '/v1/chat/completions',
      '/v1/images/generations',
      '/v1/videos',
    ]) {
      assert.equal(
        sectionsJson.includes(`${platformUrl}${endpoint}`),
        true,
        `missing ${endpoint}`
      )
    }
  })

  test('injects the platform URL into video submit and content examples', () => {
    assert.equal(
      sectionsJson.includes(`${platformUrl}/v1/videos/task_xxx`),
      true
    )
    assert.equal(
      sectionsJson.includes(`${platformUrl}/v1/videos/task_xxx/content`),
      true
    )
  })

  test('keeps per-model hard limits documented', () => {
    for (const expected of [
      // '仅 5 或 10' / '必填，1–3 张参考图' 原本来自 wan2.7-r2v 的参数表，
      // '固定 1080P' 原本来自 wan3.0-video-prime-1080p 的参数表，
      // '固定 30' 原本来自 wan-3.0-特惠 / seedance2.5-特惠 的参数表，
      // '必填，1–9 张' 原本来自已下架的 autodl:minimax-h3-u24。
      // 这几个模型先后下架后随章节一并移除（见下方 de-listed 守卫）。
      // 现售 H3 模型的硬上限：omni 设定参考 ≤9 张（v2 已于 2026-11-08 下架）。
      '设定参考最多 9 张',
      '首尾帧不能与普通参考图/视频/音频混用',
    ]) {
      assert.equal(sectionsJson.includes(expected), true, `missing ${expected}`)
    }
  })

  // 回归守卫：wan3.0-video-官网 曾被文档描述成「仅支持文生视频，传入参考图/视频/
  // 音频会被忽略（不会报错）」，这是错的。wan3/adaptor.go 的 buildWan3Media +
  // validateWan3Media 走的是和 youzanwan3 完全相同的素材解析与校验，并经
  // Media 字段真实下发上游，限额为图 ≤10 / 视频 ≤5 / 音频 ≤5。
  // 按旧文档接入的客户会白白放弃已经可用的图生视频与多模态参考能力。
  test('does not claim the official wan3 channel ignores reference media', () => {
    // 不能只断言「会被忽略」四个字：「传其它值会被忽略」这类描述对固定档位的模型是
    // 合法的（原先的 wan3.0-video-prime-1080p 就是这种，已于 2026-10-25 下架）。
    // 要断的是官网那条具体的错误断言。
    assert.equal(sectionsJson.includes('仅支持文生视频'), false)
    assert.equal(
      sectionsJson.includes('需要图生视频或多模态参考请改用 wan3.0-smart'),
      false,
      'wan3.0-video-官网 supports reference media; do not steer clients away from it'
    )
    assert.equal(
      sectionsJson.includes('本渠道同样支持图生视频与多模态参考'),
      true
    )
  })

  // 回归守卫：seconds 在网关里是字符串字段，JSON 示例里写数字会直接报 invalid_json。
  test('json examples use duration instead of numeric seconds', () => {
    const codeBlocks: string[] = []
    for (const section of sections) {
      for (const node of section.content ?? []) {
        if (node.type === 'codeBlock') codeBlocks.push(node.value)
      }
    }
    const code = codeBlocks.join('\n')
    assert.equal(code.includes('"seconds": 5'), false)
    assert.equal(code.includes('"duration": 5'), true)
  })

  // 回归守卫：wan3.0-video-官网 带参考视频时按「生成秒数 + 参考视频总秒数（向上取整）」
  // 同分辨率单价计费（wan3/adaptor.go EstimateBilling + video_duration.go 探测），
  // 解析不出时长直接 400 invalid_input_reference（不建单不扣费）。文档必须如实描述，
  // 否则客户会按纯生成秒数理解账单。
  test('documents official wan3 reference-video surcharge billing', () => {
    assert.equal(
      sectionsJson.includes('生成秒数 + 参考视频总秒数（四舍五入）'),
      true
    )
    assert.equal(sectionsJson.includes('0.20 × 20 = ¥4.00'), true)
    assert.equal(sectionsJson.includes('无法解析时长的参考视频会被拒绝'), true)
  })

  // 配额不足在网关里是 403 insufficient_user_quota，不是 402。
  // seedance-2.0 与 jimeng-video-reverse 均按次计费，文档不能再出现按秒写法。
  test('documents remote video models as per-request billing', () => {
    assert.equal(sectionsJson.includes('¥2.50/s'), false)
    assert.equal(sectionsJson.includes('¥1.00 / 次'), true)
  })

  // seedance-2.0 时长口径：5–15 秒区间逐秒透传（2026-10-24 曾锁定 10 秒，
  // 2026-10-26 恢复为区间）。文档必须写对区间，否则客户按 5 秒提交会被网关
  // 400（invalid_duration）后以为是自己写错了参数。
  test('documents seedance-2.0 as a 5-15 second per-second model', () => {
    assert.equal(
      sectionsJson.includes(
        'seedance-2.0｜视频（按次）｜¥1.00 / 次，支持 5–15 秒逐秒'
      ),
      true,
      'the model overview must state that seedance-2.0 supports 5-15 seconds'
    )
    assert.equal(
      sectionsJson.includes('seconds / duration：5–15 秒逐秒，默认 15'),
      true,
      'the seedance-2.0 parameter section must state the 5-15 second range'
    )
    assert.equal(
      sectionsJson.includes('固定 10 秒'),
      false,
      'seedance-2.0 must no longer be documented as fixed at 10 seconds'
    )
  })

  // 回归守卫：模型广场上架的模型必须逐个写进接入教程。
  // 2026-10-25 核对发现广场有 3 个模型教程里没写（MiniMax-M3.1 / wan-3.0 /
  // seedance2.5-特惠），客户按教程找不到入口。清单按生产 /api/pricing 当前返回逐个列出，
  // 以后再上新模型必须同步补本文件 + content-models.ts，否则这里会红。
  test('documents every model currently listed in the model square', () => {
    const squareModels = [
      'MiniMax-M3',
      'MiniMax-M3.1-Flash',
      'Nano Banana Pro',
      'minimax_h3_omni',
      'gpt-6-luna',
      'gpt-6-sol',
      'gpt-6.1-sol',
      'gpt-image-2.5-官方',
      'seedance-2-0-fast',
      'seedance-2-5',
      'seedance-2.0',
      'seedance2.5-特惠',
      'wan3.0-video',
      'wan3.0-video-prime',
      'wan3.0-video-官网',
      'wan3.0-720p-特惠',
      'wan-3.0-pro',
      // 有赞新独立模型 wan-3.0-yz（2026-11-18 上架）：名字与 MegaAI 时代的
      // 旧商品重名，但那是**不同渠道的不同商品** —— 现在这个指的是有赞的。
      'wan-3.0-yz',
    ]
    for (const model of squareModels) {
      assert.equal(
        sectionsJson.includes(`${model}｜`),
        true,
        `model square lists ${model} but the integration guide never mentions it`
      )
    }
  })

  // 回归守卫：2026-11-07 下架 gemini-web-video / wan2.7-图生 / wan2.7-编辑
  // （接口层 channels.models + abilities + 广场卡片 + ModelPrice 同时摘除，
  //  渠道 20「漫屋ArcReel」保留其余 7 个模型）。文档必须同步移除，否则客户
  // 照文档调用只会拿到 503「分组 default 下模型 X 无可用渠道（distributor）」。
  test('does not document the de-listed gemini-web-video / wan2.7 relax models', () => {
    for (const gone of [
      'gemini-web-video',
      'model-gemini-web-video',
      'wan2.7-图生',
      'wan2.7-编辑',
      '免灵感值慢队列',
      '¥0.30 / 次',
    ]) {
      assert.equal(
        sectionsJson.includes(gone),
        false,
        `still documented: ${gone}`
      )
    }
    // 同渠道仍在售的模型不能被连带删掉
    for (const kept of [
      'seedance-2.0',
      'seedance-2-5',
      'seedance-2-0-fast',
      'Nano Banana Pro',
      'jimeng-video-reverse',
    ]) {
      assert.equal(
        sectionsJson.includes(kept),
        true,
        `still-sold model must stay documented: ${kept}`
      )
    }
    // 上游真名不得出现在对外文档：公开名只存在于 adaptor 的 modelSpecs。
    for (const hidden of ['Wan2_7', 'wan2.7-i2v', 'wan2.7-edit']) {
      assert.equal(
        sectionsJson.includes(hidden),
        false,
        `${hidden} must not be documented`
      )
    }
  })

  // 回归守卫：三个静默失败点。它们都不会报错，客户端只会看到任务正常跑完，
  // 但实际素材根本没到上游，属于最难排查的一类。
  //   1. 顶层 audios / audio 只有 minimax_h3_omni 读；youzanwan3 与 wan3 的
  //      buildMedia 均不读 req.Audios / req.Audio，进了 validateMedia 都到不了；
  //      minimax_h3_v2 没有音频槽位，网关明确 400（不会静默丢弃）。
  //   2. metadata.audio 是音轨开关（bool），与顶层 audios（素材）同名不同义。
  //   3. images / input_reference / image 在 youzanwan3 里被强制标成
  //      reference_image；只有 wan3 走 inferLegacyMediaType 按 URL 后缀推断。
  // 实测：youzanwan3 与 wan3 的 req.Audios/req.Audio 命中数均为 0，
  //      seeta omni 为 3（autodl u24 已于 2026-11-07 下架）；
  //      youzanwan3 的 inferLegacyMediaType 为 0，wan3 为 2。
  test('warns about the silently-ignored media fields for the wan3 models', () => {
    for (const expected of [
      '顶层 audios / audio：',
      '只有 minimax_h3_omni 读取',
      '传了会被静默丢弃',
      // ⚠️ 2026-10-28：metadata.audio 此前被描述成「wan3 系通用开关」，实际只有
      // 官网渠道读它；有赞 V1 协议不读这个字段（传了被静默丢弃）。
      'metadata.audio（是否生成音轨）只对 wan3.0-video-官网 生效',
      '有赞 wan3.0-video / wan3.0-video-prime 不读这个字段',
      '只有 wan3.0-video-官网 会按 URL 后缀推断类型',
      '传参考视频、参考音频只有这一条路',
      '「传图片给视频模型」的三种写法',
      '优先级 media > metadata.media > 旧字段',
      '首尾帧是图片的一种特殊类型',
      '请改用 reference_image',
      // Nano Banana Pro 走 /v1/videos 且支持 n：客户端若按图片接口习惯
      // 直接 POST /v1/images/generations 会拿不到模型，这两点之前都没写。
      '本模型走 /v1/videos 异步任务（不是 /v1/images/generations）',
      '其余 OpenAI 图片字段（quality / style / background / output_format 等）会被透传给上游',
    ]) {
      assert.equal(sectionsJson.includes(expected), true, `missing ${expected}`)
    }
  })

  // 回归守卫：wan3 系传参考素材此前只有字段列表、没有可照抄的请求示例，
  // 下游开发不知道 media 数组怎么写。文档必须给出图生视频（首帧）与多模态
  // 参考（图 + 视频 + 音频）的完整 JSON 示例，且示例要与 wan3/adaptor.go 的
  // TaskMedia{type,url} 结构一致（type 取值 reference_image / reference_video /
  // reference_audio / first_frame / last_frame），并说明提示词内 @素材N 引用。
  test('shows concrete media-array examples for passing image/video/audio to wan3', () => {
    const codeBlocks: string[] = []
    for (const section of sections) {
      for (const node of section.content ?? []) {
        if (node.type === 'codeBlock') codeBlocks.push(node.value)
      }
    }
    const code = codeBlocks.join('\n')
    // 图生视频：首帧写法
    assert.equal(
      code.includes('"type": "first_frame"'),
      true,
      'missing first_frame media example'
    )
    // 多模态参考：图 + 视频 + 音频各一条完整示例
    assert.equal(
      code.includes('"type": "reference_image"'),
      true,
      'missing reference_image media example'
    )
    assert.equal(
      code.includes('"type": "reference_video"'),
      true,
      'missing reference_video media example'
    )
    assert.equal(
      code.includes('"type": "reference_audio"'),
      true,
      'missing reference_audio media example'
    )
    // 专讲「怎么传素材」的小节存在且进了文档目录
    assert.equal(
      collectAnchorIds().has('video-media-examples'),
      true,
      'missing video-media-examples heading'
    )
    // 提示词里 @视频1 / @音频1 的素材引用写法有示例
    assert.equal(
      sectionsJson.includes('@视频1'),
      true,
      'missing @视频1 prompt reference'
    )
    assert.equal(
      sectionsJson.includes('@音频1'),
      true,
      'missing @音频1 prompt reference'
    )
  })

  // 回归守卫：seedance-2.5（dola 站）已于 2026-10-10 下架（接口层 channels.models +
  // abilities 同时摘除），文档必须同步移除，否则客户照文档调用只会拿到
  // 503「分组 default 下模型 seedance-2.5 无可用渠道」。豆包站的 seedance-2-5
  // 是另一个模型名（带连字符），不受此守卫影响。
  test('does not document the de-listed dola seedance-2.5', () => {
    assert.equal(sectionsJson.includes('seedance-2.5'), false)
    assert.equal(sectionsJson.includes('model-seedance-25'), false)
    assert.equal(sectionsJson.includes('¥0.80 / 次'), false)
  })

  // 回归守卫：2026-10-25 下架 wan3.0-1080p-慢速 / wan2.7-r2v / wan3.0-480p
  // （接口层 channels.models + abilities + 广场卡片 + ModelPrice 同时摘除）。
  // 文档必须同步移除，否则客户照文档调用只会拿到
  // 503「No available channel for model ...」。
  // ⚠️ 2026-10-26 wan2.7-r2v 恢复上架 → 它的两个名字从本守卫移除，
  //    并回到「广场在售模型必须逐个写进教程」那份清单里。
  // ⚠️ 2026-10-28 上游切换到 V1 协议，/v1/models 目录里已没有 wan2.7-r2v，
  //    该模型被**再次**彻底下架 → 名字重新加回本守卫，并从在售清单里移除。
  test('does not document the de-listed wan3.0 models', () => {
    for (const gone of [
      'wan3.0-1080p-慢速',
      'model-wan30-1080p-slow',
      'wan3.0-480p',
      'wan3.0-video-prime-1080p',
      'model-wan30-prime',
      'wan2.7-r2v',
    ]) {
      assert.equal(
        sectionsJson.includes(gone),
        false,
        `still documented: ${gone}`
      )
    }
    // ⚠️ 2026-11-07：wan2.7-图生 / wan2.7-编辑 已随 gemini-web-video 一起下架，
    //    同前缀断言从「必须在售」改为「不得再出现」；wan2.7 系列已无在售模型。
    assert.equal(sectionsJson.includes('wan2.7-图生'), false)
    assert.equal(sectionsJson.includes('wan2.7-编辑'), false)
  })

  // 回归守卫：2026-10-12 豆包公开名去掉 db- 前缀，旧名退役后文档不得再出现，
  // 否则客户照旧文档调用只会拿到 400 invalid_model。
  test('does not document the retired db-seedance names', () => {
    assert.equal(sectionsJson.includes('db-seedance-2-0'), false)
    assert.equal(sectionsJson.includes('db-seedance-2-5'), false)
  })

  test('error table documents 403 for insufficient quota', () => {
    assert.equal(sectionsJson.includes('insufficient_user_quota'), true)
    assert.equal(sectionsJson.includes('402：'), false)
  })

  test('every doc index anchor resolves to a real section or heading id', () => {
    const anchorIds = collectAnchorIds()
    for (const entry of getDocIndex()) {
      const id = entry.href.replace(/^#/, '')
      assert.equal(anchorIds.has(id), true, `dangling anchor ${entry.href}`)
    }
  })

  // 回归守卫：有赞链路的 wan3.0-video / wan3.0-video-prime（2026-10-28 接入）
  // 同样把参考视频秒数并入计费（relay/channel/task/youzanwan3/adaptor.go 的
  // EstimateBilling：带 reference_video 时 seconds += refSeconds）。
  //
  // 2026-10-31 之前文档只给 seedance2.5-特惠 写了这条，另两个同源模型没写 ——
  // 客户按「只按生成秒数收」估算，实际账单多出一截，属于定价口径不一致。
  // 三个模型的口径必须逐字一致，故用同一个用例钉死。
  test('documents wan3.0-video / prime reference-video billing and limits', () => {
    for (const [anchor, label] of [
      ['model-wan30-video', 'wan3.0-video'],
      ['model-wan30-video-prime', 'wan3.0-video-prime'],
    ] as const) {
      const section = getModelSectionText(anchor)
      assert.equal(
        section.includes(
          '参考视频计费：带 reference_video 时按「生成秒数 + 参考视频总秒数（四舍五入）」'
        ),
        true,
        `${label} 缺参考视频加秒计费说明`
      )
      assert.equal(
        section.includes('无法解析时长的参考视频会被拒绝'),
        true,
        `${label} 必须写明时长解析失败会拒单（按 0 秒收钱等于漏收）`
      )
      assert.equal(
        section.includes('单条 ≤15 秒、合计 ≤15 秒'),
        true,
        `${label} 缺参考视频时长上限说明`
      )
      assert.equal(
        section.includes('有参考视频时生成时长也须 ≤15 秒'),
        true,
        `${label} 缺「带参考视频时生成时长上限」说明`
      )
    }
  })

  // 回归守卫：Nano Banana Pro 是异步任务模型，只挂 /v1/videos。
  // 2026-10-15 起累计 8 次客户调用全打在 /v1/images/generations 上，全部 404 ——
  // 文档当时只写了「图片（按张）」，没写入口，客户自然按 OpenAI 习惯猜。
  test('Nano Banana Pro 写清入口是 /v1/videos 而不是 /v1/images/generations', () => {
    const section = getModelSectionText('model-nano-banana-pro')
    assert.equal(
      section.includes('/v1/images/generations'),
      true,
      '必须点名 /v1/images/generations 会失败，否则客户会继续按 OpenAI 习惯猜'
    )
    assert.equal(section.includes('404'), true, '必须写明错误是 404')
    assert.equal(
      section.includes('走 /v1/videos 异步任务'),
      true,
      '必须写明真正的入口'
    )
    // 图片接口章节也要有一句指路，客户第一眼是看那里
    const imageApi = sections.find((s) => s.id === 'image-api')
    assert.ok(imageApi, '缺少 image-api 章节')
    assert.equal(
      JSON.stringify(imageApi).includes('Nano Banana Pro 不走这个接口'),
      true,
      '图片生成接口章节必须提示 Nano Banana Pro 走另一条路'
    )
  })

  // 回归守卫：参数速查表必须覆盖所有在售模型。
  // 加模型时最容易忘的就是这张表 —— 而它恰恰是客户接入时第一个看的。
  test('参数速查表 covers every model sold on the video/image endpoint', () => {
    let cheatsheet = ''
    for (const section of sections) {
      if (section.id !== 'video-model-params') continue
      const nodes = section.content ?? []
      const start = nodes.findIndex(
        (node) =>
          node.type === 'heading' && node.id === 'video-params-cheatsheet'
      )
      assert.notEqual(start, -1, '缺少参数速查表小节')
      const list = nodes.slice(start).find((node) => node.type === 'list')
      assert.ok(list, '参数速查表没有内容')
      cheatsheet = JSON.stringify(list)
    }
    assert.notEqual(cheatsheet, '', '缺少 video-model-params 章节')

    for (const model of [
      'wan3.0-video',
      // 有赞新独立模型 wan-3.0-yz（2026-11-18 上架）：与 wan3.0-video 并列，
      // 时长下界 10 秒（不是 2 秒），必须有自己的行。
      'wan-3.0-yz',
      'wan3.0-video-prime',
      'seedance2.5-特惠',
      'wan3.0-video-官网',
      'wan3.0-720p-特惠',
      'minimax_h3_omni',
      'seedance-2.0',
      'seedance-2-0-fast',
      'seedance-2-5',
      'jimeng-video-reverse',
      'Nano Banana Pro',
    ]) {
      assert.equal(cheatsheet.includes(model), true, `参数速查表缺 ${model}`)
    }
  })

  // 回归守卫：wan3.0-720p-官网 是 2026-10-30 改名的**旧名**，只在
  // relay/channel/task/wan3/constants.go 里保留可调用（Official720PModelNameLegacy），
  // 不进模型广场。文档把它写进「兼容与隐藏模型」即可，**不能**再给它单独开一节、
  // 也不能出现在模型总览里 —— 否则等于两个名字卖同一份货。
  test('wan3.0-720p-官网 只作为旧名出现在兼容清单', () => {
    assert.equal(
      sectionsJson.includes('wan3.0-720p-官网'),
      true,
      '旧名可调用，兼容清单里要写明，否则老代码报错时查不到原因'
    )
    const overviewSection = sections.find(
      (section) => section.id === 'models-overview'
    )
    assert.ok(overviewSection, '缺少 models-overview 章节')
    const overview = JSON.stringify(overviewSection)
    // 总览区里出现「wan3.0-720p-官网」必须紧跟在「兼容与隐藏模型」之后
    const legacyIndex = overview.indexOf('wan3.0-720p-官网')
    const compatIndex = overview.indexOf('兼容与隐藏模型')
    assert.equal(
      legacyIndex > compatIndex,
      true,
      '旧名不能出现在模型总览的在售清单里'
    )
    assert.equal(
      overview.includes('model-wan30-720p-guanwang'),
      false,
      '旧名不该有独立小节'
    )
  })

  // 回归守卫：MiniMax-M3 / M3.1 的输出价 2026-10-31 上调 10 倍
  // （¥0.09/1M → ¥0.91/1M）。
  //
  // 为什么要钉死：这条文案**曾经写错过 66 倍**（写 ¥0.09，真实是 ¥0.91）。
  // 客户看到的清单和真实扣费对不上，是最容易引发投诉和信任问题的一类 bug。
  // 所以这里从倍率**反推**应有价格，而不是硬编码 ¥0.91 ——
  // 以后谁改了 setting/ratio_setting 里的倍率却忘了改文案，本用例立刻失败。
  //
  // 换算口径必须与后端 service/text_quota.go 和前端 features/pricing/lib/price.ts
  // 三方一致（这三处算错任何一个，文档价就会和真实扣费脱节）：
  //   quota = (输入 tokens + 输出 tokens × completion_ratio) × model_ratio × group_ratio
  //   ¥ = quota ÷ QuotaPerUnit × USDExchangeRate
  //   → 1M tokens 的价格 = model_ratio × 1e6 ÷ 500000 × 7.3 = model_ratio × 14.6
  //   → 输入价 = model_ratio × 14.6
  //   → 输出价 = model_ratio × completion_ratio × 14.6
  //   注意输出侧**还要再乘一次 model_ratio**，这是最容易漏掉的一步。
  const QUOTA_PER_UNIT = 500 * 1000
  const USD_EXCHANGE_RATE = 7.3
  const yuanPerMillion = (ratio: number) =>
    (ratio * 1_000_000 * USD_EXCHANGE_RATE) / QUOTA_PER_UNIT

  test('MiniMax-M3 / M3.1-Flash 文档价格与后端倍率一致', () => {
    // M3：历史上游模型，保持 2026-10-31 的价（¥0.22 / ¥0.91）
    const MODEL_RATIO = 0.015103
    const COMPLETION_RATIO = 4.10959
    // 调价前的输出倍率，用于验证「正好 10 倍」
    const COMPLETION_RATIO_OLD = 0.410959

    const input = yuanPerMillion(MODEL_RATIO)
    const output = yuanPerMillion(MODEL_RATIO * COMPLETION_RATIO)
    const outputOld = yuanPerMillion(MODEL_RATIO * COMPLETION_RATIO_OLD)

    // 倍率本身要符合「输出价在原价基础上涨 10 倍」
    assert.equal(
      Math.round((output / outputOld) * 100) / 100,
      10,
      `输出价应为原价的 10 倍（原 ¥${outputOld.toFixed(4)} → 现 ¥${output.toFixed(4)}）`
    )
    assert.equal(
      Math.round(input * 100) / 100,
      0.22,
      `输入价应为 ¥0.22 / 1M，实际算出 ¥${input}`
    )
    assert.equal(
      Math.round(output * 100) / 100,
      0.91,
      `输出价应为 ¥0.91 / 1M，实际算出 ¥${output}`
    )

    // M3.1-Flash（2026-12-11 上架并改名，上游真实模型名）：
    // 官方 ¥1.00 / ¥4.00 / 缓存 ¥0.10，本平台 +20% → ¥1.20 / ¥4.80 / ¥0.12
    const M31_MODEL_RATIO = 0.082192
    const M31_COMPLETION_RATIO = 4.0
    const m31Input = yuanPerMillion(M31_MODEL_RATIO)
    const m31Output = yuanPerMillion(M31_MODEL_RATIO * M31_COMPLETION_RATIO)

    assert.equal(
      Math.round(m31Input * 100) / 100,
      1.2,
      `M3.1-Flash 输入价应为 ¥1.20 / 1M，实际算出 ¥${m31Input}`
    )
    assert.equal(
      Math.round(m31Output * 100) / 100,
      4.8,
      `M3.1-Flash 输出价应为 ¥4.80 / 1M，实际算出 ¥${m31Output}`
    )

    // MiniMax 系列只有「可用模型总览」里的清单条目，没有独立小节，
    // 所以在总览章节内按整行匹配。
    const overviewSection = sections.find(
      (section) => section.id === 'models-overview'
    )
    assert.ok(overviewSection, '缺少 models-overview 章节')
    const overview = JSON.stringify(overviewSection)

    assert.equal(
      overview.includes(
        `MiniMax-M3｜文本｜输入 ¥${input.toFixed(2)} / 1M，输出 ¥${output.toFixed(2)} / 1M`
      ),
      true,
      `MiniMax-M3 文档价应与倍率一致（输入 ¥${input.toFixed(2)} / 输出 ¥${output.toFixed(2)}）`
    )
    assert.equal(
      overview.includes(
        `MiniMax-M3.1-Flash｜文本｜输入 ¥${m31Input.toFixed(2)} / 1M，输出 ¥${m31Output.toFixed(2)} / 1M`
      ),
      true,
      `MiniMax-M3.1-Flash 文档价应与倍率一致（输入 ¥${m31Input.toFixed(2)} / 输出 ¥${m31Output.toFixed(2)}）`
    )
    // 旧名 MiniMax-M3.1 只保可调用、不进广场：总览里不得再出现旧名整行
    assert.equal(
      overview.includes('MiniMax-M3.1｜'),
      false,
      '旧名 MiniMax-M3.1 不应再出现在模型总览里'
    )
  })

  // M2.7 与 M3 / M3.1 **不再同价**（2026-10-31 只上调了 M3 / M3.1 的输出价），
  // 兼容清单里的「与 MiniMax-M3 同价」必须同步改掉，否则又是一条错误指引。
  test('MiniMax-M2.7 不再声称与 M3 同价', () => {
    const overviewSection = sections.find(
      (section) => section.id === 'models-overview'
    )
    assert.ok(overviewSection, '缺少 models-overview 章节')
    const text = JSON.stringify(overviewSection)
    assert.equal(text.includes('MiniMax-M2.7'), true, '兼容清单里要保留 M2.7')
    assert.equal(
      text.includes('MiniMax-M2.7：与 MiniMax-M3 同价'),
      false,
      'M2.7 的输出价未随 M3 上调，不能再写「与 MiniMax-M3 同价」'
    )
  })

  // 2026-11-08：FastH3 V2 退役下架（commit 708c18a51），对外只留 minimax_h3_omni。
  // 教程必须给 omni 一个可照抄的小节，且不能再教客户调用已下架的 v2 / u24 ——
  // 客户照文档提交只会拿到 503「无可用渠道」。
  test('documents omni as the only H3 model and drops the de-listed v2 / u24', () => {
    const omni = getModelSectionText('model-minimax-h3-omni')

    for (const expected of [
      '设定参考最多 9 张',
      '参考视频最多 3 个',
      '参考音频最多 3 条',
      'metadata.first_frame / metadata.last_frame',
      '1080p ¥0.06',
      '<Picture 1>',
      // getModelSectionText 返回 JSON.stringify 后的串，内部引号已被转义
      '\\"model\\": \\"minimax_h3_omni\\"',
      '/v1/videos/{id}/content',
    ]) {
      assert.equal(
        omni.includes(expected),
        true,
        `omni docs missing: ${expected}`
      )
    }

    // 只有 omni 能在左侧目录里点进去；v2 不能有独立小节或锚点。
    const index = getDocIndex()
    assert.equal(
      index.some((entry) => entry.href === '#model-minimax-h3-omni'),
      true,
      'missing doc index entry for omni'
    )
    assert.equal(
      index.some((entry) => entry.href === '#model-minimax-h3-v2'),
      false,
      'de-listed v2 must not have its own doc section'
    )
    assert.equal(
      collectAnchorIds().has('model-minimax-h3-v2'),
      false,
      'de-listed v2 still has a doc anchor'
    )

    // 已下架的模型与价格不能再出现在教程里（v2 只允许在「兼容与隐藏模型」
    // 清单里作为退役说明出现，不能有价格行 / 速查表条目）。
    for (const gone of [
      'autodl:minimax-h3-u24',
      'model-autodl-h3-u24',
      '¥0.10/s',
      '¥0.12/s',
      '480P ¥0.03/s、768P ¥0.05/s',
      '¥0.03 / ¥0.05 每秒',
    ]) {
      assert.equal(
        sectionsJson.includes(gone),
        false,
        `de-listed model still documented: ${gone}`
      )
    }
  })

  // 回归守卫：2026-11-08 起 minimax_h3_omni 的参考视频按秒并入计费
  // （relay/channel/task/seeta/refvideo.go 探测 mvhd + adaptor.go EstimateBilling
  // 把 seconds 相加，与 wan3 同口径）。此前教程写的是「参考素材不额外计费」，
  // 客户按纯生成秒数估算余额，带参考视频时账单会多出一截 —— 这是对客可见的
  // 定价口径错误，必须与真实结算逐字对齐。
  test('documents minimax_h3_omni reference-video surcharge billing', () => {
    const omni = getModelSectionText('model-minimax-h3-omni')
    for (const expected of [
      '计费秒数 = 生成秒数 + 参考视频总秒数',
      '¥0.04 × 16 = ¥0.64',
      '参考图片与参考音频不额外计费',
      '解析失败在提交阶段 400（不建单不扣费）',
    ]) {
      assert.equal(
        omni.includes(expected),
        true,
        `omni docs missing: ${expected}`
      )
    }
    // 旧口径不能留在 omni 小节；v2 小节可以保留（它根本没有视频槽位）。
    assert.equal(
      omni.includes('参考素材不额外计费'),
      false,
      'omni charges reference video by second; do not claim all media is free'
    )
    // 模型总览与计费总则也要写明「加秒」，否则客户第一眼看到的仍是旧口径。
    const indexEntry = sectionsJson.match(/"minimax_h3_omni｜[^"]*"/)?.[0] ?? ''
    assert.notEqual(indexEntry, '', '模型总览里缺少 minimax_h3_omni 一行')
    assert.equal(indexEntry.includes('参考视频秒数并入计费'), true)
    assert.equal(
      sectionsJson.includes(
        'omni 以 ¥0.02 为基准（480P 1.0 / 768P 2.0 / 1080P 3.0，1080P 仅 omni）；参考素材不额外计费'
      ),
      false,
      'billing overview must no longer claim H3 reference media is always free'
    )
  })

  // 回归守卫：2026-11-08 真机验证暴露上游 H3 网关按输入派生三种语义
  // （text / first_last / multi_reference）。教程必须写清三种模式的正确写法：
  // 否则客户会把 images 当首帧、或只带参考视频不传设定参考图，白等一次 400。
  test('documents minimax_h3_omni input modes and multi-reference constraints', () => {
    const omni = getModelSectionText('model-minimax-h3-omni')
    for (const expected of [
      '三种创作模式按素材自动分派',
      '纯文生视频＝只传 model / prompt / duration / resolution，零素材',
      'images 是「设定参考」不是首帧',
      '多参考档硬约束',
      '至少传一张设定参考图',
      '只给 last_frame 不给 first_frame 会在提交阶段 400',
    ]) {
      assert.equal(
        omni.includes(expected),
        true,
        `omni docs missing: ${expected}`
      )
    }
    assert.equal(
      omni.includes('可选，设定参考最多 9 张'),
      false,
      '多参考档下设定参考图不是可选项，不能沿用旧文案'
    )
    const indexEntry = sectionsJson.match(/"minimax_h3_omni｜[^"]*"/)?.[0] ?? ''
    assert.equal(
      indexEntry.includes('支持纯文生 / 图生 / 首尾帧 / 多参考'),
      true,
      '总览行要写明 V2 退役后由 omni 承接文生/图生/首尾帧'
    )
    assert.equal(
      indexEntry.includes('带参考视频或音频须同时至少一张设定参考图'),
      true,
      '总览行要写明多参考档缺图的硬约束'
    )
  })
})
