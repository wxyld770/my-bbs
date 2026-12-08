import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { ApiError, createRequestId } from '../lib/api'
import { getErrorMessage } from '../lib/errors'
import type { EmailCodeResult, EmailProof } from '../types'

const CODE_LIFETIME = 5 * 60_000

interface StoredChallenge {
  contextHash: string
  verificationId: string
  expiresAt: number
  retryAt: number
}

async function hashContext(context: string, email: string) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(JSON.stringify([context, email])))
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('')
}

export function useEmailVerification(purpose: 'register' | 'bind', context: string) {
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [verificationId, setVerificationId] = useState('')
  const [sending, setSending] = useState(false)
  const [sendError, setSendError] = useState('')
  const normalizedEmail = email.trim().toLowerCase()
  const [retryAt, setRetryAt] = useState(0)
  const [remaining, setRemaining] = useState(0)
  const pending = useRef<string | null>(null)
  const retryRequest = useRef<{ id: string; startedAt: number } | null>(null)
  const storageKey = 'my-bbs.email-challenge.' + purpose

  useLayoutEffect(() => {
    let active = true
    setCode('')
    setVerificationId('')
    setRetryAt(0)
    setRemaining(0)
    setSendError('')
    setSending(false)
    async function restore() {
      try {
        const raw = sessionStorage.getItem(storageKey)
        if (!raw) return
        const entry: StoredChallenge = JSON.parse(raw)
        if (!Number.isFinite(entry.expiresAt) || entry.expiresAt <= Date.now()) {
          sessionStorage.removeItem(storageKey)
          return
        }
        const contextHash = await hashContext(context, normalizedEmail)
        if (!active || pending.current || entry.contextHash !== contextHash || !entry.verificationId
          || sessionStorage.getItem(storageKey) !== raw) return
        setVerificationId(entry.verificationId)
        setRetryAt(entry.retryAt)
        setRemaining(Math.max(0, Math.ceil((entry.retryAt - Date.now()) / 1000)))
      } catch {
        // Verification still works when storage or Web Crypto is unavailable.
      }
    }
    if (context && normalizedEmail) void restore()
    return () => {
      active = false
      pending.current = null
      retryRequest.current = null
    }
  }, [storageKey, context, normalizedEmail])

  useEffect(() => {
    if (!retryAt) return
    const tick = () => {
      const seconds = Math.max(0, Math.ceil((retryAt - Date.now()) / 1000))
      setRemaining(seconds)
      if (seconds === 0) setRetryAt(0)
    }
    const timer = window.setInterval(tick, 250)
    return () => window.clearInterval(timer)
  }, [retryAt])

  function cooldown(seconds: number) {
    setRetryAt(Date.now() + seconds * 1000)
    setRemaining(seconds)
  }

  async function send(request: (email: string, id: string) => Promise<EmailCodeResult>) {
    if (pending.current || Date.now() < retryAt) return
    if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(normalizedEmail)) {
      setSendError('请输入有效的邮箱地址')
      return
    }
    const attempt = retryRequest.current ?? { id: createRequestId(), startedAt: Date.now() }
    const { id } = attempt
    pending.current = id
    retryRequest.current = null
    setSending(true)
    setSendError('')
    try {
      const result = await request(normalizedEmail, id)
      if (pending.current !== id) return
      setVerificationId(result.verification_id)
      setCode('')
      cooldown(result.retry_after)
      try {
        const contextHash = await hashContext(context, normalizedEmail)
        if (pending.current === id) {
          const entry: StoredChallenge = {
            contextHash, verificationId: result.verification_id,
            expiresAt: attempt.startedAt + CODE_LIFETIME, retryAt: Date.now() + result.retry_after * 1000,
          }
          sessionStorage.setItem(storageKey, JSON.stringify(entry))
        }
      } catch {
        // Keep the in-memory receipt available in private browsing.
      }
    } catch (error) {
      if (pending.current !== id) return
      if (error instanceof ApiError) {
        if (error.isTimeoutError || error.isNetworkError) retryRequest.current = attempt
        if (error.retryAfter) cooldown(error.retryAfter)
      }
      setSendError(getErrorMessage(error))
    } finally {
      if (pending.current === id) {
        pending.current = null
        setSending(false)
      }
    }
  }

  function forgetChallenge() {
    try { sessionStorage.removeItem(storageKey) } catch { /* Session storage may be disabled. */ }
  }

  const proof: EmailProof | null = verificationId && /^\d{6}$/.test(code)
    ? { email: normalizedEmail, verification_id: verificationId, email_code: code }
    : null
  return { email, setEmail, code, setCode, verificationId, sending, sendError, remaining, send, proof, forgetChallenge }
}

export function EmailVerificationFields({ verification, onSend, disabled }: {
  verification: ReturnType<typeof useEmailVerification>
  onSend: () => void
  disabled: boolean
}) {
  const id = useId()
  const { email, setEmail, code, setCode, verificationId, sending, sendError, remaining } = verification
  return (
    <>
      <div className="field">
        <label htmlFor={id + '-email'}>邮箱</label>
        <input id={id + '-email'} name="email" type="email" autoComplete="email" maxLength={254}
          value={email} onChange={(event) => setEmail(event.target.value)} disabled={disabled} required />
      </div>
      <div className="field">
        <label htmlFor={id + '-code'}>邮箱验证码</label>
        <div className="email-code-row">
          <input id={id + '-code'} name="email_code" inputMode="numeric" autoComplete="one-time-code"
            placeholder="6 位数字" maxLength={6} pattern="[0-9]{6}" value={code}
            onChange={(event) => setCode(event.target.value)} disabled={disabled || !verificationId} required />
          <button type="button" className="button button--soft button--small" onClick={onSend}
            disabled={disabled || sending || remaining > 0}>
            {sending ? '发送中…' : remaining > 0 ? `${remaining} 秒后重发` : verificationId ? '重新发送' : '发送验证码'}
          </button>
        </div>
      </div>
      {verificationId && <p className="field-help" role="status">验证码已发送，5 分钟内有效。</p>}
      {sendError && <p className="form-error" role="alert">{sendError}</p>}
    </>
  )
}
