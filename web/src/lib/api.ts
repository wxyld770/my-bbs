import { invalidateRecentPosts, readRecentPost } from './recentPosts'
import type {
  Account,
  ApiEnvelope,
  ApiMessage,
  ApiResponse,
  ChangePasswordRequest,
  Comment,
  CommentContext,
  CreateCommentRequest,
  CreateMessageRequest,
  CreatePostRequest,
  EmailCodeResult,
  EmailProof,
  HotPostData,
  InvitationData,
  LikeData,
  LoginData,
  LoginRequest,
  PageData,
  PageQuery,
  PinPostData,
  PostPinDuration,
  PostDetail,
  PostListItem,
  PostVisibility,
  RegisterRequest,
  ReplyNotificationPage,
  SearchData,
  SearchQuery,
  SiteMessage,
  UpdatePostRequest,
  UpdateAvatarRequest,
  UpdateProfileRequest,
  UserProfileData,
} from '../types'

export const API_BASE_PATH = '/api'
export const TOKEN_STORAGE_KEY = 'my-bbs.token'
export const REQUEST_ID_HEADER = 'X-Request-ID'
export const DEFAULT_API_TIMEOUT_MS = 20_000

const API_ERROR_CODE = {
  NETWORK: -1,
  RESPONSE: -2,
  CANCELLED: -3,
  TIMEOUT: -4,
} as const

const SESSION_AUTH_CODES = new Set([40100, 40101, 40102, 40103, 40104])

export type AuthFailureReason =
  | 'unauthorized'
  | 'invalid'
  | 'expired'
  | 'missing'
  | 'malformed'

export type QueryValue = string | number | boolean | null | undefined

export interface ApiRequestOptions
  extends Omit<RequestInit, 'body' | 'headers' | 'method'> {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'
  body?: unknown
  token?: string | null
  query?: Record<string, QueryValue>
  headers?: HeadersInit
  /** Override the shared request timeout. Primarily useful for long-running endpoints. */
  timeoutMs?: number
  /** Reject a code=0 response when its data field is absent. */
  requireData?: boolean
}

interface ApiErrorOptions {
  status: number
  code: number
  requestId: string
  retryAfter?: number
  cause?: unknown
}

/** A public, serializable representation of an HTTP/API failure. */
export class ApiError extends Error {
  readonly status: number
  readonly code: number
  readonly requestId: string
  readonly retryAfter?: number

  constructor(message: string, options: ApiErrorOptions) {
    super(message, options.cause === undefined ? undefined : { cause: options.cause })
    this.name = 'ApiError'
    this.status = options.status
    this.code = options.code
    this.requestId = options.requestId
    this.retryAfter = options.retryAfter
  }

  get isNetworkError(): boolean {
    return this.status === 0 && this.code === API_ERROR_CODE.NETWORK
  }

  get isTimeoutError(): boolean {
    return this.status === 0 && this.code === API_ERROR_CODE.TIMEOUT
  }

  get isCancelledError(): boolean {
    return this.status === 0 && this.code === API_ERROR_CODE.CANCELLED
  }

  get isSessionAuthError(): boolean {
    return isSessionAuthError(this)
  }
}

export const tokenStore = {
  get(): string | null {
    try {
      return globalThis.localStorage?.getItem(TOKEN_STORAGE_KEY) ?? null
    } catch {
      return null
    }
  },

  set(token: string): void {
    try {
      globalThis.localStorage?.setItem(TOKEN_STORAGE_KEY, token)
    } catch {
      // Storage can be unavailable in privacy mode; callers still own the token.
    }
  },

  clear(expectedToken?: string): void {
    try {
      if (
        expectedToken !== undefined &&
        globalThis.localStorage?.getItem(TOKEN_STORAGE_KEY) !== expectedToken
      ) {
        return
      }
      globalThis.localStorage?.removeItem(TOKEN_STORAGE_KEY)
    } catch {
      // Clearing an unavailable store is already the desired effective state.
    }
  },
}

export function isSessionAuthError(error: unknown): error is ApiError {
  return (
    error instanceof ApiError &&
    error.status === 401 &&
    SESSION_AUTH_CODES.has(error.code)
  )
}

/** Login failure 40105 deliberately does not count as an expired session. */
export function shouldClearToken(error: unknown): boolean {
  return isSessionAuthError(error)
}

export function getAuthFailureReason(
  error: unknown,
): AuthFailureReason | null {
  if (!isSessionAuthError(error)) return null

  switch (error.code) {
    case 40101:
      return 'invalid'
    case 40102:
      return 'expired'
    case 40103:
      return 'missing'
    case 40104:
      return 'malformed'
    default:
      return 'unauthorized'
  }
}

/**
 * Low-level JSON-envelope request. The URL is always kept same-origin; callers
 * pass API paths such as `/posts` rather than an absolute server URL.
 */
export async function apiRequest<T>(
  path: string,
  options: ApiRequestOptions = {},
): Promise<ApiResponse<T>> {
  return sendRequest(path, options, (response, requestId) =>
    readApiResponse(response, requestId, options.requireData))
}

async function sendRequest<T>(
  path: string,
  options: ApiRequestOptions,
  readResponse: (response: Response, requestId: string) => Promise<T>,
): Promise<T> {
  const timeoutMs = options.timeoutMs ?? DEFAULT_API_TIMEOUT_MS
  if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) {
    throw new TypeError('请求超时时间必须是正数')
  }

  const requestId = createRequestId()
  const url = buildApiUrl(path, options.query)
  const headers = new Headers(options.headers)
  headers.set('Accept', 'application/json')
  if (!headers.has(REQUEST_ID_HEADER)) {
    headers.set(REQUEST_ID_HEADER, requestId)
  }

  const token = options.token?.trim()
  if (token) headers.set('Authorization', `Bearer ${token}`)

  let body: BodyInit | undefined
  if (options.body !== undefined) {
    headers.set('Content-Type', 'application/json')
    body = JSON.stringify(options.body)
  }

  const requestAbort = createRequestAbort(options.signal, timeoutMs)
  try {
    const {
      body: _body,
      headers: _headers,
      method: _method,
      query: _query,
      requireData: _requireData,
      signal: _signal,
      timeoutMs: _timeoutMs,
      token: _token,
      ...requestInit
    } = options
    const response = await fetch(url, {
      ...requestInit,
      method: options.method ?? 'GET',
      headers,
      body,
      credentials: options.credentials ?? 'same-origin',
      signal: requestAbort.signal,
    })

    const responseRequestId = response.headers.get(REQUEST_ID_HEADER) || requestId
    return await readResponse(response, responseRequestId)
  } catch (cause) {
    if (requestAbort.reason === 'timeout') {
      throw new ApiError('请求超时，请稍后重试', {
        status: 0,
        code: API_ERROR_CODE.TIMEOUT,
        requestId,
        cause,
      })
    }
    if (requestAbort.reason === 'caller') {
      throw new ApiError('请求已取消', {
        status: 0,
        code: API_ERROR_CODE.CANCELLED,
        requestId,
        cause,
      })
    }
    if (cause instanceof ApiError) throw cause
    throw new ApiError('网络连接失败，请稍后重试', {
      status: 0,
      code: API_ERROR_CODE.NETWORK,
      requestId,
      cause,
    })
  } finally {
    requestAbort.cleanup()
  }
}

async function readApiResponse<T>(
  response: Response,
  requestId: string,
  requireData?: boolean,
): Promise<ApiResponse<T>> {
  const envelope = await readEnvelope<T>(response, requestId)
  if (!response.ok || envelope.code !== 0) {
    const retryAfter = Number(response.headers.get('Retry-After'))
    throw new ApiError(envelope.message || defaultHttpMessage(response.status), {
      status: response.status,
      code: envelope.code,
      requestId,
      retryAfter: Number.isSafeInteger(retryAfter) && retryAfter > 0 ? retryAfter : undefined,
    })
  }
  if (requireData && !Object.hasOwn(envelope, 'data')) {
    throw new ApiError('服务器响应缺少 data 字段', {
      status: response.status,
      code: API_ERROR_CODE.RESPONSE,
      requestId,
    })
  }
  return { data: envelope.data as T, message: envelope.message, requestId }
}

async function postMutation<T>(postId: number | undefined, request: Promise<T>): Promise<T> {
  const result = await request
  invalidateRecentPosts(postId)
  return result
}

async function requestData<T>(
  path: string,
  options?: ApiRequestOptions,
): Promise<T> {
  const response = await apiRequest<T>(path, { ...options, requireData: true })
  return response.data
}

async function requestMessage(
  path: string,
  options?: ApiRequestOptions,
): Promise<ApiMessage> {
  const response = await apiRequest<undefined>(path, options)
  return { message: response.message, requestId: response.requestId }
}

function pageQuery(query: PageQuery = {}): Record<string, QueryValue> {
  return { pageNo: query.pageNo, pageSize: query.pageSize }
}

export const api = {
  requestRecoveryCode(input: { username: string; email: string; request_id: string }, signal?: AbortSignal): Promise<ApiMessage> {
    return requestMessage('/password-recovery/code', { method: 'POST', body: input, signal })
  },

  confirmRecovery(input: { username: string; email: string; email_code: string; new_password: string }, signal?: AbortSignal): Promise<ApiMessage> {
    return requestMessage('/password-recovery/confirm', { method: 'POST', body: input, signal })
  },

  sendBindingCode(token: string, input: { current_password: string; email: string; request_id: string }): Promise<EmailCodeResult> {
    return requestData('/user/email/code', { method: 'POST', token, body: input })
  },

  bindEmail(token: string, input: EmailProof): Promise<ApiMessage> {
    return requestMessage('/user/email/bind', { method: 'POST', token, body: input })
  },

  register(input: RegisterRequest): Promise<ApiMessage> {
    return requestMessage('/register', { method: 'POST', body: input })
  },

  login(input: LoginRequest): Promise<LoginData> {
    return requestData('/login', { method: 'POST', body: input })
  },

  logout(token: string): Promise<ApiMessage> {
    return requestMessage('/logout', { method: 'POST', token })
  },

  getMe(token: string): Promise<{ user: Account | null }> {
    return requestData('/user/me', { token })
  },

  getUser(userId: number): Promise<UserProfileData> {
    return requestData(`/users/${encodeId(userId)}`)
  },

  changePassword(
    token: string,
    input: ChangePasswordRequest,
    signal?: AbortSignal,
  ): Promise<ApiMessage> {
    return requestMessage('/user/password', {
      method: 'POST',
      token,
      body: input,
      signal,
    })
  },

  updateProfile(
    token: string,
    input: UpdateProfileRequest,
  ): Promise<ApiMessage> {
    return requestMessage('/user/profile', {
      method: 'POST',
      token,
      body: input,
    })
  },

  updateAvatar(
    token: string,
    input: UpdateAvatarRequest,
  ): Promise<ApiMessage> {
    return requestMessage('/user/avatar', {
      method: 'POST',
      token,
      body: input,
    })
  },

  createInvitation(token: string): Promise<InvitationData> {
    return requestData('/invitations', {
      method: 'POST',
      token,
    })
  },

  muteUser(token: string, userId: number): Promise<ApiMessage> {
    return requestMessage(`/users/${encodeId(userId)}/mute`, {
      method: 'POST',
      token,
    })
  },

  unmuteUser(token: string, userId: number): Promise<ApiMessage> {
    return requestMessage(`/users/${encodeId(userId)}/unmute`, {
      method: 'POST',
      token,
    })
  },

  resetUserPassword(token: string, userId: number): Promise<ApiMessage> {
    return requestMessage(`/users/${encodeId(userId)}/reset-password`, {
      method: 'POST',
      token,
    })
  },

  createMessage(
    token: string,
    input: CreateMessageRequest,
    signal?: AbortSignal,
  ): Promise<ApiMessage> {
    return requestMessage('/messages', {
      method: 'POST',
      token,
      body: input,
      signal,
    })
  },

  listMyMessages(
    token: string,
    query: PageQuery = {},
    signal?: AbortSignal,
  ): Promise<PageData<SiteMessage>> {
    return requestData('/messages', {
      token,
      query: pageQuery(query),
      signal,
    })
  },

  listAdminMessages(
    token: string,
    query: PageQuery = {},
    signal?: AbortSignal,
  ): Promise<PageData<SiteMessage>> {
    return requestData('/admin/messages', {
      token,
      query: pageQuery(query),
      signal,
    })
  },

  listReplyNotifications(
    token: string,
    before?: number,
    signal?: AbortSignal,
  ): Promise<ReplyNotificationPage> {
    return requestData('/notifications/replies', {
      token, query: { before, pageSize: 20 }, signal, cache: 'no-store',
    })
  },

  getReplyUnreadCount(token: string, signal?: AbortSignal): Promise<{ count: number }> {
    return requestData('/notifications/unread-count', { token, signal, cache: 'no-store' })
  },

  markReplyNotificationRead(token: string, id: number, signal?: AbortSignal): Promise<ApiMessage> {
    return requestMessage(`/notifications/${encodeId(id)}/read`, { method: 'PUT', token, signal })
  },

  search(query: SearchQuery, signal?: AbortSignal): Promise<SearchData> {
    return requestData('/search', {
      signal,
      query: {
        q: query.q,
        scope: query.scope,
        pageNo: query.pageNo,
        pageSize: query.pageSize,
      },
    })
  },

  listPosts(query: PageQuery = {}, signal?: AbortSignal): Promise<PageData<PostListItem>> {
    return requestData('/posts', { query: pageQuery(query), signal })
  },

  listHotPosts(): Promise<HotPostData> {
    return requestData('/posts/hot')
  },

  listMyPosts(
    token: string,
    query: PageQuery = {},
    signal?: AbortSignal,
  ): Promise<PageData<PostListItem>> {
    return requestData('/user/posts', {
      method: 'POST',
      token,
      query: pageQuery(query),
      signal,
    })
  },

  listUserPosts(
    userId: number,
    query: PageQuery = {},
  ): Promise<PageData<PostListItem>> {
    return requestData(`/users/${encodeId(userId)}/posts`, {
      query: pageQuery(query),
    })
  },

  getPost(postId: number, token?: string | null): Promise<PostDetail> {
    const path = `/posts/${encodeId(postId)}`
    return readRecentPost(postId, token ?? null, (cached, signal) => sendRequest(path, {
      token,
      signal,
      cache: 'no-store',
      headers: cached ? { 'If-None-Match': cached.etag } : undefined,
    }, async (response, requestId) => {
      const etag = response.headers.get('ETag')
      if (response.status === 304) {
        if (!cached || (etag !== null && etag.replace(/^W\//, '') !== cached.etag.replace(/^W\//, ''))) {
          throw new ApiError('帖子校验响应不匹配', {
            status: 304, code: API_ERROR_CODE.RESPONSE, requestId,
          })
        }
        return { detail: cached.detail, etag: etag ?? cached.etag }
      }
      const { data } = await readApiResponse<PostDetail>(response, requestId, true)
      return { detail: data, etag }
    }))
  },

  createPost(token: string, input: CreatePostRequest): Promise<ApiMessage> {
    return requestMessage('/posts/create', {
      method: 'POST',
      token,
      body: input,
    })
  },

  updatePost(
    token: string,
    postId: number,
    input: UpdatePostRequest,
  ): Promise<ApiMessage> {
    return postMutation(postId, requestMessage(`/posts/update/${encodeId(postId)}`, {
      method: 'POST',
      token,
      body: input,
    }))
  },

  deletePost(token: string, postId: number): Promise<ApiMessage> {
    return postMutation(postId, requestMessage(`/posts/del/${encodeId(postId)}`, {
      method: 'POST',
      token,
    }))
  },

  pinPost(token: string, postId: number, duration: PostPinDuration): Promise<PinPostData> {
    return postMutation(postId, requestData<PinPostData>(`/posts/pin/${encodeId(postId)}/duration`, {
      method: 'POST',
      token,
      body: { duration },
    }))
  },

  unpinPost(token: string, postId: number): Promise<ApiMessage> {
    return postMutation(postId, requestMessage(`/posts/unpin/${encodeId(postId)}`, {
      method: 'POST',
      token,
    }))
  },

  setPostVisibility(
    token: string,
    postId: number,
    visible: PostVisibility,
  ): Promise<ApiMessage> {
    return postMutation(postId, requestMessage(`/posts/visible/${encodeId(postId)}`, {
      method: 'POST',
      token,
      body: { visible },
    }))
  },

  listComments(
    postId: number,
    query: PageQuery = {},
  ): Promise<PageData<Comment>> {
    return requestData(`/posts/${encodeId(postId)}/comments`, {
      query: pageQuery(query),
    })
  },

  getCommentContext(postId: number, query: { commentId: number } | { before: string } | { after: string }): Promise<CommentContext> {
    return requestData(`/posts/${encodeId(postId)}/comments/context`, { query })
  },

  createComment(
    token: string,
    postId: number,
    input: CreateCommentRequest,
  ): Promise<Comment> {
    return postMutation(postId, requestData<Comment>(`/posts/${encodeId(postId)}/comments/create`, {
      method: 'POST',
      token,
      body: input,
    }))
  },

  deleteComment(token: string, commentId: number, postId?: number): Promise<ApiMessage> {
    return postMutation(postId, requestMessage(`/comments/del/${encodeId(commentId)}`, {
      method: 'POST',
      token,
    }))
  },

  likePost(token: string, postId: number): Promise<LikeData> {
    return postMutation(postId, requestData<LikeData>(`/posts/${encodeId(postId)}/like`, {
      method: 'PUT',
      token,
    }))
  },

  unlikePost(token: string, postId: number): Promise<LikeData> {
    return postMutation(postId, requestData<LikeData>(`/posts/${encodeId(postId)}/like`, {
      method: 'DELETE',
      token,
    }))
  },
}

type RequestAbortReason = 'caller' | 'timeout'

interface RequestAbort {
  signal: AbortSignal
  readonly reason: RequestAbortReason | null
  cleanup: () => void
}

function createRequestAbort(
  callerSignal: AbortSignal | null | undefined,
  timeoutMs: number,
): RequestAbort {
  const controller = new AbortController()
  let reason: RequestAbortReason | null = null

  const abort = (nextReason: RequestAbortReason) => {
    if (controller.signal.aborted) return
    reason = nextReason
    controller.abort()
  }
  const handleCallerAbort = () => abort('caller')

  if (callerSignal?.aborted) {
    abort('caller')
  } else {
    callerSignal?.addEventListener('abort', handleCallerAbort, { once: true })
  }

  const timeoutId = globalThis.setTimeout(() => abort('timeout'), timeoutMs)

  return {
    signal: controller.signal,
    get reason() {
      return reason
    },
    cleanup() {
      globalThis.clearTimeout(timeoutId)
      callerSignal?.removeEventListener('abort', handleCallerAbort)
    },
  }
}

function buildApiUrl(
  path: string,
  query?: Record<string, QueryValue>,
): string {
  if (/^[a-z][a-z\d+.-]*:/i.test(path) || path.startsWith('//')) {
    throw new TypeError('apiRequest 只接受相对 API 路径')
  }

  const normalizedPath = path.startsWith(API_BASE_PATH)
    ? path
    : `${API_BASE_PATH}/${path.replace(/^\/+/, '')}`
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value !== undefined && value !== null) search.set(key, String(value))
  }
  const queryString = search.toString()
  return queryString ? `${normalizedPath}?${queryString}` : normalizedPath
}

function encodeId(value: number): string {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new TypeError('资源 ID 必须是正整数')
  }
  return String(value)
}

async function readEnvelope<T>(
  response: Response,
  requestId: string,
): Promise<ApiEnvelope<T>> {
  let value: unknown
  try {
    value = await response.json()
  } catch (cause) {
    throw new ApiError('服务器返回了无法解析的响应', {
      status: response.status,
      code: -2,
      requestId,
      cause,
    })
  }

  if (!isEnvelope<T>(value)) {
    throw new ApiError('服务器响应格式不正确', {
      status: response.status,
      code: -2,
      requestId,
    })
  }
  return value
}

function isEnvelope<T>(value: unknown): value is ApiEnvelope<T> {
  if (typeof value !== 'object' || value === null) return false
  const candidate = value as Record<string, unknown>
  return typeof candidate.code === 'number' && typeof candidate.message === 'string'
}

export function createRequestId(): string {
  try {
    return globalThis.crypto.randomUUID()
  } catch {
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
  }
}

function defaultHttpMessage(status: number): string {
  if (status >= 500) return '服务器暂时不可用，请稍后重试'
  if (status === 404) return '请求的资源不存在'
  return '请求失败，请稍后重试'
}
