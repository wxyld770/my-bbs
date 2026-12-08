import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { AuthDialog } from '../src/components/AuthDialog'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider, useUI } from '../src/context/UIContext'
import { api, ApiError } from '../src/lib/api'

function Entry() {
  const { openAuth } = useUI()
  return <><button onClick={() => openAuth('login')}>打开登录</button><AuthDialog /></>
}

function field(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

function start() {
  render(<AuthProvider><UIProvider><Entry /></UIProvider></AuthProvider>)
  fireEvent.click(screen.getByText('打开登录'))
  field(/用户名/, 'river')
  field(/^密码/, 'private-old-password')
  fireEvent.click(screen.getByRole('button', { name: '忘记密码？' }))
  field('已绑定的邮箱', 'River@Example.com')
}

it('preserves the request ID after a lost response and shows the same receipt and cooldown for a matching request', async () => {
  const send = vi.spyOn(api, 'requestRecoveryCode')
    .mockRejectedValueOnce(new ApiError('网络连接失败', { status: 0, code: -1, requestId: 'lost' }))
    .mockResolvedValue({ message: 'accepted', requestId: 'queued' })
  start()
  fireEvent.click(screen.getByText('获取验证码'))
  await screen.findByText('网络连接失败')
  fireEvent.click(screen.getByText('获取验证码'))
  await screen.findByText(/如果信息匹配/)
  expect(send.mock.calls[0][0]).toEqual({
    username: 'river', email: 'river@example.com', request_id: expect.any(String),
  })
  expect(send.mock.calls[1][0]).toEqual(send.mock.calls[0][0])
  expect((screen.getByRole('button', { name: /秒后重发/ }) as HTMLButtonElement).disabled).toBe(true)
  expect((screen.getByLabelText('找回验证码') as HTMLInputElement).disabled).toBe(false)
  field('找回验证码', '012345')
  field(/新密码/, 'private-new-password')
  field('已绑定的邮箱', 'another@example.com')
  expect(screen.queryByText(/如果信息匹配/)).toBeNull()
  expect((screen.getByLabelText('找回验证码') as HTMLInputElement).value).toBe('')
  expect((screen.getByLabelText(/新密码/) as HTMLInputElement).value).toBe('')
})

it('uses a code received on another device and returns to login without reissuing mail or creating a session', async () => {
  const send = vi.spyOn(api, 'requestRecoveryCode')
  const login = vi.spyOn(api, 'login')
  const confirm = vi.spyOn(api, 'confirmRecovery')
    .mockRejectedValueOnce(new Error('验证码无效或已过期'))
    .mockResolvedValue({ message: 'ok', requestId: 'complete' })
  start()
  fireEvent.click(screen.getByText('已有验证码'))
  field('找回验证码', '002222')
  field(/新密码/, 'private-new-password')
  fireEvent.click(screen.getByText('确认重置密码'))
  await screen.findByText('验证码无效或已过期')
  field('找回验证码', '001111')
  fireEvent.click(screen.getByText('确认重置密码'))
  await screen.findByText('进入野集')
  expect(confirm.mock.calls[1][0]).toEqual({
    username: 'river', email: 'river@example.com', email_code: '001111', new_password: 'private-new-password',
  })
  expect(send).not.toHaveBeenCalled()
  expect(login).not.toHaveBeenCalled()
  expect((screen.getByLabelText(/用户名/) as HTMLInputElement).value).toBe('river')
  expect((screen.getByLabelText(/^密码/) as HTMLInputElement).value).toBe('')
  expect(localStorage.length).toBe(0)
  expect(sessionStorage.length).toBe(0)
})
