import { StrictMode } from 'react'
import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import App from '../src/App'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, ApiError, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { HOME_FEED_TTL_MS } from '../src/lib/homeFeed'
import { POST_VISIBILITY, USER_STATUS, type PageData, type PostListItem } from '../src/types'

const timestamp = '2026-09-14T12:00:00Z'
const user = {
  id: 1, username: 'writer', nickname: 'Writer', status: USER_STATUS.NORMAL,
  introduction: '', avatar_url: '', is_admin: false, create_time: timestamp, update_time: timestamp,
}
function post(id: number): PostListItem {
  return {
    id, user_id: user.id, user, title: `Post ${id}`, visible: POST_VISIBILITY.PUBLIC,
    is_pinned: false, is_permanent: false, pinned_until: null, create_time: timestamp,
    update_time: timestamp, like_count: 0, comment_count: 0,
  }
}
function page(pageNo: number, hasMore = false): PageData<PostListItem> {
  return { list: [post(pageNo)], pageNo, pageSize: 10, hasMore }
}

function BrowserBack() {
  const navigate = useNavigate()
  return <button onClick={() => navigate(-1)}>Browser back</button>
}

function renderHome() {
  vi.stubGlobal('scrollY', 0)
  const scrollTo = vi.spyOn(window, 'scrollTo').mockImplementation((options: number | ScrollToOptions) => {
    if (typeof options === 'object') vi.stubGlobal('scrollY', options.top ?? 0)
  })
  let intersect: () => void = () => { throw new Error('No sentinel observed') }
  vi.stubGlobal('IntersectionObserver', class {
    constructor(callback: (entries: { isIntersecting: boolean }[]) => void) {
      intersect = () => callback([{ isIntersecting: true }])
    }
    observe() {}
    disconnect() {}
  })
  vi.spyOn(api, 'getPost').mockImplementation(async (id) => ({
    post: { ...post(id), content: 'Detail body' }, like_count: 0, comment_count: 0, is_liked: false,
  }))
  vi.spyOn(api, 'listComments').mockResolvedValue({ pageNo: 1, pageSize: 20, hasMore: false, list: [] })
  render(
    <StrictMode>
      <MemoryRouter>
        <AuthProvider><UIProvider><BrowserBack /><App /></UIProvider></AuthProvider>
      </MemoryRouter>
    </StrictMode>,
  )
  return { scrollTo, intersect: () => act(() => intersect()) }
}

describe('home feed navigation', () => {
  it.each(['browser back', 'detail link'])('resumes loaded pages and reading position after expiry via %s', async (method) => {
    const list = vi.spyOn(api, 'listPosts').mockResolvedValueOnce(page(1, true)).mockResolvedValueOnce(page(2))
    const hot = vi.spyOn(api, 'listHotPosts').mockResolvedValue({ list: [{ ...post(3), score: 12 }] })
    const { scrollTo, intersect } = renderHome()
    await screen.findByRole('link', { name: /Post 1/ })
    intersect()
    const secondPage = await screen.findByRole('link', { name: /Post 2/ })
    window.scrollTo({ top: 937 })
    fireEvent.scroll(window)
    fireEvent.click(method === 'browser back' ? secondPage : screen.getByRole('link', { name: /Post 3/ }))
    const returnLink = await screen.findByRole('link', { name: '回到广场' })
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + HOME_FEED_TTL_MS + 1)
    fireEvent.click(method === 'browser back' ? screen.getByRole('button', { name: 'Browser back' }) : returnLink)
    expect(screen.getByRole('link', { name: /Post 2/ })).toBeTruthy()
    expect(scrollTo).toHaveBeenLastCalledWith({ top: 937, behavior: 'instant' })
    expect(list.mock.calls.map(([query]) => query?.pageNo)).toEqual([1, 2])
    expect(hot).toHaveBeenCalledTimes(1)
  })

  it('revalidates an expired feed when opening the square through the main navigation', async () => {
    const list = vi.spyOn(api, 'listPosts').mockResolvedValueOnce(page(1)).mockResolvedValueOnce(page(7))
    const hot = vi.spyOn(api, 'listHotPosts').mockResolvedValue({ list: [] })
    renderHome()
    fireEvent.click(await screen.findByRole('link', { name: /Post 1/ }))
    await screen.findByRole('link', { name: '回到广场' })
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + HOME_FEED_TTL_MS + 1)
    const nav = screen.getByRole('navigation', { name: '主要导航' })
    fireEvent.click(within(nav).getByRole('link', { name: '广场' }))
    await screen.findByRole('link', { name: /Post 7/ })
    expect(list).toHaveBeenCalledTimes(2)
    expect(hot).toHaveBeenCalledTimes(2)
  })

  it('keeps interactions, scroll position and in-flight pages when returning to the feed', async () => {
    let finishPage!: (value: PageData<PostListItem>) => void
    const list = vi.spyOn(api, 'listPosts').mockResolvedValueOnce(page(1, true))
      .mockReturnValueOnce(new Promise((resolve) => { finishPage = resolve }))
    const hot = vi.spyOn(api, 'listHotPosts').mockResolvedValue({ list: [{ ...post(1), score: 12 }] })
    vi.spyOn(api, 'getMe').mockResolvedValue({ user })
    vi.spyOn(api, 'likePost').mockResolvedValue({ liked: true, like_count: 1 })
    vi.spyOn(api, 'createComment').mockResolvedValue({
      id: 5, post_id: 1, user_id: user.id, user, content: 'Saved comment',
      create_time: timestamp, update_time: timestamp,
    })
    localStorage.setItem(TOKEN_STORAGE_KEY, 'token')
    const { scrollTo, intersect } = renderHome()
    const entry = (await screen.findByRole('heading', { name: 'Post 1' })).closest('a')!
    intersect()
    window.scrollTo({ top: 937 })
    fireEvent.scroll(window)
    fireEvent.click(entry)
    fireEvent.click(await screen.findByRole('button', { name: /喜欢 · 0/ }))
    await screen.findByRole('button', { name: /已喜欢/ })
    fireEvent.change(screen.getByRole('textbox', { name: '评论内容' }), { target: { value: 'Saved comment' } })
    fireEvent.click(screen.getByRole('button', { name: '发送' }))
    await screen.findByText('Saved comment')
    fireEvent.click(screen.getByRole('link', { name: '回到广场' }))
    expect(scrollTo).toHaveBeenLastCalledWith({ top: 937, behavior: 'instant' })
    await act(async () => finishPage({ ...page(2), list: [post(1), post(2)] }))
    expect(screen.getByRole('link', { name: /Post 2/ })).toBeTruthy()
    const card = screen.getByRole('heading', { name: 'Post 1' }).closest('article')!
    expect(within(card).getByLabelText('1 次点赞')).toBeTruthy()
    expect(within(card).getByLabelText('1 条评论')).toBeTruthy()
    const ranking = screen.getByRole('list', { name: '今日最热榜单' })
    expect(within(ranking).getByText('1 次点赞')).toBeTruthy()
    expect(within(ranking).getByText('1 条评论')).toBeTruthy()
    expect(list.mock.calls.map(([query]) => query?.pageNo)).toEqual([1, 2])
    expect(hot).toHaveBeenCalledTimes(1)
  })

  it.each([40402, 50000])('removes a cached post only when the API confirms it is unavailable (%d)', async (code) => {
    const list = vi.spyOn(api, 'listPosts').mockResolvedValue(page(1))
    const hot = vi.spyOn(api, 'listHotPosts').mockResolvedValue({ list: [{ ...post(1), score: 12 }] })
    renderHome()
    vi.mocked(api.getPost).mockRejectedValue(new ApiError('加载失败', { status: code === 40402 ? 404 : 500, code, requestId: 'test' }))
    fireEvent.click((await screen.findByRole('heading', { name: 'Post 1' })).closest('a')!)
    fireEvent.click(await screen.findByRole('button', { name: '返回广场' }))
    expect(screen.queryAllByRole('link', { name: /Post 1/ })).toHaveLength(code === 40402 ? 0 : 2)
    expect(list).toHaveBeenCalledTimes(1)
    expect(hot).toHaveBeenCalledTimes(1)
  })
})
