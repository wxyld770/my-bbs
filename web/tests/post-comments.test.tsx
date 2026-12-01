import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { PostPage } from '../src/pages/PostPage'
import { POST_VISIBILITY, USER_STATUS, type Comment, type PageData, type User } from '../src/types'

const timestamp = '2026-09-14T12:00:00Z'
const user: User = {
  id: 1, username: 'writer', nickname: 'Writer', status: USER_STATUS.NORMAL,
  introduction: '', avatar_url: '', is_admin: false, create_time: timestamp, update_time: timestamp,
}

function comment(id: number): Comment {
  return {
    id, post_id: 17, user_id: user.id, user, content: `Comment ${id}`,
    create_time: timestamp, update_time: timestamp,
  }
}

const firstPage = Array.from({ length: 20 }, (_, index) => ({
  ...comment(index + 1), create_time: '2026-09-14T11:00:00Z',
}))

function renderPost(commentCount: number) {
  localStorage.setItem(TOKEN_STORAGE_KEY, 'token')
  vi.spyOn(api, 'getMe').mockResolvedValue({ user })
  vi.spyOn(api, 'getPost').mockResolvedValue({
    post: {
      id: 17, user_id: user.id, user, title: 'Test post', content: 'Post body',
      visible: POST_VISIBILITY.PUBLIC, is_pinned: false, is_permanent: false,
      pinned_until: null, create_time: timestamp, update_time: timestamp,
    },
    like_count: 0, comment_count: commentCount, is_liked: false,
  })
  render(
    <MemoryRouter initialEntries={['/post/17']}>
      <AuthProvider>
        <UIProvider>
          <Routes><Route path="/post/:id" element={<PostPage />} /></Routes>
        </UIProvider>
      </AuthProvider>
    </MemoryRouter>,
  )
}

async function sendComment(content: string) {
  const input = await screen.findByRole('textbox', { name: '评论内容' })
  fireEvent.change(input, { target: { value: content } })
  fireEvent.click(screen.getByRole('button', { name: '发送' }))
}

describe('post comments', () => {
  it('displays the saved comment and deletes it immediately using its database ID', async () => {
    const list = vi.spyOn(api, 'listComments')
      .mockResolvedValue({ list: [], pageNo: 1, pageSize: 20, hasMore: false })
    const saved = comment(73)
    const create = vi.spyOn(api, 'createComment').mockResolvedValue(saved)
    const remove = vi.spyOn(api, 'deleteComment').mockResolvedValue({ message: 'OK', requestId: 'delete' })
    renderPost(0)

    await sendComment('my draft')
    await screen.findByText(saved.content)
    expect(create).toHaveBeenCalledWith('token', 17, { content: 'my draft' })
    expect(screen.getByText('1 条回应')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: '删除评论' }))
    fireEvent.click(screen.getByRole('button', { name: '确认删除' }))
    await screen.findByText('还没有回应')
    expect(remove).toHaveBeenCalledWith('token', saved.id)
    expect(screen.getByText('0 条回应')).toBeTruthy()
    expect(list).toHaveBeenCalledTimes(1)
  })

  it.each(['create first', 'page first'])('merges overlapping responses in time and ID order (%s)', async (order) => {
    const older = { ...comment(23), create_time: '2026-09-14T11:30:00Z' }
    const saved = comment(22)
    let finishPage!: (page: PageData<Comment>) => void
    let finishCreate!: (created: Comment) => void
    vi.spyOn(api, 'listComments')
      .mockResolvedValueOnce({ list: firstPage, pageNo: 1, pageSize: 20, hasMore: true })
      .mockReturnValueOnce(new Promise((resolve) => { finishPage = resolve }))
    vi.spyOn(api, 'createComment').mockReturnValue(new Promise((resolve) => { finishCreate = resolve }))
    renderPost(22)

    fireEvent.click(await screen.findByRole('button', { name: '展开更多评论' }))
    await sendComment(saved.content)
    const resolvePage = () => finishPage({ list: [older, comment(21), saved], pageNo: 2, pageSize: 20, hasMore: false })
    if (order === 'create first') {
      await act(async () => finishCreate(saved))
      await act(async () => resolvePage())
    } else {
      await act(async () => resolvePage())
      await act(async () => finishCreate(saved))
    }

    const rendered = screen.getAllByText(/^Comment \d+$/).map((node) => node.textContent)
    expect(rendered).toEqual([...firstPage, older, comment(21), saved].map((item) => item.content))
    expect(screen.getByText('23 条回应')).toBeTruthy()
  })

  it('keeps a deleted comment out of a later-arriving page', async () => {
    const saved = comment(22)
    let finishPage!: (page: PageData<Comment>) => void
    vi.spyOn(api, 'listComments')
      .mockResolvedValueOnce({ list: firstPage, pageNo: 1, pageSize: 20, hasMore: true })
      .mockReturnValueOnce(new Promise((resolve) => { finishPage = resolve }))
    vi.spyOn(api, 'createComment').mockResolvedValue(saved)
    vi.spyOn(api, 'deleteComment').mockResolvedValue({ message: 'OK', requestId: 'delete' })
    renderPost(21)

    await sendComment(saved.content)
    const row = (await screen.findByText(saved.content, { selector: 'p' })).closest('article')!
    fireEvent.click(screen.getByRole('button', { name: '展开更多评论' }))
    fireEvent.click(within(row).getByRole('button', { name: '删除评论' }))
    fireEvent.click(screen.getByRole('button', { name: '确认删除' }))
    await screen.findByText('21 条回应')
    await act(async () => finishPage({ list: [comment(21), saved], pageNo: 2, pageSize: 20, hasMore: false }))

    expect(screen.queryByText(saved.content)).toBeNull()
    expect(screen.getByText(comment(21).content)).toBeTruthy()
  })
})
