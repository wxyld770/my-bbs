import { useEffect, useRef, useState, type FormEvent } from 'react'
import { api, ApiError, createRequestId } from '../lib/api'
import { getErrorMessage } from '../lib/errors'

interface Props {
  initialUsername: string
  onBusy: (busy: boolean) => void
  onBack: () => void
  onSuccess: (username: string) => void
}

export function PasswordRecoveryForm({ initialUsername, onBusy, onBack, onSuccess }: Props) {
  const [username, setUsername] = useState(initialUsername)
  const [email, setEmail] = useState('')
  const [enterCode, setEnterCode] = useState(false)
  const [requested, setRequested] = useState(false)
  const [code, setCode] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [retryAt, setRetryAt] = useState(0)
  const [now, setNow] = useState(Date.now)
  const remaining = Math.max(0, Math.ceil((retryAt - now) / 1000))
  const retry = useRef<{ id: string; until: number } | null>(null)
  const pending = useRef<AbortController | null>(null)
  const cleanUsername = username.trim()
  const cleanEmail = email.trim().toLowerCase()

  useEffect(() => () => {
    pending.current?.abort()
    onBusy(false)
  }, [onBusy])
  useEffect(() => {
    if (!retryAt) return
    const timer = window.setInterval(() => {
      const time = Date.now()
      setNow(time)
      if (time >= retryAt) setRetryAt(0)
    }, 250)
    return () => window.clearInterval(timer)
  }, [retryAt])

  function clearChallenge() {
    setCode('')
    setPassword('')
    setRequested(false)
    setRetryAt(0)
    setError('')
    retry.current = null
  }

  function cooldown(seconds: number) {
    const time = Date.now()
    setNow(time)
    setRetryAt(time + seconds * 1000)
  }

  async function submit(action: 'send' | 'confirm') {
    if (pending.current || (action === 'send' && Date.now() < retryAt)) return
    if (Array.from(cleanUsername).length < 3 || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(cleanEmail)) {
      setError('请输入用户名和已绑定的邮箱')
      return
    }
    if (action === 'confirm') {
      if (!/^\d{6}$/.test(code)) {
        setError('请输入邮件中的 6 位验证码')
        return
      }
      const length = Array.from(password).length
      if (length < 6 || length > 64 || new TextEncoder().encode(password).length > 72) {
        setError('新密码须为 6–64 个字符，UTF-8 编码后最多 72 字节')
        return
      }
    }

    const controller = new AbortController()
    pending.current = controller
    setBusy(true)
    onBusy(true)
    setError('')
    try {
      const account = { username: cleanUsername, email: cleanEmail }
      if (action === 'send') {
        if (!retry.current || Date.now() >= retry.current.until) {
          retry.current = { id: createRequestId(), until: Date.now() + 5 * 60_000 }
        }
        await api.requestRecoveryCode({ ...account, request_id: retry.current.id }, controller.signal)
        if (controller.signal.aborted) return
        retry.current = null
        setRequested(true)
        setEnterCode(true)
        cooldown(60)
      } else {
        await api.confirmRecovery({ ...account, email_code: code, new_password: password }, controller.signal)
        if (!controller.signal.aborted) onSuccess(cleanUsername)
      }
    } catch (cause) {
      if (controller.signal.aborted) return
      if (action === 'send' && cause instanceof ApiError) {
        if (!cause.isNetworkError && !cause.isTimeoutError) retry.current = null
        if (cause.retryAfter) cooldown(cause.retryAfter)
      }
      setError(getErrorMessage(cause))
    } finally {
      if (!controller.signal.aborted) {
        pending.current = null
        setBusy(false)
        onBusy(false)
      }
    }
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    void submit(enterCode ? 'confirm' : 'send')
  }

  return (
    <form onSubmit={onSubmit}>
      <div className="field">
        <label htmlFor="recovery-username">用户名</label>
        <input id="recovery-username" autoComplete="username" value={username} disabled={busy} required
          maxLength={64} onChange={(event) => { setUsername(event.target.value); clearChallenge() }} autoFocus />
      </div>
      <div className="field">
        <label htmlFor="recovery-email">已绑定的邮箱</label>
        <input id="recovery-email" type="email" autoComplete="email" value={email} disabled={busy} required
          maxLength={254} onChange={(event) => { setEmail(event.target.value); clearChallenge() }} />
      </div>
      {requested && <p className="field-help" role="status">如果信息匹配，验证码将发送到已绑定邮箱，5 分钟内有效。</p>}
      {enterCode && <>
        <div className="field">
          <label htmlFor="recovery-code">找回验证码</label>
          <div className="email-code-row">
            <input id="recovery-code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}"
              placeholder="6 位数字" maxLength={6} value={code} required disabled={busy}
              onChange={(event) => setCode(event.target.value)} />
            <button type="button" className="button button--soft button--small" disabled={busy || remaining > 0}
              onClick={() => void submit('send')}>{remaining ? `${remaining} 秒后重发` : '重新获取'}</button>
          </div>
        </div>
        <div className="field">
          <label htmlFor="recovery-password">新密码 <span>6–64 字符</span></label>
          <input id="recovery-password" type="password" autoComplete="new-password" value={password}
            disabled={busy} required onChange={(event) => setPassword(event.target.value)} />
        </div>
      </>}
      {error && <p className="form-error" role="alert">{error}</p>}
      <div className="form-actions">
        <button className="button button--dark button--wide" type="submit"
          disabled={busy || (!enterCode && remaining > 0)}>
          {busy ? '请稍候…' : enterCode ? '确认重置密码' : remaining ? `${remaining} 秒后重发` : '获取验证码'}
        </button>
      </div>
      <div className="form-actions">
        {!enterCode && <button className="text-button" type="button" disabled={busy}
          onClick={() => { setEnterCode(true); setError('') }}>已有验证码</button>}
        <button className="text-button" type="button" disabled={busy} onClick={onBack}>返回登录</button>
      </div>
    </form>
  )
}
