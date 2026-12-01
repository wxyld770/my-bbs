import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { ComposerDialog } from '../src/components/ComposerDialog'
import { AuthProvider } from '../src/context/AuthContext'
import { UIProvider } from '../src/context/UIContext'
import { api, TOKEN_STORAGE_KEY } from '../src/lib/api'
import { PostPage } from '../src/pages/PostPage'
import { POST_VISIBILITY, USER_STATUS, type Post, type User } from '../src/types'

const timestamp = '2026-09-14T12:00:00Z'
const author: User = {
  id: 1, username: 'writer', nickname: 'Writer', status: USER_STATUS.NORMAL,
  introduction: '', avatar_url: '', is_admin: false, create_time: timestamp, update_time: timestamp,
}
const post: Post = {
  id: 17, user_id: author.id, user: author, title: 'Original title', content: 'Original body',
  visible: POST_VISIBILITY.PUBLIC, is_pinned: false, is_permanent: false, pinned_until: null,
  create_time: timestamp, update_time: timestamp,
}

async function openEditor() {
  localStorage.setItem(TOKEN_STORAGE_KEY, 'token')
  vi.spyOn(api, 'getMe').mockResolvedValue({ user: author })
  vi.spyOn(api, 'getPost').mockResolvedValue({ post, comment_count: 0, like_count: 0, is_liked: false })
  vi.spyOn(api, 'listComments').mockResolvedValue({ list: [], pageNo: 1, pageSize: 20, hasMore: false })
  const update = vi.spyOn(api, 'updatePost').mockResolvedValue({ message: 'OK', requestId: 'edit' })
  render(
    <MemoryRouter initialEntries={['/post/17']}>
      <AuthProvider>
        <UIProvider>
          <Routes><Route path="/post/:id" element={<PostPage />} /></Routes>
          <ComposerDialog />
        </UIProvider>
      </AuthProvider>
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole('button', { name: '编辑这篇' }))
  const dialog = within(screen.getByRole('dialog', { name: '编辑帖子' }))
  return {
    title: dialog.getByRole('textbox', { name: /^标题/ }),
    content: dialog.getByRole('textbox', { name: /^正文/ }),
    save: dialog.getByRole<HTMLButtonElement>('button', { name: '保存修改' }),
    update,
  }
}

describe('editing a post', () => {
  it.each([
    { name: 'title', changes: { title: 'New title' } },
    { name: 'content', changes: { content: 'New body' } },
    { name: 'both fields', changes: { title: 'New title', content: 'New body' } },
  ])('sends only the edited fields when changing $name', async ({ changes }) => {
    const { title, content, save, update } = await openEditor()
    if (changes.title) fireEvent.change(title, { target: { value: ' ' + changes.title + ' ' } })
    if (changes.content) fireEvent.change(content, { target: { value: ' ' + changes.content + ' ' } })
    fireEvent.click(save)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '编辑帖子' })).toBeNull())
    expect(update).toHaveBeenCalledExactlyOnceWith('token', post.id, changes)
  })

  it('skips saving an unchanged or whitespace-only edit', async () => {
    const { title, content, save, update } = await openEditor()
    expect(save.disabled).toBe(true)
    fireEvent.change(title, { target: { value: ' ' + post.title } })
    fireEvent.change(content, { target: { value: post.content + ' ' } })
    expect(save.disabled).toBe(true)
    fireEvent.click(save)
    fireEvent.submit(save.form!)
    expect(update).not.toHaveBeenCalled()
  })
})
