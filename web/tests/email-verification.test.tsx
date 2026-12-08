import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { AuthDialog } from '../src/components/AuthDialog'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider, useUI } from '../src/context/UIContext'
import { api, ApiError, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { MePage } from '../src/pages/MePage'
import { USER_STATUS, type Account, type EmailCodeResult } from '../src/types'

const owner: Account = {
  id: 5, username: 'river', nickname: '', is_admin: false, status: USER_STATUS.MUTED,
  create_time: '2026-12-08T00:00:00Z', update_time: '2026-12-08T00:00:00Z',
  introduction: '', avatar_url: '', email_verified: false,
}

afterEach(() => sessionStorage.clear())

function setField(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function AuthEntry() {
  const { openAuth } = useUI()
  return <><button onClick={() => openAuth('register')}>打开注册</button><AuthDialog /></>
}

function startRegistration() {
  render(<AuthProvider><UIProvider><AuthEntry /></UIProvider></AuthProvider>)
  fireEvent.click(screen.getByText('打开注册'))
  setField(/用户名/, 'writer')
  setField(/邀请码/, 'ABC123')
  setField(/密码/, 'test-password')
}

function startAccount() {
  localStorage.setItem(TOKEN_STORAGE_KEY, 'owner')
  vi.spyOn(api, 'listMyPosts').mockResolvedValue({ list: [], pageNo: 1, pageSize: 10, hasMore: false })
  return render(<MemoryRouter><AuthProvider><UIProvider><MePage /></UIProvider></AuthProvider></MemoryRouter>)
}

it('registers with just an invitation and credentials, then signs in', async () => {
  const register = vi.spyOn(api, 'register').mockResolvedValue({ message: 'ok', requestId: 'r' })
  const login = vi.spyOn(api, 'login').mockResolvedValue({ token: 'new' })
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: owner })
  startRegistration()
  expect(screen.queryByLabelText('邮箱')).toBeNull()
  expect(screen.queryByLabelText('邮箱验证码')).toBeNull()
  expect(screen.queryByRole('button', { name: '发送验证码' })).toBeNull()
  fireEvent.click(screen.getByText('注册并进入'))
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  expect(register).toHaveBeenCalledWith({
    username: 'writer', password: 'test-password', invite_code: 'ABC123', nickname: undefined,
  })
  expect(login).toHaveBeenCalledWith({ username: 'writer', password: 'test-password' })
  expect(localStorage.getItem(TOKEN_STORAGE_KEY)).toBe('new')
})

it('reuses the binding request after a lost response', async () => {
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: owner })
  const send = vi.spyOn(api, 'sendBindingCode')
    .mockRejectedValueOnce(new ApiError('网络连接失败', { status: 0, code: -1, requestId: 'http-1' }))
    .mockResolvedValue({ verification_id: 'v-1', retry_after: 60 })
  startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('当前密码', 'current-test-password')
  setField('邮箱', 'broken-address')
  fireEvent.click(screen.getByText('发送验证码'))
  expect(send).not.toHaveBeenCalled()
  setField('邮箱', 'Reader+test@Example.com')
  fireEvent.click(screen.getByText('发送验证码'))
  await screen.findByText('网络连接失败')
  fireEvent.click(screen.getByText('发送验证码'))
  const wait = await screen.findByRole('button', { name: /秒后重发/ })
  expect((wait as HTMLButtonElement).disabled).toBe(true)
  expect(send.mock.calls[0]).toEqual(send.mock.calls[1])
  expect(send.mock.calls[0][1].email).toBe('reader+test@example.com')
})

it('discards a stale binding challenge when the email changes', async () => {
  let finish!: (result: EmailCodeResult) => void
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: owner })
  vi.spyOn(api, 'sendBindingCode')
    .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
    .mockResolvedValue({ verification_id: 'new-proof', retry_after: 60 })
  startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('当前密码', 'current-test-password')
  setField('邮箱', 'first@example.com')
  fireEvent.click(screen.getByText('发送验证码'))
  setField('邮箱', 'second@example.com')
  await act(async () => finish({ verification_id: 'old-proof', retry_after: 60 }))
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).disabled).toBe(true)
  fireEvent.click(screen.getByText('发送验证码'))
  await screen.findByRole('button', { name: /秒后重发/ })
  setField('邮箱验证码', '111111')
  setField('邮箱', 'other@example.com')
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).value).toBe('')
  expect((screen.getByText('确认绑定') as HTMLButtonElement).disabled).toBe(true)
})

it('recovers the binding receipt only for the same mailbox in the same session', async () => {
  vi.stubGlobal('crypto', (await vi.importActual<{ webcrypto: Crypto }>('node:crypto')).webcrypto)
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: owner })
  const send = vi.spyOn(api, 'sendBindingCode').mockResolvedValue({ verification_id: 'v-refresh', retry_after: 60 })
  const original = startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('当前密码', 'current-test-password')
  setField('邮箱', 'reader@example.com')
  fireEvent.click(screen.getByText('发送验证码'))
  await waitFor(() => expect(sessionStorage.getItem('my-bbs.email-challenge.bind')).toContain('v-refresh'))
  setField('邮箱验证码', '004321')
  const persisted = sessionStorage.getItem('my-bbs.email-challenge.bind')!
  for (const secret of ['example.com', 'owner', 'current-test-password', '004321']) expect(persisted).not.toContain(secret)
  original.unmount()
  startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('邮箱', 'reader@example.com')
  await screen.findByRole('button', { name: /秒后重发/ })
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).value).toBe('')
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).disabled).toBe(false)
  setField('邮箱', 'other@example.com')
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).disabled).toBe(true)
  expect(send).toHaveBeenCalledTimes(1)
})

it('allows a muted account to bind with the last valid code after a throttled resend', async () => {
  vi.spyOn(api, 'getMe').mockResolvedValueOnce({ user: owner })
    .mockResolvedValue({ user: { ...owner, email_verified: true, masked_email: 'r***@example.com' } })
  const send = vi.spyOn(api, 'sendBindingCode')
    .mockResolvedValueOnce({ verification_id: 'v-bind', retry_after: 0 })
    .mockRejectedValue(new ApiError('已达发送上限', { code: 42900, status: 429, requestId: 'http-2', retryAfter: 23 }))
  const bind = vi.spyOn(api, 'bindEmail').mockResolvedValue({ message: 'ok', requestId: 'bind' })
  startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('当前密码', 'current-test-password')
  setField('邮箱', 'reader@example.com')
  fireEvent.click(screen.getByText('发送验证码'))
  await screen.findByText('重新发送')
  setField('邮箱验证码', '000001')
  fireEvent.click(screen.getByText('重新发送'))
  await screen.findByText('已达发送上限')
  expect(screen.getByText('23 秒后重发')).toBeTruthy()
  expect(send.mock.calls[0][1].request_id).not.toBe(send.mock.calls[1][1].request_id)
  fireEvent.click(screen.getByText('确认绑定'))
  await screen.findByText(/已绑定邮箱.*r\*\*\*@example.com/)
  expect(bind).toHaveBeenCalledWith('owner', { email: 'reader@example.com', email_code: '000001', verification_id: 'v-bind' })
  expect(screen.queryByLabelText('当前密码')).toBeNull()
})

it('drops the old account password, code and late send responses after switching sessions', async () => {
  vi.spyOn(api, 'getMe').mockImplementation(async (token) => ({
    user: token === 'owner' ? owner : { ...owner, id: 8, username: 'next' },
  }))
  let finish!: (result: EmailCodeResult) => void
  vi.spyOn(api, 'sendBindingCode').mockImplementation(() => new Promise((resolve) => { finish = resolve }))
  startAccount()
  fireEvent.click(await screen.findByText('绑定邮箱'))
  setField('当前密码', 'old-password')
  setField('邮箱', 'before@example.com')
  fireEvent.click(screen.getByText('发送验证码'))
  await act(async () => {
    localStorage.setItem(TOKEN_STORAGE_KEY, 'second')
    window.dispatchEvent(new StorageEvent('storage', { storageArea: localStorage, key: TOKEN_STORAGE_KEY }))
  })
  fireEvent.click(await screen.findByText('绑定邮箱'))
  await act(async () => finish({ verification_id: 'stale', retry_after: 60 }))
  expect((screen.getByLabelText('邮箱') as HTMLInputElement).value).toBe('')
  expect((screen.getByLabelText('当前密码') as HTMLInputElement).value).toBe('')
  expect((screen.getByLabelText('邮箱验证码') as HTMLInputElement).disabled).toBe(true)
})
