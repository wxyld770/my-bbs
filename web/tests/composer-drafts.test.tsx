import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ComposerDialog } from '../src/components/ComposerDialog'
import { Shell } from '../src/components/Shell'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { PostPage } from '../src/pages/PostPage'
import { POST_VISIBILITY, USER_STATUS, type User } from '../src/types'

const timestamp = '2026-12-01T00:00:00Z'
const writer: User = {
  id: 1, username: 'alice', nickname: 'Alice', status: USER_STATUS.NORMAL, is_admin: false,
  introduction: '', avatar_url: '', create_time: timestamp, update_time: timestamp,
}
const otherWriter: User = { ...writer, id: 2, username: 'bob', nickname: 'Bob' }

beforeEach(() => {
  localStorage.setItem(TOKEN_STORAGE_KEY, 'alice')
  vi.spyOn(api, 'getMe').mockImplementation(async (token) => ({ user: token === 'bob' ? otherWriter : writer }))
  vi.spyOn(api, 'getReplyUnreadCount').mockResolvedValue({ count: 0 })
})

async function mountForum(path = '/') {
  const view = render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider>
        <UIProvider>
          <Routes>
            <Route element={<Shell />}>
              <Route index element={<></>} />
              <Route path="/post/:id" element={<PostPage />} />
            </Route>
          </Routes>
          <ComposerDialog />
        </UIProvider>
      </AuthProvider>
    </MemoryRouter>,
  )
  await within(screen.getByRole('banner')).findByRole('img', { name: writer.nickname + '的头像' })
  return view
}

const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name })
const title = () => screen.getByRole<HTMLInputElement>('textbox', { name: /^标题/ })
const body = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: /^正文/ })
const openDraft = () => fireEvent.click(button('写点什么'))

async function switchAccount(token: string, name: string) {
  await act(async () => {
    const oldValue = localStorage.getItem(TOKEN_STORAGE_KEY)
    localStorage.setItem(TOKEN_STORAGE_KEY, token)
    window.dispatchEvent(new StorageEvent('storage', { storageArea: localStorage, key: TOKEN_STORAGE_KEY, oldValue, newValue: token }))
  })
  await within(screen.getByRole('banner')).findByRole('img', { name: name + '的头像' })
  if (!screen.queryByRole('dialog')) openDraft()
}

describe('new post drafts', () => {
  it('restores an imported Markdown document after closing and the last edit after a page reload', async () => {
    const view = await mountForum()
    openDraft()
    const source = '    indented code\n\n下一步  \n'
    fireEvent.change(screen.getByLabelText('选择 Markdown 文件'), {
      target: { files: [new File(['# 操作手册\n\n', source], 'guide.md')] },
    })
    await waitFor(() => expect(body().value).toBe(source))
    fireEvent.click(button('关闭'))
    openDraft()
    expect(title().value).toBe('操作手册')
    expect(body().value).toBe(source)
    const revised = source + '刚写的最后一句\n'
    fireEvent.change(body(), { target: { value: revised } })
    view.unmount()
    await mountForum()
    openDraft()
    expect(title().value).toBe('操作手册')
    expect(body().value).toBe(revised)
  })

  it('keeps a failed submission for retry and clears it after the post is created', async () => {
    const createPost = vi.spyOn(api, 'createPost')
      .mockRejectedValueOnce(new Error('发布失败，请重试'))
      .mockResolvedValueOnce({ message: 'OK', requestId: 'created' })
    await mountForum()
    openDraft()
    fireEvent.change(title(), { target: { value: '  草稿标题  ' } })
    fireEvent.change(body(), { target: { value: '    一行代码\n' } })
    fireEvent.click(button('发布到广场'))
    await screen.findByText('发布失败，请重试')
    fireEvent.click(button('关闭'))
    openDraft()
    expect(title().value).toBe('  草稿标题  ')
    expect(body().value).toBe('    一行代码\n')
    fireEvent.click(button('发布到广场'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(createPost).toHaveBeenLastCalledWith('alice', { title: '草稿标题', content: '    一行代码\n' })
    openDraft()
    expect(title().value).toBe('')
    expect(body().value).toBe('')
  })

  it('ignores a file that finishes reading after its composer has closed', async () => {
    const oldFile = new File(['# 旧文档\n\n旧文档正文'], 'old.md')
    const bytes = await oldFile.arrayBuffer()
    let finishRead!: (bytes: ArrayBuffer) => void
    vi.spyOn(oldFile, 'arrayBuffer').mockReturnValue(new Promise((resolve) => { finishRead = resolve }))
    await mountForum()
    openDraft()
    fireEvent.change(screen.getByLabelText('选择 Markdown 文件'), { target: { files: [oldFile] } })
    fireEvent.click(button('关闭'))
    openDraft()
    fireEvent.change(title(), { target: { value: '新草稿' } })
    await act(async () => finishRead(bytes))
    fireEvent.click(button('关闭'))
    openDraft()
    expect(title().value).toBe('新草稿')
    expect(body().value).toBe('')
  })

  it('clears a partial draft only after the author confirms discard', async () => {
    await mountForum()
    openDraft()
    fireEvent.change(title(), { target: { value: '只有标题' } })
    fireEvent.click(button('丢弃草稿'))
    fireEvent.click(button('继续编辑'))
    fireEvent.click(button('关闭'))
    openDraft()
    expect(title().value).toBe('只有标题')
    fireEvent.click(button('丢弃草稿'))
    fireEvent.click(button('确认丢弃'))
    expect(screen.queryByRole('dialog')).toBeNull()
    openDraft()
    expect(title().value).toBe('')
    expect(body().value).toBe('')
  })

  it('isolates accounts when a post creation finishes after switching accounts', async () => {
    let finish!: (value: Awaited<ReturnType<typeof api.createPost>>) => void
    const createPost = vi.spyOn(api, 'createPost').mockReturnValue(new Promise((resolve) => { finish = resolve }))
    await mountForum()
    openDraft()
    fireEvent.change(title(), { target: { value: 'Alice 的新帖' } })
    fireEvent.change(body(), { target: { value: 'Alice 的正文' } })
    await switchAccount('bob', otherWriter.nickname)
    expect(title().value).toBe('')
    expect(body().value).toBe('')
    fireEvent.change(body(), { target: { value: 'Bob 的独立草稿' } })
    await switchAccount('alice-new-session', writer.nickname)
    expect(title().value).toBe('Alice 的新帖')
    expect(body().value).toBe('Alice 的正文')
    fireEvent.click(button('发布到广场'))
    expect(createPost).toHaveBeenCalledOnce()
    await switchAccount('bob', otherWriter.nickname)
    await act(async () => finish({ message: 'OK', requestId: 'alice-post' }))
    expect(body().value).toBe('Bob 的独立草稿')
    await switchAccount('alice-new-session', writer.nickname)
    expect(title().value).toBe('')
    expect(body().value).toBe('')
    await switchAccount('bob', otherWriter.nickname)
    expect(body().value).toBe('Bob 的独立草稿')
  })

  it('keeps the new post draft while editing and saving a published post', async () => {
    const post = {
      id: 17, user_id: writer.id, user: writer, title: '已发布标题', content: '原正文',
      visible: POST_VISIBILITY.PUBLIC, is_pinned: false, is_permanent: false, pinned_until: null,
      create_time: timestamp, update_time: timestamp,
    }
    vi.spyOn(api, 'getPost').mockResolvedValue({ post, comment_count: 0, like_count: 0, is_liked: false })
    vi.spyOn(api, 'listComments').mockResolvedValue({ list: [], pageNo: 1, pageSize: 20, hasMore: false })
    vi.spyOn(api, 'updatePost').mockResolvedValue({ message: 'OK', requestId: 'edited' })
    await mountForum('/post/17')
    openDraft()
    fireEvent.change(title(), { target: { value: '另一篇待发布的稿子' } })
    fireEvent.click(button('关闭'))
    fireEvent.click(await screen.findByRole('button', { name: '编辑这篇' }))
    expect(title().value).toBe('已发布标题')
    expect(body().value).toBe('原正文')
    fireEvent.change(body(), { target: { value: '修改原帖' } })
    fireEvent.click(button('保存修改'))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    openDraft()
    expect(title().value).toBe('另一篇待发布的稿子')
    expect(body().value).toBe('')
  })
})
