import { render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { UserPage } from '../src/pages/UserPage'
import { USER_STATUS, type User } from '../src/types'

it('offers muting but hides password reset when an active admin visits a regular user', async () => {
  const member: User = {
    id: 2, username: 'member', nickname: 'Member', status: USER_STATUS.NORMAL,
    introduction: '', avatar_url: '', is_admin: false,
    create_time: '2026-09-14T12:00:00Z', update_time: '2026-09-14T12:00:00Z',
  }
  const admin: User = { ...member, id: 1, username: 'admin', nickname: 'Admin', is_admin: true }
  localStorage.setItem(TOKEN_STORAGE_KEY, 'admin-token')
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: admin })
  vi.spyOn(api, 'getUser').mockResolvedValue({ user: member })
  vi.spyOn(api, 'listUserPosts').mockResolvedValue({ list: [], pageNo: 1, pageSize: 10, hasMore: false })

  render(
    <MemoryRouter initialEntries={['/u/2']}>
      <AuthProvider>
        <UIProvider>
          <Routes><Route path="/u/:id" element={<UserPage />} /></Routes>
        </UIProvider>
      </AuthProvider>
    </MemoryRouter>,
  )

  const mute = await screen.findByRole<HTMLButtonElement>('button', { name: '禁言用户' })
  expect(mute.disabled).toBe(false)
  expect(screen.queryByRole('button', { name: /重置密码/ })).toBeNull()
})
