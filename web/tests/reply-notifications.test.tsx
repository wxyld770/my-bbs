import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { expect, it, vi } from 'vitest'
import { Shell } from '../src/components/Shell'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { refreshReplyUnreadCount } from '../src/lib/replyNotifications'
import { MessagesPage } from '../src/pages/MessagesPage'
import { ReplyNotificationsPage } from '../src/pages/ReplyNotificationsPage'
import { USER_STATUS, type ReplyNotification, type ReplyNotificationPage, type User } from '../src/types'

const member: User = {
  id: 42, username: 'member', nickname: '小野', status: USER_STATUS.MUTED,
  introduction: '', avatar_url: '', is_admin: false,
  create_time: '2026-12-01T12:00:00Z', update_time: '2026-12-01T12:00:00Z',
}
const reply: ReplyNotification = {
  id: 9, post_id: 16, post_title: '午后的散步', reply_comment_id: 27,
  reply_author: { id: 10, username: 'river', nickname: '小河', avatar_url: '' },
  excerpt: '我也走过这里。', create_time: member.create_time, read_at: null,
}
const empty = { list: [], hasMore: false }

function LocationState() {
  return <output>{JSON.stringify(useLocation().state)}</output>
}

function renderInbox(entry = '/messages/replies', token: string | null = 'member-token') {
  if (token) localStorage.setItem(TOKEN_STORAGE_KEY, token)
  vi.spyOn(api, 'getMe').mockImplementation(async (value) => ({
    user: value === 'second-token' ? { ...member, id: 43, nickname: '林子' } : member,
  }))
  render(
    <MemoryRouter initialEntries={[entry]}>
      <AuthProvider>
        <UIProvider>
          <Routes>
            <Route element={<Shell />}>
              <Route index element={<div>广场内容</div>} />
              <Route path="messages" element={<MessagesPage />} />
              <Route path="messages/replies" element={<ReplyNotificationsPage />} />
              <Route path="post/:id" element={<LocationState />} />
            </Route>
          </Routes>
        </UIProvider>
      </AuthProvider>
    </MemoryRouter>,
  )
}

it('refreshes the badge when signed in, when opening the inbox, on return to the tab, and after reading', async () => {
  const count = vi.spyOn(api, 'getReplyUnreadCount').mockResolvedValue({ count: 103 })
  vi.spyOn(api, 'listReplyNotifications').mockResolvedValue(empty)
  renderInbox('/')
  const [desktop, mobile] = await screen.findAllByRole('link', { name: '消息，103 条未读通知' })
  expect(desktop.textContent).toContain('99+')
  expect(mobile.getAttribute('href')).toBe('/messages/replies')
  count.mockResolvedValue({ count: 7 })
  fireEvent.click(desktop)
  await screen.findByText('还没有收到评论或回复')
  expect(await screen.findAllByRole('link', { name: '消息，7 条未读通知' })).toHaveLength(2)

  count.mockResolvedValue({ count: 2 })
  fireEvent(document, new Event('visibilitychange'))
  expect(await screen.findAllByRole('link', { name: '消息，2 条未读通知' })).toHaveLength(2)
  count.mockResolvedValue({ count: 0 })
  act(() => refreshReplyUnreadCount())
  expect(await screen.findAllByRole('link', { name: '消息' })).toHaveLength(2)
  expect(document.querySelector('.unread-badge')).toBeNull()
})

it('paginates replies by id, leaves them unread on listing, and opens the exact reply with a receipt', async () => {
  const list = vi.spyOn(api, 'listReplyNotifications')
    .mockResolvedValueOnce({ list: [{ ...reply, kind: 'post_comment' }], hasMore: true })
    .mockResolvedValueOnce({ list: [{ ...reply, id: 4, reply_comment_id: 6, excerpt: '之前的回复', read_at: member.create_time }], hasMore: false })
  const mark = vi.spyOn(api, 'markReplyNotificationRead')
  vi.spyOn(api, 'getReplyUnreadCount').mockResolvedValue({ count: 1 })
  renderInbox()
  const message = await screen.findByRole('link', { name: /小河.*评论了你的帖子.*未读.*我也走过这里.*午后的散步/u })
  expect(message.getAttribute('href')).toBe('/post/16#comment-27')
  fireEvent.click(screen.getByRole('button', { name: '继续加载' }))
  const earlier = await screen.findByRole('link', { name: /回复了你的评论.*之前的回复/u })
  expect(earlier.getAttribute('href')).toBe('/post/16#comment-6')
  expect(earlier.textContent).not.toContain('未读')
  expect(screen.queryByRole('button', { name: '继续加载' })).toBeNull()
  expect(list.mock.calls.map((call) => call[1])).toEqual([undefined, 9])
  expect(mark).not.toHaveBeenCalled()
  fireEvent.click(message)
  expect(JSON.parse((await screen.findByRole('status')).textContent!)).toEqual({
    replyNotification: { id: 9, ownerId: 42, postId: 16, commentId: 27 },
  })
})

it('retains the administrator message composer and member history for muted users', async () => {
  vi.spyOn(api, 'getReplyUnreadCount').mockResolvedValue({ count: 0 })
  vi.spyOn(api, 'listReplyNotifications').mockResolvedValue(empty)
  const history = vi.spyOn(api, 'listMyMessages').mockResolvedValue({ ...empty, pageNo: 1, pageSize: 12 })
  renderInbox()
  fireEvent.click(await screen.findByRole('link', { name: '管理员留言' }))
  await screen.findByText('还没有留下过消息')
  expect(history).toHaveBeenCalled()
  const compose = screen.getByRole<HTMLTextAreaElement>('textbox', { name: /问题说明/ })
  expect(compose.disabled).toBe(false)
  expect(screen.getByRole('link', { name: '管理员留言' }).getAttribute('aria-current')).toBe('page')
  fireEvent.click(screen.getByRole('link', { name: '回复我的' }))
  await screen.findByText('还没有收到评论或回复')
})

it('ignores list and count responses from the previous login and never requests either for guests', async () => {
  let resolveOldList!: (value: ReplyNotificationPage) => void
  let resolveOldCount!: (value: { count: number }) => void
  const list = vi.spyOn(api, 'listReplyNotifications').mockImplementation(async (token) =>
    token === 'member-token' ? new Promise((resolve) => { resolveOldList = resolve }) : empty)
  const count = vi.spyOn(api, 'getReplyUnreadCount').mockImplementation(async (token) =>
    token === 'member-token' ? new Promise((resolve) => { resolveOldCount = resolve }) : { count: 0 })
  renderInbox('/messages/replies', null)
  await screen.findByText('登录后查看评论和回复')
  expect(list).not.toHaveBeenCalled()
  expect(count).not.toHaveBeenCalled()

  const changeLogin = (token: string) => {
    localStorage.setItem(TOKEN_STORAGE_KEY, token)
    fireEvent(window, new StorageEvent('storage', { key: TOKEN_STORAGE_KEY, newValue: token, storageArea: localStorage }))
  }
  changeLogin('member-token')
  await waitFor(() => expect(list).toHaveBeenCalledTimes(1))
  changeLogin('second-token')
  await screen.findByText('还没有收到评论或回复')
  await act(async () => {
    resolveOldList({ list: [reply], hasMore: false })
    resolveOldCount({ count: 1 })
  })
  expect(screen.queryByText(reply.excerpt)).toBeNull()
  expect(screen.queryAllByRole('link', { name: /未读通知/ })).toHaveLength(0)
})
