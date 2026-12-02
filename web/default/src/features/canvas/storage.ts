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
/** 画布自己的浏览器存储命名空间就是登录用户 ID。 */
export function canvasStorageNamespace(userId: number | undefined): string {
  return userId && Number.isFinite(userId) && userId > 0
    ? String(Math.trunc(userId))
    : ''
}

/**
 * 画布地址。
 *
 * 画布把作品、渠道和渠道里的密钥存在浏览器本地，而这些存储是按站点而不是按账号
 * 隔离的：同一浏览器换账号登录就会看到上一个人的作品，还能读出他渠道里的 API Key。
 * 所以把用户 ID 作为命名空间传进去（画布按 `?ns=` 拼存储键），让每个账号用自己的那份存储。
 */
export function canvasFrameSrc(
  userId: number | undefined,
  cacheBuster: number
): string {
  const params = new URLSearchParams()
  const namespace = canvasStorageNamespace(userId)
  if (namespace) params.set('ns', namespace)
  params.set('v', String(cacheBuster))
  return `/canvas-app/?${params.toString()}`
}

const LEGACY_DATABASES = [
  'infinite-canvas-v1',
  'infinite-canvas-v1-plugins',
  'infinite-canvas-v1-plugin-files',
]

const LEGACY_PURGED_FLAG = 'canvas:legacy-storage-purged'

/**
 * 清掉改造前的共享存储。
 *
 * 命名空间上线前，所有账号共用一份存储，渠道里的密钥（含管理员的）就留在这里面，
 * 任何登录本站的人在同一个浏览器里都能读到。清一次即可，之后每个账号写自己的库。
 */
export function purgeLegacyCanvasStorage(): void {
  try {
    if (window.localStorage.getItem(LEGACY_PURGED_FLAG)) return
    window.localStorage.setItem(LEGACY_PURGED_FLAG, '1')
    for (const name of LEGACY_DATABASES) {
      window.indexedDB?.deleteDatabase(name)
    }
    // 只删没有 @<账号> 后缀的老键，带命名空间的属于具体账号，不能动。
    for (const key of Object.keys(window.localStorage)) {
      if (
        !key.includes('infinite-canvas') &&
        !key.includes('canvas-image-toolbar')
      ) {
        continue
      }
      if (!key.includes('@')) window.localStorage.removeItem(key)
    }
  } catch {
    // 存储不可用（隐私模式等）时画布本来也存不下东西，跳过即可。
  }
}
