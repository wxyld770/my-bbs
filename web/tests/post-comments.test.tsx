import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { Link, MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, ApiError, TOKEN_STORAGE_KEY } from '../src/lib/api'
import * as markdownFile from '../src/lib/markdownFile'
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

function reply(id: number, parent: Comment): Comment {
  return { ...comment(id), reply_to: { id: parent.id, user: parent.user, excerpt: parent.content, deleted: false } }
}

const firstPage = Array.from({ length: 20 }, (_, index) => ({
  ...comment(index + 1), create_time: '2026-09-14T11:00:00Z',
}))

function HistoryControls() {
  const navigate = useNavigate()
  const location = useLocation()
  return <><output>{location.pathname}{location.hash}</output><button onClick={() => navigate(-1)}>Browser back</button></>
}

function renderPost(commentCount: number, hash = '', state?: unknown, viewer: User = user) {
  localStorage.setItem(TOKEN_STORAGE_KEY, 'token')
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: viewer })
  vi.spyOn(api, 'getPost').mockResolvedValue({
    post: {
      id: 17, user_id: user.id, user, title: 'Test post', content: 'Post body',
      visible: POST_VISIBILITY.PUBLIC, is_pinned: false, is_permanent: false,
      pinned_until: null, create_time: timestamp, update_time: timestamp,
    },
    like_count: 0, comment_count: commentCount, is_liked: false,
  })
  render(
    <MemoryRouter initialEntries={['/', { pathname: '/post/17', hash, state }]}>
      <AuthProvider>
        <UIProvider>
          <Link to="/post/17#comment-51">Another comment</Link>
          <HistoryControls />
          <Routes><Route path="/post/:id" element={<PostPage />} /><Route path="/" element={<h1>Square</h1>} /></Routes>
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

function commentRow(id: number) {
  return screen.getByText(`Comment ${id}`, { selector: 'p' }).closest('article')!
}

function visibleCommentIds() {
  return screen.getAllByText(/^Comment \d+$/, { selector: 'p' }).map(body => body.closest('article')!.id)
}

function toggleReplies(id: number, expand: boolean) {
  const button = within(commentRow(id)).getByRole('button', { name: expand ? /展开.*回复/ : /收起.*回复/ })
  expect(button.getAttribute('aria-expanded')).toBe(String(!expand))
  fireEvent.click(button)
}

describe('post Markdown download', () => {
  it('lets a read-only author download the visible post source', async () => {
    const download = vi.spyOn(markdownFile, 'downloadMarkdownFile').mockImplementation(() => {})
    renderPost(0, '', undefined, { ...user, status: USER_STATUS.MUTED })
    fireEvent.click(await screen.findByRole('button', { name: '下载 Markdown' }))
    expect(download).toHaveBeenCalledWith('Test post', 'Post body')
    expect(screen.queryByRole('button', { name: '编辑这篇' })).toBeNull()
  })

  it('keeps the download action private even for an administrator viewing another author', async () => {
    renderPost(0, '', undefined, { ...user, id: 2, is_admin: true })
    await screen.findByRole('button', { name: '删除帖子' })
    expect(screen.queryByRole('button', { name: '下载 Markdown' })).toBeNull()
  })
})

describe('post comments', () => {
  const scroll = vi.fn()
  beforeAll(() => { Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: scroll }) })
  afterAll(() => { Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView') })

  it('marks a notification read only after its exact reply is displayed after a retry', async () => {
    const saved = reply(2, comment(1))
    vi.spyOn(api, 'getCommentContext').mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ list: [comment(1), saved], before: null, after: null })
    const mark = vi.spyOn(api, 'markReplyNotificationRead').mockResolvedValue({ message: 'ok', requestId: 'test' })
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 20, 100, 60))
    renderPost(2, '#comment-2', { replyNotification: { id: 42, ownerId: user.id, postId: 17, commentId: 2 } })
    const retry = await screen.findByRole('button', { name: '重试评论' })
    expect(mark).not.toHaveBeenCalled()
    fireEvent.click(retry)
    await screen.findByText(saved.content, { selector: 'p' })
    await vi.waitFor(() => expect(mark).toHaveBeenCalledTimes(1))
    expect(mark.mock.calls[0].slice(0, 2)).toEqual(['token', 42])
  })

  it('leaves notifications unread when the reply is missing', async () => {
    vi.spyOn(api, 'getCommentContext').mockRejectedValue(new ApiError('评论不存在', { code: 40403, status: 404, requestId: 'test' }))
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [comment(1)], pageNo: 1, pageSize: 20, hasMore: false })
    const mark = vi.spyOn(api, 'markReplyNotificationRead')
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 20, 100, 60))
    renderPost(1, '#comment-2', { replyNotification: { id: 42, ownerId: user.id, postId: 17, commentId: 2 } })
    await screen.findByText('这条评论已不可用')
    expect(mark).not.toHaveBeenCalled()
  })

  it('shows the article while the first comment page is pending', async () => {
    let finish!: (page: PageData<Comment>) => void
    vi.spyOn(api, 'listComments').mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    renderPost(1)
    await screen.findByText('Post body')
    expect(screen.queryByText('还没有回应')).toBeNull()
    await act(async () => finish({ list: [comment(1)], pageNo: 1, pageSize: 20, hasMore: false }))
    expect(await screen.findByText('Comment 1')).toBeTruthy()
  })

  it.each(['list', 'context'])('retries only the failed comment request (%s)', async (mode) => {
    const failure = new Error('评论服务暂时不可用')
    const list = vi.spyOn(api, 'listComments')
    const context = vi.spyOn(api, 'getCommentContext')
    if (mode === 'context') {
      context.mockRejectedValueOnce(failure).mockResolvedValueOnce({ list: [comment(1)], before: null, after: null })
    } else {
      list.mockRejectedValueOnce(failure).mockResolvedValueOnce({ list: [comment(1)], pageNo: 1, pageSize: 20, hasMore: false })
    }
    renderPost(1, mode === 'context' ? '#comment-1' : '')
    const retry = await screen.findByRole('button', { name: '重试评论' })
    const article = screen.getByText('Post body')
    fireEvent.click(retry)
    const row = (await screen.findByText('Comment 1')).closest('article')
    expect(screen.getByText('Post body')).toBe(article)
    expect(api.getPost).toHaveBeenCalledTimes(1)
    expect(list).toHaveBeenCalledTimes(mode === 'list' ? 2 : 0)
    expect(context).toHaveBeenCalledTimes(mode === 'context' ? 2 : 0)
    if (mode === 'context') expect(document.activeElement).toBe(row)
  })

  it('expands each thread independently, flattens descendants, and keeps an inline draft after collapsing', async () => {
    const first = comment(1)
    const second = comment(2)
    const child = { ...reply(3, first), user: { ...user, id: 2, nickname: 'Reader' }, user_id: 2 }
    const deeper = reply(4, child)
    const other = reply(5, second)
    const list = vi.spyOn(api, 'listComments').mockResolvedValue({
      list: [first, second, child, deeper, other], pageNo: 1, pageSize: 20, hasMore: false,
    })
    renderPost(5)
    await screen.findByText(first.content, { selector: 'p' })
    expect(visibleCommentIds()).toEqual(['comment-1', 'comment-2'])
    toggleReplies(1, true)
    expect(visibleCommentIds()).toEqual(['comment-1', 'comment-3', 'comment-4', 'comment-2'])
    expect(commentRow(3).parentElement).toBe(commentRow(4).parentElement)
    expect(within(commentRow(4)).getByRole('link', { name: '查看原评论：Reader' }).getAttribute('href')).toBe('/post/17#comment-3')
    fireEvent.click(within(commentRow(3)).getByRole('button', { name: '回复' }))
    fireEvent.change(within(commentRow(3)).getByRole('textbox'), { target: { value: 'child draft' } })

    toggleReplies(2, true)
    toggleReplies(1, false)
    expect(visibleCommentIds()).toEqual(['comment-1', 'comment-2', 'comment-5'])
    toggleReplies(1, true)
    const editor = within(commentRow(3))
    if (!editor.queryByRole('textbox')) fireEvent.click(editor.getByRole('button', { name: '回复' }))
    expect((editor.getByRole('textbox') as HTMLTextAreaElement).value).toBe('child draft')
    toggleReplies(2, false)
    expect(visibleCommentIds()).toEqual(['comment-1', 'comment-3', 'comment-4', 'comment-2'])
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('submits from the selected comment row with its parent ID and focuses the saved nested reply', async () => {
    const root = comment(1)
    const child = reply(4, root)
    const grandchild = reply(5, child)
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [root, comment(2), child], pageNo: 1, pageSize: 20, hasMore: false })
    vi.spyOn(api, 'getCommentContext').mockResolvedValueOnce({ list: [root, comment(2), child, grandchild], before: null, after: null })
    const create = vi.spyOn(api, 'createComment').mockResolvedValueOnce(grandchild)
    renderPost(3)
    await screen.findByText(root.content, { selector: 'p' })
    toggleReplies(root.id, true)
    const childRow = (await screen.findByText(child.content, { selector: 'p' })).closest('article')!
    fireEvent.click(within(childRow).getByRole('button', { name: '回复' }))
    const input = within(childRow).getByRole('textbox')
    expect(document.activeElement).toBe(input)
    fireEvent.change(input, { target: { value: 'nested' } })
    fireEvent.click(within(childRow).getByRole('button', { name: /发送/ }))
    const grandchildRow = (await screen.findByText(grandchild.content, { selector: 'p' })).closest('article')!
    expect(screen.getByText('/post/17#comment-5')).toBeTruthy()
    expect(document.activeElement).toBe(grandchildRow)
    expect(within(commentRow(root.id)).getByRole('button', { name: /收起.*回复/ }).getAttribute('aria-expanded')).toBe('true')
    expect(create).toHaveBeenCalledWith('token', 17, { content: 'nested', reply_to_comment_id: 4 })
    expect(within(grandchildRow).getByRole('link', { name: '查看原评论：Writer' }).getAttribute('href')).toBe('/post/17#comment-4')
    expect(visibleCommentIds()).toEqual(['comment-1', 'comment-4', 'comment-5', 'comment-2'])
    fireEvent.click(screen.getByRole('button', { name: 'Browser back' }))
    expect(screen.getByRole('heading', { name: 'Square' })).toBeTruthy()
  })

  it('keeps a draft per comment while switching replies and preserves the separate ordinary draft on cancel', async () => {
    const first = comment(1)
    const second = comment(2)
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [first, second], pageNo: 1, pageSize: 20, hasMore: false })
    const create = vi.spyOn(api, 'createComment').mockResolvedValue(comment(3))
    renderPost(2)
    const firstRow = (await screen.findByText(first.content, { selector: 'p' })).closest('article')!
    const secondRow = screen.getByText(second.content, { selector: 'p' }).closest('article')!
    const ordinary = screen.getByRole('textbox', { name: '评论内容' }) as HTMLTextAreaElement
    fireEvent.change(ordinary, { target: { value: 'ordinary' } })

    const openReply = (row: HTMLElement) => {
      fireEvent.click(within(row).getByRole('button', { name: '回复' }))
      return within(row).getByRole('textbox') as HTMLTextAreaElement
    }
    const firstInput = openReply(firstRow)
    expect(firstInput.value).toBe('')
    fireEvent.change(firstInput, { target: { value: 'reply to first' } })
    const secondInput = openReply(secondRow)
    expect(secondInput.value).toBe('')
    expect(within(firstRow).queryByRole('textbox')).toBeNull()
    fireEvent.change(secondInput, { target: { value: 'reply to second' } })
    expect(openReply(firstRow).value).toBe('reply to first')
    expect(openReply(secondRow).value).toBe('reply to second')

    fireEvent.click(within(secondRow).getByRole('button', { name: /取消/ }))
    expect(within(secondRow).queryByRole('textbox')).toBeNull()
    expect(screen.getByRole('textbox', { name: '评论内容' })).toBe(ordinary)
    expect(ordinary.value).toBe('ordinary')
    expect(create).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: '发送' }))
    await screen.findByText('Comment 3', { selector: 'p' })
    expect(create).toHaveBeenCalledWith('token', 17, { content: 'ordinary' })
  })

  it('reveals a newly posted reply when its discussion was collapsed', async () => {
    const root = comment(1)
    const older = reply(2, root)
    const saved = reply(3, root)
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [root, older], pageNo: 1, pageSize: 20, hasMore: false })
    vi.spyOn(api, 'getCommentContext').mockResolvedValue({ list: [root, older, saved], before: null, after: null })
    const create = vi.spyOn(api, 'createComment').mockResolvedValue(saved)
    renderPost(2)
    await screen.findByText(root.content, { selector: 'p' })
    const controls = within(commentRow(root.id))
    expect(controls.getByRole('button', { name: /展开.*回复/ }).getAttribute('aria-expanded')).toBe('false')
    fireEvent.click(controls.getByRole('button', { name: '回复' }))
    fireEvent.change(controls.getByRole('textbox'), { target: { value: 'another answer' } })
    fireEvent.click(controls.getByRole('button', { name: /发送/ }))
    const posted = await screen.findByText(saved.content, { selector: 'p' })
    expect(create).toHaveBeenCalledWith('token', 17, { content: 'another answer', reply_to_comment_id: root.id })
    expect(document.activeElement).toBe(posted.closest('article'))
    expect(within(commentRow(root.id)).getByRole('button', { name: /收起.*回复/ }).getAttribute('aria-expanded')).toBe('true')
  })

  it('removes a deleted parent and its quote from existing and late-arriving replies while preserving descendants', async () => {
    const parent = comment(1)
    const child = reply(2, parent)
    let finish!: (page: PageData<Comment>) => void
    vi.spyOn(api, 'listComments')
      .mockResolvedValueOnce({ list: [parent, child], pageNo: 1, pageSize: 20, hasMore: true })
      .mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
    vi.spyOn(api, 'deleteComment').mockResolvedValue({ message: 'OK', requestId: 'del' })
    renderPost(4)
    const row = (await screen.findByText(parent.content, { selector: 'p' })).closest('article')!
    fireEvent.click(within(row).getByRole('button', { name: '回复' }))
    const replyBox = within(row).getByRole('textbox')
    fireEvent.change(replyBox, { target: { value: 'reply to disappearing parent' } })
    fireEvent.click(screen.getByRole('button', { name: '展开更多评论' }))
    fireEvent.click(within(row).getByRole('button', { name: '删除评论' }))
    fireEvent.click(screen.getByRole('button', { name: '确认删除' }))
    await screen.findByText('原评论已删除')
    expect(replyBox.isConnected).toBe(false)
    expect(screen.getAllByRole('textbox')).toEqual([screen.getByRole('textbox', { name: '评论内容' })])
    expect(screen.queryByDisplayValue('reply to disappearing parent')).toBeNull()
    await act(async () => finish({ list: [parent, reply(3, parent), reply(4, child)], pageNo: 2, pageSize: 20, hasMore: false }))
    expect(screen.queryByText('Comment 1')).toBeNull()
    expect(screen.getAllByText('原评论已删除')).toHaveLength(2)
    expect(screen.getByText(child.content, { selector: 'p' })).toBeTruthy()
    toggleReplies(child.id, true)
    expect(screen.getByRole('link', { name: '查看原评论：Writer' }).getAttribute('href')).toBe('/post/17#comment-2')
  })

  it('opens only the thread containing a deep-linked descendant and focuses that comment', async () => {
    const root = comment(1)
    const other = comment(2)
    const child = reply(3, root)
    const target = reply(4, child)
    vi.spyOn(api, 'getCommentContext').mockResolvedValueOnce({
      list: [root, other, child, target, reply(5, other)], before: null, after: null,
    })
    const list = vi.spyOn(api, 'listComments')
    renderPost(5, '#comment-4')
    const row = (await screen.findByText(target.content, { selector: 'p' })).closest('article')!
    expect(document.activeElement).toBe(row)
    expect(within(commentRow(1)).getByRole('button', { name: /收起.*回复/ }).getAttribute('aria-expanded')).toBe('true')
    expect(within(commentRow(2)).getByRole('button', { name: /展开.*回复/ }).getAttribute('aria-expanded')).toBe('false')
    expect(screen.queryByText('Comment 5', { selector: 'p' })).toBeNull()
    toggleReplies(1, false)
    expect(screen.queryByText(target.content, { selector: 'p' })).toBeNull()
    expect(list).not.toHaveBeenCalled()
  })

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
    expect(remove).toHaveBeenCalledWith('token', saved.id, 17)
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
