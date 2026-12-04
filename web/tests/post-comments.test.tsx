import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, ApiError, TOKEN_STORAGE_KEY } from '../src/lib/api'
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

function renderPost(commentCount: number, hash = '') {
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
    <MemoryRouter initialEntries={[`/post/17${hash}`]}>
      <AuthProvider>
        <UIProvider>
          <Link to="/post/17#comment-51">Another comment</Link>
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
  const scroll = vi.fn()
  beforeAll(() => { Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: scroll }) })
  afterAll(() => { Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView') })

  it('opens the target directly, extends either boundary, and focuses once per target', async () => {
    const list = vi.spyOn(api, 'listComments')
    const context = vi.spyOn(api, 'getCommentContext')
      .mockResolvedValueOnce({ list: [comment(42), comment(43), comment(44)], before: 'left', after: 'right' })
      .mockResolvedValueOnce({ list: [comment(41), comment(42)], before: null, after: null })
      .mockResolvedValueOnce({ list: [comment(44), comment(45)], before: null, after: null })
      .mockResolvedValueOnce({ list: [comment(51)], before: null, after: null })
    renderPost(51, '#comment-43')
    const row = (await screen.findByText('Comment 43')).closest('article')!
    expect(document.activeElement).toBe(row)
    expect(row.classList.contains('comment--target')).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: '查看更早的评论' }))
    await screen.findByText('Comment 41')
    fireEvent.click(screen.getByRole('button', { name: '查看更晚的评论' }))
    await screen.findByText('Comment 45')
    expect(screen.getAllByText(/^Comment \d+$/).map(el => el.textContent)).toEqual([41, 42, 43, 44, 45].map(n => `Comment ${n}`))
    expect(scroll).toHaveBeenCalledTimes(1)
    fireEvent.change(screen.getByRole('textbox', { name: '评论内容' }), { target: { value: 'unfinished draft' } })
    fireEvent.click(screen.getByRole('link', { name: 'Another comment' }))
    const next = await screen.findByText('Comment 51')
    expect(document.activeElement).toBe(next.closest('article'))
    expect((screen.getByRole('textbox', { name: '评论内容' }) as HTMLTextAreaElement).value).toBe('unfinished draft')
    expect(scroll).toHaveBeenCalledTimes(2)
    expect(context.mock.calls).toEqual([[17, { commentId: 43 }], [17, { before: 'left' }], [17, { after: 'right' }], [17, { commentId: 51 }]])
    expect(list).not.toHaveBeenCalled()
  })

  it('shows available discussion for a removed target and copies a surviving comment link', async () => {
    const copy = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', Object.create(navigator, { clipboard: { value: { writeText: copy } } }))
    vi.spyOn(api, 'getCommentContext').mockRejectedValue(new ApiError('评论不存在', { status: 404, code: 40403, requestId: 'test' }))
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [comment(3)], pageNo: 1, pageSize: 20, hasMore: false })
    renderPost(1, '#comment-43')
    await screen.findByText('这条评论已不可用')
    const row = screen.getByText('Comment 3').closest('article')!
    await act(async () => fireEvent.click(within(row).getByRole('button', { name: '复制评论链接' })))
    expect(copy).toHaveBeenCalledWith(`${location.origin}/post/17#comment-3`)
  })

  it('hides post and comments if visibility changes between reading the post and its comment context', async () => {
    vi.spyOn(api, 'getCommentContext').mockRejectedValue(new ApiError('帖子不存在', { status: 404, code: 40402, requestId: 'test' }))
    const list = vi.spyOn(api, 'listComments')
    renderPost(45, '#comment-43')
    await screen.findByText('这篇帖子不在这里')
    expect(screen.queryByText('Post body')).toBeNull()
    expect(list).not.toHaveBeenCalled()
  })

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
