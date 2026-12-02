import { useQuery, useQueryClient } from '@tanstack/react-query'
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
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import {
  detectCapability,
  detectScriptId,
  type CanvasCapability,
} from '@/features/canvas/capability'
import {
  buildCanvasKeyPayload,
  markProvisioned,
  recentlyProvisioned,
} from '@/features/canvas/provision'
import {
  canvasFrameSrc,
  purgeLegacyCanvasStorage,
} from '@/features/canvas/storage'
import { createApiKey, fetchTokenKey, getApiKeys } from '@/features/keys/api'
import { getPricing } from '@/features/pricing/api'
import { useStatus } from '@/hooks/use-status'
import {
  applyCanvasCatalog,
  canvasCatalogCapability,
  canvasCatalogIndex,
  missingCanvasGroups,
  parseCanvasCatalog,
  resolveCatalogGroups,
} from '@/lib/canvas-catalog'
import { useAuthStore } from '@/stores/auth-store'

/**
 * 无限画布（infinite-canvas）整页嵌入。
 *
 * 画布本身是纯前端应用，没有账号体系：它只认「服务地址 + 密钥」。
 * 这里把当前登录用户在本站的令牌取出来，通过同源 iframe 注入给画布：
 *
 * - 走 iframe 的同源接口而不是把密钥放进 URL：密钥不会进浏览器历史和访问日志；
 * - 用用户自己的令牌：画布里的每次生成都记在本人名下，额度、分组、限流全部走本站规则；
 * - 画布不另做登录：身份完全由本站会话决定。
 */

type CanvasModel = {
  name: string
  capability: CanvasCapability
  scriptId: string
}

type InjectedChannelPayload = {
  baseUrl: string
  apiKey: string
  models: CanvasModel[]
  channelId: string
  channelName: string
  groupName: string
}

type CanvasFrameWindow = Window & {
  __infiniteCanvasApplyChannel?: (
    payload: InjectedChannelPayload
  ) => Promise<unknown>
}

/** 一个令牌分组对应画布里的一个渠道：模型按分组注入，弹窗里看得出模型来自哪个分组。 */
type CanvasChannel = {
  id: string
  group: string
  key: string
  models: CanvasModel[]
}

type RawModel = {
  id?: string
  name?: string
  supported_endpoint_types?: string[]
}

/**
 * 令牌排序：优先「不限模型」的，其余保留在后面当备用。
 *
 * 服务端列表按 id 倒序，直接取第一个可用会把画布绑到用户最后创建的那个令牌上；
 * 那个令牌常常带 model_limits 或限了分组，画布上就会「少模型」或按非预期倍率扣费。
 * 排序保留全部候选，因为令牌的分组可能已经不可用 —— 那一个会被服务端判 403。
 */
function rankCanvasTokens<
  T extends {
    status: number
    expired_time: number
    remain_quota: number
    unlimited_quota: boolean
    model_limits_enabled: boolean
  },
>(tokens: T[]): T[] {
  const usable = tokens.filter((token) => {
    if (token.status !== 1) return false
    if (token.expired_time !== -1 && token.expired_time * 1000 < Date.now()) {
      return false
    }
    if (!token.unlimited_quota && token.remain_quota <= 0) return false
    return true
  })
  return usable.sort(
    (left, right) =>
      Number(left.model_limits_enabled) - Number(right.model_limits_enabled)
  )
}

/**
 * 渠道标识按分组名固定下来（去空格和中文标点）。
 *
 * 用固定 id 而不是序号：同一个分组每次都覆盖自己那条渠道，不会因为分组顺序变化
 * 在浏览器里堆出重复渠道，也不会留下上一版注入的旧模型清单。
 */
function canvasChannelId(group: string): string {
  const slug = group.replaceAll(/[^\w\u4e00-\u9fff-]+/g, '-')
  return `newapi-${slug || 'default'}`
}

/** 画布读取的密钥清单：自动补建密钥后要重新拉一遍。 */
const CANVAS_KEY_QUERY_KEY = ['canvas', 'api-keys'] as const

export function Canvas() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.auth.user)
  const queryClient = useQueryClient()
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  // 同一个分组只自动补一次，避免接口失败时反复创建。
  const provisionedGroups = useRef(new Set<string>())
  // 上一次注入的渠道签名：清单或密钥变化后要重新注入。
  const injectedSignature = useRef('')
  const [frameReady, setFrameReady] = useState(false)
  // 先清掉改造前那份所有人共用的画布存储（里面有别人渠道的密钥）再挂 iframe。
  const [storageReady, setStorageReady] = useState(false)
  const [injectedError, setInjectedError] = useState('')

  const { data: tokenList } = useQuery({
    queryKey: CANVAS_KEY_QUERY_KEY,
    queryFn: () => getApiKeys({ p: 1, size: 50 }),
    enabled: !!user,
    staleTime: 60_000,
  })

  // 令牌的分组为空表示「跟随用户自己的分组」。
  const ownGroup = user?.group?.trim() ?? ''

  const candidateTokens = useMemo(
    () => rankCanvasTokens(tokenList?.data?.items ?? []),
    [tokenList]
  )

  // 后台在「画布模型」里选定的清单：模型、能力、顺序都由它决定。
  const { status } = useStatus()
  const catalog = useMemo(
    () =>
      parseCanvasCatalog(
        (status as Record<string, unknown> | null)?.CanvasModels
      ),
    [status]
  )
  const catalogOrder = useMemo(() => canvasCatalogIndex(catalog), [catalog])
  const catalogCapability = useMemo(
    () => canvasCatalogCapability(catalog),
    [catalog]
  )

  // 清单里的模型落在哪些分组：/api/pricing 已经按当前用户可用分组过滤。
  // 清单为空（后台没配置）就不必拉，画布退回「用户自己的全部模型」。
  const { data: pricing } = useQuery({
    queryKey: ['canvas', 'pricing'],
    queryFn: getPricing,
    enabled: !!user && catalog.length > 0,
    staleTime: 300_000,
  })

  const catalogGroups = useMemo(
    () =>
      resolveCatalogGroups({
        catalog,
        pricing: pricing?.data ?? [],
        usableGroups: pricing?.usable_group ?? {},
        ownGroup,
      }),
    [catalog, ownGroup, pricing]
  )

  const ownedGroups = useMemo(
    () => candidateTokens.map((token) => token.group?.trim() || ownGroup),
    [candidateTokens, ownGroup]
  )

  const missingGroups = useMemo(
    () => missingCanvasGroups(catalogGroups, ownedGroups),
    [catalogGroups, ownedGroups]
  )

  // 失败文案只给人看，不把 HTTP 状态码捧给用户。
  const unreachableNotice = t(
    'None of your API keys can reach platform models right now. Check the group of the key on the Keys page, then reload.'
  )

  /**
   * 按分组注入渠道：一个分组一条渠道，各自的令牌和模型清单。
   *
   * 文本、图片、视频模型在本站几乎总是分在不同分组里（国模官渠 / 生图模型 / GPT …），
   * 只注入「一个最合用的令牌」时，画布就只看得到那一个分组的模型，
   * 切到「图片创作」会是空的。分组内的令牌仍然逐个试：某个令牌的分组被服务端判 403
   * 时换同组的下一个，不会让整页只剩一句报错。
   */
  const { data: channels = [], isPending: channelsPending } = useQuery<
    CanvasChannel[]
  >({
    queryKey: [
      'canvas',
      'channels',
      candidateTokens.map((item) => `${item.id}:${item.group}`),
      catalog.map((entry) => entry.model).join(','),
    ],
    queryFn: async () => {
      const groups = new Map<string, typeof candidateTokens>()
      for (const token of candidateTokens) {
        const group = token.group?.trim() || ownGroup || t('Default Group')
        const list = groups.get(group) ?? []
        list.push(token)
        groups.set(group, list)
      }

      const resolved: CanvasChannel[] = []
      for (const [group, tokens] of groups) {
        const channelId = canvasChannelId(group)
        for (const token of tokens) {
          try {
            const keyRes = await fetchTokenKey(token.id)
            const raw = keyRes.data?.key ?? ''
            const key = raw ? `sk-${raw.replace(/^sk-/, '')}` : ''
            if (!key) continue
            // 不能用共享的 api 实例：它会给每个请求换上浏览器会话令牌，
            // 于是 /v1/models 收到的是 web 访问令牌而不是这里的 API Key（401）。
            const res = await fetch('/v1/models', {
              headers: { Authorization: `Bearer ${key}` },
              credentials: 'omit',
              cache: 'no-store',
            })
            // 403 = 令牌分组不可用，401 = 令牌失效：换同组的下一个令牌再试。
            if (!res.ok) continue
            const payload = (await res.json()) as { data?: unknown }
            const list = Array.isArray(payload?.data)
              ? (payload.data as RawModel[])
              : []
            const models = applyCanvasCatalog(
              catalog,
              list
                .map((item) => ({
                  name: item.id ?? item.name ?? '',
                  endpoints: item.supported_endpoint_types,
                }))
                .filter((item) => Boolean(item.name))
                .map((item) => {
                  const capability =
                    catalogCapability.get(item.name) ??
                    detectCapability(item.name, item.endpoints)
                  return {
                    name: item.name,
                    capability,
                    scriptId: detectScriptId(capability, item.endpoints),
                  }
                })
            )
            // 过滤后为空也要注入：用空清单把该分组上一版的旧模型覆盖掉。
            resolved.push({ id: channelId, group, key, models })
            break
          } catch {
            continue
          }
        }
      }

      // 渠道之间也按「该组第一个模型的清单位置」排序，让弹窗里大体上跟清单一致。
      if (catalog.length > 0) {
        resolved.sort(
          (left, right) =>
            (catalogOrder.get(left.models[0]?.name ?? '') ?? 0) -
            (catalogOrder.get(right.models[0]?.name ?? '') ?? 0)
        )
      }
      return resolved
    },
    enabled: !!user && !!tokenList && candidateTokens.length > 0,
    staleTime: 60_000,
    retry: false,
  })

  const baseUrl = useMemo(() => `${window.location.origin}/v1`, [])

  useEffect(() => {
    purgeLegacyCanvasStorage()
    setStorageReady(true)
  }, [])
  // 画布外壳用一次性地址：换镜像后旧 index.html 引用的产物已经不存在，
  // 只靠缓存头救不了已经被浏览器缓存的页面，所以每次加载都带一个新的版本号。
  const frameSrc = useMemo(
    () => canvasFrameSrc(user?.id, Date.now()),
    [user?.id]
  )

  const inject = useCallback(async () => {
    const frameWindow = iframeRef.current
      ?.contentWindow as CanvasFrameWindow | null
    if (!frameWindow) return false
    if (!frameWindow.__infiniteCanvasApplyChannel) return false
    if (channels.length === 0) return false
    try {
      for (const channel of channels) {
        await frameWindow.__infiniteCanvasApplyChannel({
          baseUrl,
          apiKey: channel.key,
          models: channel.models,
          channelId: channel.id,
          channelName: t('new-api · {{group}}', { group: channel.group }),
          groupName: channel.group,
        })
      }
      setInjectedError('')
      return true
    } catch (error) {
      setInjectedError(error instanceof Error ? error.message : String(error))
      return false
    }
  }, [baseUrl, channels, t])

  useEffect(() => {
    // 没有渠道就不要注入：画布会把空渠道存下来，之后不会再拉一次，
    // 结果是界面上一个模型都选不到。等 /v1/models 回来再注入。
    if (!frameReady || channels.length === 0) return
    // 清单或密钥变了也要重新注入，否则浏览器开着旧页面就会一直看到旧的模型列表。
    const signature = channels
      .map((channel) => `${channel.id}:${channel.models.length}`)
      .join(',')
    if (injectedSignature.current === signature) return
    // 画布是单页应用，注入入口在首屏脚本执行后才挂上，这里轮询等待。
    let cancelled = false
    let timer = 0
    const attempt = async () => {
      if (cancelled) return
      const done = await inject()
      if (cancelled) return
      if (done) {
        injectedSignature.current = signature
        return
      }
      timer = window.setTimeout(attempt, 500)
    }
    void attempt()
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [channels, frameReady, inject])

  // 回到画布页面时重新拉一次密钥：刚在「API 密钥」页存过的密钥不用手刷也能用。
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState !== 'visible') return
      void queryClient.invalidateQueries({ queryKey: CANVAS_KEY_QUERY_KEY })
    }
    document.addEventListener('visibilitychange', refresh)
    return () => document.removeEventListener('visibilitychange', refresh)
  }, [queryClient])

  // 缺哪个分组的密钥就自动补一条，用户不用先去「API 密钥」页建了。
  const missingKey = missingGroups.join('|')
  useEffect(() => {
    if (!user || !missingKey) return
    const pending = missingKey
      .split('|')
      .filter((group) => group && !provisionedGroups.current.has(group))
      // 冷却期内不再补建：页面被反复刷新时不能一次性刷出一堆密钥。
      .filter((group) => !recentlyProvisioned(group))
      // 清单可能覆盖很多分组，一次最多补 3 条，剩下的留给下次进页面。
      .slice(0, 3)
    if (pending.length === 0) return
    let cancelled = false
    const provision = async () => {
      let created = false
      for (const group of pending) {
        provisionedGroups.current.add(group)
        try {
          await createApiKey(
            buildCanvasKeyPayload(group, t('Canvas · {{group}}', { group }))
          )
          markProvisioned(group)
          created = true
        } catch {
          // 该分组不允许给这个用户建密钥时保留顶部提示，让他自己去建。
        }
      }
      // 重新拉一遍密钥清单，让新密钥马上参与注入；拿不到也只是一直显示提示，不会自动重试。
      if (created && !cancelled) {
        await queryClient.refetchQueries({ queryKey: CANVAS_KEY_QUERY_KEY })
      }
    }
    void provision()
    return () => {
      cancelled = true
    }
  }, [missingKey, queryClient, t, user])

  const notice = useMemo(() => {
    if (!user) {
      return t(
        'Please sign in before using the infinite canvas. The canvas calls platform models with your own account token.'
      )
    }
    if (tokenList && candidateTokens.length === 0) {
      return t(
        'You have no usable token yet. Create and enable one on the Keys page; the canvas will pick it up automatically.'
      )
    }
    if (
      !channelsPending &&
      candidateTokens.length > 0 &&
      channels.length === 0
    ) {
      return unreachableNotice
    }
    return ''
  }, [
    candidateTokens.length,
    channels.length,
    channelsPending,
    t,
    tokenList,
    unreachableNotice,
    user,
  ])

  return (
    <PublicLayout showMainContainer={false}>
      {/* 顶部固定导航占 h-16，画布铺满剩余视口；页脚与首页内容都不出现在画布页。 */}
      <div className='h-svh w-full pt-16'>
        {notice ? (
          <div className='flex h-full items-center justify-center px-4 text-center'>
            <p className='text-muted-foreground max-w-md text-sm'>{notice}</p>
          </div>
        ) : (
          <>
            {injectedError ? (
              <p className='text-destructive px-4 py-2 text-sm'>
                {injectedError}
              </p>
            ) : null}
            {missingGroups.length > 0 ? (
              <p className='bg-muted/60 text-muted-foreground px-4 py-2 text-xs'>
                {t(
                  'Some canvas groups have no key of yours yet: {{groups}}. Create a key in those groups on the Keys page to use their models.',
                  { groups: missingGroups.join('、') }
                )}
              </p>
            ) : null}
            <iframe
              ref={iframeRef}
              src={storageReady ? frameSrc : undefined}
              title={t('Infinite Canvas')}
              className='h-full w-full border-none'
              // 画布与本站同源，宿主页面要读 contentWindow 注入渠道配置，缺 allow-same-origin 会跨域。
              // eslint-disable-next-line react/iframe-missing-sandbox
              sandbox='allow-scripts allow-same-origin allow-forms allow-popups'
              onLoad={() => setFrameReady(true)}
            />
          </>
        )}
      </div>
    </PublicLayout>
  )
}
