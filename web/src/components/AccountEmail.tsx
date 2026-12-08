import { Mail } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { useAuth } from '../context/AuthContext'
import { useUI } from '../context/UIContext'
import { api } from '../lib/api'
import { getErrorMessage } from '../lib/errors'
import { EmailVerificationFields, useEmailVerification } from './EmailVerificationFields'

export function AccountEmail({ token }: { token: string }) {
  const { user, refreshUser, isCurrentSession, handleSessionError } = useAuth()
  const { openAuth, notify } = useUI()
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const verification = useEmailVerification(open ? token : '')

  async function send() {
    setError('')
    if (!password) {
      setError('请先填写当前密码')
      return
    }
    await verification.send(async (email, request_id) => {
      try {
        return await api.sendBindingCode(token, { current_password: password, email, request_id })
      } catch (sendError) {
        if (handleSessionError(sendError, token)) openAuth('login')
        throw sendError
      }
    })
  }

  async function bind(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!verification.proof || verification.sending || submitting) return
    setSubmitting(true)
    setError('')
    try {
      await api.bindEmail(token, verification.proof)
      if (!isCurrentSession(token)) return
      verification.forgetChallenge()
      setPassword('')
      setOpen(false)
      setConfirmed(true)
      verification.setEmail('')
      notify('success', '邮箱已绑定')
      await refreshUser()
    } catch (bindError) {
      if (!isCurrentSession(token)) return
      if (handleSessionError(bindError, token)) openAuth('login')
      else setError(getErrorMessage(bindError))
    } finally {
      if (isCurrentSession(token)) setSubmitting(false)
    }
  }

  if (user?.email_verified || confirmed) {
    return (
      <>
        <p>已绑定邮箱{user?.masked_email && ` · ${user.masked_email}`}</p>
        {error && <p role="alert" className="form-error">资料刷新失败，请刷新页面。</p>}
      </>
    )
  }

  return (
    <>
      <p>未绑定邮箱（可选）。邮箱找回密码功能上线后，仅已绑定的邮箱可用于找回密码。</p>
      {open ? (
        <form onSubmit={bind}>
          <div className="field">
            <label htmlFor="bind-current-password">当前密码</label>
            <input id="bind-current-password" type="password" autoComplete="current-password"
              value={password} disabled={submitting} onChange={(event) => setPassword(event.target.value)} />
          </div>
          <EmailVerificationFields verification={verification} onSend={() => void send()} disabled={submitting} />
          {error && <p className="form-error" role="alert">{error}</p>}
          <div className="form-actions">
            <button type="button" className="button button--soft" disabled={submitting}
              onClick={() => { setOpen(false); setPassword(''); verification.setEmail(''); setError('') }}>取消</button>
            <button type="submit" className="button button--dark" disabled={!verification.proof || verification.sending || submitting}>
              {submitting ? '绑定中…' : '确认绑定'}
            </button>
          </div>
        </form>
      ) : (
        <button className="button button--soft button--wide" type="button" onClick={() => setOpen(true)}>
          <Mail size={16} aria-hidden="true" />绑定邮箱
        </button>
      )}
    </>
  )
}
