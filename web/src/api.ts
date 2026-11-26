import { ref } from 'vue'
import type { Identity, Page } from './types'
import { t, i18n } from './i18n'

declare global {
  interface Window {
    __ZENTROLA_CONFIG__?: { apiBaseUrl?: string; gatewayBaseUrl?: string }
  }
}

// 将身份信息与 Token 一起保存；受保护接口仍在服务端校验登录状态。
export const sessionKey = 'zentrola.admin.session'
type Session = { token: string; expiresAt: string; identity?: Identity }
const token = ref('')
export const identity = ref<Identity | null>(null)
export const sessionExpired = ref(false)
let generation = 0
let expiry: ReturnType<typeof setTimeout> | undefined
const pending = new Set<AbortController>()
const apiBaseUrl = (
  window.__ZENTROLA_CONFIG__?.apiBaseUrl ||
  import.meta.env.VITE_API_BASE_URL ||
  ''
)
  .trim()
  .replace(/\/+$/, '')
export const gatewayBaseUrl = (
  window.__ZENTROLA_CONFIG__?.gatewayBaseUrl ||
  import.meta.env.VITE_GATEWAY_BASE_URL ||
  apiBaseUrl ||
  (import.meta.env.DEV ? 'http://127.0.0.1:9527' : window.location.origin)
)
  .trim()
  .replace(/\/+$/, '')
export function clearSession(expired = false, removeStored = true) {
  generation++
  token.value = ''
  identity.value = null
  sessionExpired.value = expired
  clearTimeout(expiry)
  for (const controller of pending) controller.abort()
  pending.clear()
  if (removeStored) {
    try {
      localStorage.removeItem(sessionKey)
    } catch {
      // 浏览器禁用存储时仍可清理当前页面会话。
    }
  }
}

function validSession(value: unknown): value is Session {
  if (!value || typeof value !== 'object') return false
  const session = value as Partial<Session>
  return (
    typeof session.token === 'string' &&
    session.token.length > 0 &&
    typeof session.expiresAt === 'string' &&
    Number.isFinite(Date.parse(session.expiresAt))
  )
}

function validIdentity(value: unknown): value is Identity {
  if (!value || typeof value !== 'object') return false
  const user = value as Partial<Identity>
  return (
    typeof user.id === 'string' &&
    user.id.length > 0 &&
    typeof user.username === 'string' &&
    user.username.length > 0 &&
    typeof user.displayName === 'string'
  )
}

function scheduleExpiry(session: Session) {
  clearTimeout(expiry)
  const remaining = Date.parse(session.expiresAt) - Date.now()
  if (remaining <= 0) {
    clearSession(true)
    return false
  }
  expiry = setTimeout(() => scheduleExpiry(session), Math.min(remaining, 2147483647))
  return true
}

export async function restoreSession() {
  let stored: string | null
  try {
    stored = localStorage.getItem(sessionKey)
  } catch {
    return
  }
  if (!stored) return
  let session: unknown
  try {
    session = JSON.parse(stored)
  } catch {
    clearSession()
    return
  }
  if (!validSession(session)) {
    clearSession()
    return
  }
  if (!scheduleExpiry(session)) return
  token.value = session.token
  if (validIdentity(session.identity)) {
    identity.value = session.identity
    sessionExpired.value = false
    return
  }
  try {
    const current = await api<Identity>('/me')
    if (!validIdentity(current)) throw new ApiError('UNKNOWN')
    identity.value = current
    sessionExpired.value = false
    try {
      localStorage.setItem(sessionKey, JSON.stringify({ ...session, identity: current }))
    } catch {
      // 旧会话仍可在当前页面使用。
    }
  } catch (error) {
    // 401 已由 api 清理；网络错误保留凭证，交给页面显示重试。
    if (error instanceof ApiError && error.code === 'UNAUTHENTICATED') return
    throw error
  }
}
export class ApiError extends Error {
  constructor(
    public code: string,
    public requestId = '',
    public retryAfterSeconds = 0,
    public field = '',
  ) {
    super(code)
  }
}

type ApiEnvelope = {
  code?: string
  requestId?: string
  data?: unknown
}

function responseErrorCode(status: number) {
  if (status === 401) return 'UNAUTHENTICATED'
  if (status === 408 || status === 504) return 'TIMEOUT'
  if (status >= 500) return 'SERVICE_UNAVAILABLE'
  return 'UNKNOWN'
}

async function readEnvelope(response: Response): Promise<ApiEnvelope | null> {
  const contentType = response.headers.get('Content-Type')?.toLowerCase() ?? ''
  if (!contentType.includes('application/json') && !contentType.includes('+json')) return null
  try {
    const value: unknown = await response.json()
    return value && typeof value === 'object' && !Array.isArray(value)
      ? (value as ApiEnvelope)
      : null
  } catch {
    return null
  }
}

function errorDetails(data: unknown) {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return {}
  const details = data as { retryAfterSeconds?: unknown; field?: unknown }
  return {
    retryAfterSeconds:
      typeof details.retryAfterSeconds === 'number' &&
      Number.isFinite(details.retryAfterSeconds) &&
      details.retryAfterSeconds > 0
        ? Math.ceil(details.retryAfterSeconds)
        : 0,
    field: typeof details.field === 'string' ? details.field : '',
  }
}
export type RequestOptions = {
  // 调用方取消请求时传入；取消后抛出 ABORTED，调用方应按版本号忽略结果。
  signal?: AbortSignal
  timeoutMs?: number
}
const defaultTimeoutMs = 25000

export function isAbortError(error: unknown) {
  return error instanceof ApiError && error.code === 'ABORTED'
}

function followSignal(controller: AbortController, signal?: AbortSignal) {
  if (!signal) return () => {}
  const abort = () => controller.abort('aborted')
  if (signal.aborted) abort()
  else signal.addEventListener('abort', abort, { once: true })
  return () => signal.removeEventListener('abort', abort)
}

function requestFailure(controller: AbortController) {
  const reason = controller.signal.reason
  return new ApiError(
    reason === 'timeout' ? 'TIMEOUT' : reason === 'aborted' ? 'ABORTED' : 'NETWORK',
  )
}

export function errorText(error: unknown) {
  const code = error instanceof ApiError ? error.code : 'UNKNOWN'
  const key = i18n.global.te(`errors.${code}`) ? `errors.${code}` : 'errors.UNKNOWN'
  const text = t(key, {
    field: error instanceof ApiError && error.field ? error.field : '-',
  })
  return text
}
export async function api<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  options: RequestOptions = {},
): Promise<T> {
  const controller = new AbortController()
  pending.add(controller)
  const epoch = generation
  const unfollow = followSignal(controller, options.signal)
  const timeout = setTimeout(
    () => controller.abort('timeout'),
    options.timeoutMs ?? defaultTimeoutMs,
  )
  try {
    const response = await fetch(`${apiBaseUrl}/api/v1${path}`, {
      method,
      signal: controller.signal,
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      headers: {
        ...(token.value ? { Authorization: `Bearer ${token.value}` } : {}),
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    const data = await readEnvelope(response)
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (controller.signal.aborted) throw requestFailure(controller)
    if (response.status === 204 && response.ok) return undefined as T
    if (!data || !response.ok || data.code !== 'OK') {
      if (response.status === 401 && token.value) clearSession(true)
      const details = errorDetails(data?.data)
      throw new ApiError(
        data?.code || responseErrorCode(response.status),
        data?.requestId || response.headers.get('X-Request-ID') || '',
        details.retryAfterSeconds,
        details.field,
      )
    }
    return data.data as T
  } catch (error) {
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (error instanceof ApiError) throw error
    throw requestFailure(controller)
  } finally {
    clearTimeout(timeout)
    unfollow()
    pending.delete(controller)
  }
}

// 以 multipart/form-data 提交表单（如上传文件）；浏览器自动生成 boundary，不能手动设置 Content-Type。
export async function upload<T>(
  path: string,
  form: FormData,
  options: RequestOptions = {},
): Promise<T> {
  const controller = new AbortController()
  pending.add(controller)
  const epoch = generation
  const unfollow = followSignal(controller, options.signal)
  const timeout = setTimeout(
    () => controller.abort('timeout'),
    options.timeoutMs ?? defaultTimeoutMs,
  )
  try {
    const response = await fetch(`${apiBaseUrl}/api/v1${path}`, {
      method: 'POST',
      signal: controller.signal,
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      headers: token.value ? { Authorization: `Bearer ${token.value}` } : {},
      body: form,
    })
    const data = await readEnvelope(response)
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (controller.signal.aborted) throw requestFailure(controller)
    if (!data || !response.ok || data.code !== 'OK') {
      if (response.status === 401 && token.value) clearSession(true)
      const details = errorDetails(data?.data)
      throw new ApiError(
        data?.code || responseErrorCode(response.status),
        data?.requestId || response.headers.get('X-Request-ID') || '',
        details.retryAfterSeconds,
        details.field,
      )
    }
    return data.data as T
  } catch (error) {
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (error instanceof ApiError) throw error
    throw requestFailure(controller)
  } finally {
    clearTimeout(timeout)
    unfollow()
    pending.delete(controller)
  }
}

export async function download(path: string, options: RequestOptions = {}): Promise<Blob> {
  const controller = new AbortController()
  pending.add(controller)
  const epoch = generation
  const unfollow = followSignal(controller, options.signal)
  const timeout = setTimeout(
    () => controller.abort('timeout'),
    options.timeoutMs ?? defaultTimeoutMs,
  )
  try {
    const response = await fetch(`${apiBaseUrl}/api/v1${path}`, {
      signal: controller.signal,
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      headers: {
        ...(token.value ? { Authorization: `Bearer ${token.value}` } : {}),
        'Accept-Language': i18n.global.locale.value,
      },
    })
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (!response.ok) {
      const data = await readEnvelope(response)
      if (response.status === 401 && token.value) clearSession(true)
      const details = errorDetails(data?.data)
      throw new ApiError(
        data?.code || responseErrorCode(response.status),
        data?.requestId || response.headers.get('X-Request-ID') || '',
        details.retryAfterSeconds,
        details.field,
      )
    }
    return await response.blob()
  } catch (error) {
    if (epoch !== generation) throw new ApiError('UNAUTHENTICATED')
    if (error instanceof ApiError) throw error
    throw requestFailure(controller)
  } finally {
    clearTimeout(timeout)
    unfollow()
    pending.delete(controller)
  }
}
export async function login(username: string, password: string) {
  clearSession()
  const result = await api<Session>('/auth/login', 'POST', {
    username,
    password,
  })
  if (!validSession(result)) throw new ApiError('UNKNOWN')
  if (!scheduleExpiry(result)) throw new ApiError('UNAUTHENTICATED')
  token.value = result.token
  try {
    const current = await api<Identity>('/me')
    if (!validIdentity(current)) throw new ApiError('UNKNOWN')
    identity.value = current
  } catch (error) {
    clearSession()
    throw error
  }
  sessionExpired.value = false
  try {
    localStorage.setItem(
      sessionKey,
      JSON.stringify({
        token: result.token,
        expiresAt: result.expiresAt,
        identity: identity.value,
      }),
    )
  } catch {
    // 存储不可用时降级为当前页面会话，不阻断登录。
  }
}
export async function logout() {
  try {
    await api('/auth/logout', 'POST')
  } finally {
    clearSession()
  }
}
export type AllOptions = {
  signal?: AbortSignal
  // 逐页读取的最大页数，防止异常游标或超大列表无限拉取。
  maxPages?: number
}
const allPageSize = 100
const defaultMaxPages = 100

export async function all<T>(path: string, options: AllOptions = {}): Promise<T[]> {
  const maxPages = options.maxPages ?? defaultMaxPages
  const items: T[] = []
  const cursors = new Set<string>()
  let after: string | null = null
  let pages = 0
  do {
    if (options.signal?.aborted) throw new ApiError('ABORTED')
    if (pages >= maxPages) throw new ApiError('LIST_TOO_LARGE')
    const url = new URL(path, 'http://zentrola.local')
    url.searchParams.set('limit', String(allPageSize))
    if (after) url.searchParams.set('after', after)
    else url.searchParams.delete('after')
    const page: Page<T> = await api(`${url.pathname}?${url.searchParams}`, 'GET', undefined, {
      signal: options.signal,
    })
    pages++
    items.push(...page.items)
    if (page.nextCursor && cursors.has(page.nextCursor)) throw new ApiError('UNKNOWN')
    if (page.nextCursor) cursors.add(page.nextCursor)
    after = page.nextCursor
  } while (after)
  return items
}
